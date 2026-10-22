package actionscheduler

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/config"
)

func TestStoreRealKubernetesConcurrentAdmission(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}

	if !integrationEnabled() {
		t.Skip("set KVO_RUN_INTEGRATION_TESTS=true")
	}

	ctx := context.Background()

	cfg, err := config.GetConfig()
	if err != nil {
		t.Fatal(err)
	}

	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}

	k8sClient, err := client.New(cfg, client.Options{
		Scheme: scheme,
	})
	if err != nil {
		t.Fatal(err)
	}

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: "kvo-admission-test-",
			Namespace:    DefaultNamespace,
		},
		Data: map[string]string{
			stateKey: `{"Active":[]}`,
		},
	}

	if err := k8sClient.Create(ctx, cm); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = k8sClient.Delete(context.Background(), cm)
	})

	store := &Store{
		Client:    k8sClient,
		Namespace: cm.Namespace,
		Name:      cm.Name,
	}

	const workers = 20

	var wg sync.WaitGroup
	var successes atomic.Int32
	var conflicts atomic.Int32

	start := make(chan struct{})

	for i := 0; i < workers; i++ {
		wg.Add(1)

		go func(i int) {
			defer wg.Done()
			<-start

			request := Admission{
				Namespace: "test",
				Name:      fmt.Sprintf("cluster-%d", i),
				UID:       fmt.Sprintf("uid-%d", i),
				Scope:     ScopeCluster,
			}

			err := store.Acquire(ctx, request)

			switch {
			case err == nil:
				successes.Add(1)
			case errors.Is(err, ErrConflict):
				conflicts.Add(1)
			default:
				t.Errorf("unexpected error: %v", err)
			}
		}(i)
	}

	close(start)
	wg.Wait()

	if successes.Load() != 1 {
		t.Fatalf("expected exactly one success, got %d", successes.Load())
	}

	if conflicts.Load() != workers-1 {
		t.Fatalf("expected %d conflicts, got %d",
			workers-1, conflicts.Load())
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 1 {
		t.Fatalf("expected one admission, got %d", len(state.Active))
	}
}

func integrationEnabled() bool {
	return os.Getenv("KVO_RUN_INTEGRATION_TESTS") == "true"
}
