package actions

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func newConfigTestStore(t *testing.T) *Store {
	t.Helper()

	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}

	return &Store{
		Client: fake.NewClientBuilder().
			WithScheme(scheme).
			Build(),
	}
}

func testConfigAction() Action {
	return Action{
		Name:    "collect-portworx-diags",
		Enabled: true,
		Match: Match{
			AlertNames: []string{"WindowsVMEvent129Detected"},
		},
		Type:     TypeCRD,
		Scope:    ScopeCluster,
		Cooldown: 15 * time.Minute,
		Timeout:  20 * time.Minute,
		CRD: &CRDAction{
			APIVersion: "portworx.io/v1",
			Kind:       "PortworxDiag",
			Namespace:  "portworx",
			Template: map[string]interface{}{
				"spec": map[string]interface{}{
					"portworx": map[string]interface{}{
						"podDiags": true,
					},
				},
			},
			Completion: CRDCompletion{
				Field:         "status.phase",
				SuccessValues: []string{"Completed"},
				FailureValues: []string{"Failed"},
			},
		},
	}
}

func TestConfigStoreLifecycle(t *testing.T) {
	ctx := context.Background()
	store := newConfigTestStore(t)

	cfg, err := store.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Actions) != 0 {
		t.Fatal("expected no actions initially")
	}

	action := testConfigAction()

	if err := store.Apply(ctx, action); err != nil {
		t.Fatal(err)
	}

	cfg, err = store.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Actions) != 1 {
		t.Fatal("expected one action")
	}

	if err := store.SetEnabled(ctx, action.Name, false); err != nil {
		t.Fatal(err)
	}

	cfg, err = store.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Actions[0].Enabled {
		t.Fatal("expected disabled action")
	}

	if err := store.SetEnabled(ctx, action.Name, true); err != nil {
		t.Fatal(err)
	}

	action.Cooldown = 30 * time.Minute
	if err := store.Apply(ctx, action); err != nil {
		t.Fatal(err)
	}

	cfg, err = store.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Actions[0].Cooldown != 30*time.Minute {
		t.Fatal("expected updated cooldown")
	}

	if err := store.Delete(ctx, action.Name); err != nil {
		t.Fatal(err)
	}

	cfg, err = store.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Actions) != 0 {
		t.Fatal("expected no actions after deletion")
	}
}
