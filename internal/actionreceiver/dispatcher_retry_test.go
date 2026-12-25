package actionreceiver

import (
	"context"
	"errors"
	"fmt"
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actions"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// failureClient simulates a failure on one selected Create call.
type failureClient struct {
	client.Client
	failName           string
	failOnce           bool
	createdThenErrored bool
}

func (c *failureClient) Create(
	ctx context.Context,
	obj client.Object,
	opts ...client.CreateOption,
) error {
	if obj.GetName() == c.failName && c.failOnce {
		c.failOnce = false

		if c.createdThenErrored {
			if err := c.Client.Create(ctx, obj, opts...); err != nil {
				return err
			}
		}

		return errors.New("simulated API transport failure")
	}

	return c.Client.Create(ctx, obj, opts...)
}

func TestDispatcherPartialBatchRetry(t *testing.T) {
	ctx := context.Background()
	base := newDispatcherTestClient(t)
	configureDispatcherAction(t, base, testBuilderCRDAction())

	first := testBuilderAlert()
	second := testBuilderAlert()
	second.Fingerprint = "event129-002"

	action := testBuilderCRDAction()
	secondName := actions.ActionRequestName(
		action.Name,
		second.Fingerprint,
		second.StartsAt,
	)

	writer := &failureClient{
		Client:   base,
		failName: secondName,
		failOnce: true,
	}

	d := &KubernetesDispatcher{
		Client:    writer,
		APIReader: base,
	}

	alerts := []actions.Alert{first, second}

	if err := d.Dispatch(ctx, alerts); err == nil {
		t.Fatal("expected partial-batch failure")
	}

	requests := &actionsv1alpha1.ActionRequestList{}
	if err := base.List(ctx, requests); err != nil {
		t.Fatal(err)
	}
	if len(requests.Items) != 1 {
		t.Fatalf("expected one persisted request, got %d", len(requests.Items))
	}

	original := requests.Items[0].DeepCopy()

	if err := d.Dispatch(ctx, alerts); err != nil {
		t.Fatalf("retry failed: %v", err)
	}

	requests = &actionsv1alpha1.ActionRequestList{}
	if err := base.List(ctx, requests); err != nil {
		t.Fatal(err)
	}
	if len(requests.Items) != 2 {
		t.Fatalf("expected two requests after retry, got %d", len(requests.Items))
	}

	found := false
	for i := range requests.Items {
		if requests.Items[i].Name == original.Name {
			found = true
			if requests.Items[i].ResourceVersion != original.ResourceVersion {
				t.Fatal("retry modified previously persisted request")
			}
		}
	}
	if !found {
		t.Fatal("original request disappeared")
	}
}

func TestDispatcherAmbiguousCreationRetry(t *testing.T) {
	ctx := context.Background()
	base := newDispatcherTestClient(t)
	configureDispatcherAction(t, base, testBuilderCRDAction())

	alert := testBuilderAlert()
	action := testBuilderCRDAction()

	writer := &failureClient{
		Client: base,
		failName: actions.ActionRequestName(
			action.Name,
			alert.Fingerprint,
			alert.StartsAt,
		),
		failOnce:           true,
		createdThenErrored: true,
	}

	d := &KubernetesDispatcher{
		Client:    writer,
		APIReader: base,
	}

	// The first call reports failure even though Kubernetes persisted it.
	if err := d.Dispatch(ctx, []actions.Alert{alert}); err == nil {
		t.Fatal("expected ambiguous creation error")
	}

	before := getDispatcherRequest(t, base)

	// Alertmanager retries the same occurrence.
	if err := d.Dispatch(ctx, []actions.Alert{alert}); err != nil {
		t.Fatal(fmt.Errorf("retry ambiguous creation: %w", err))
	}

	after := getDispatcherRequest(t, base)
	if before.ResourceVersion != after.ResourceVersion {
		t.Fatal("retry modified existing request")
	}

	requests := &actionsv1alpha1.ActionRequestList{}
	if err := base.List(ctx, requests); err != nil {
		t.Fatal(err)
	}
	if len(requests.Items) != 1 {
		t.Fatalf("expected one request, got %d", len(requests.Items))
	}
}

// forbiddenCreateClient simulates Kubernetes rejecting ActionRequest creation.
type forbiddenCreateClient struct {
	client.Client
}

func (c *forbiddenCreateClient) Create(
	ctx context.Context,
	obj client.Object,
	opts ...client.CreateOption,
) error {
	if _, ok := obj.(*actionsv1alpha1.ActionRequest); ok {
		return apierrors.NewForbidden(
			schema.GroupResource{
				Group:    "kubevirt-observability.io",
				Resource: "actionrequests",
			},
			obj.GetName(),
			errors.New("simulated permission denied"),
		)
	}
	return c.Client.Create(ctx, obj, opts...)
}

func TestDispatcherForbiddenCreation(t *testing.T) {
	ctx := context.Background()
	base := newDispatcherTestClient(t)
	configureDispatcherAction(t, base, testBuilderCRDAction())

	d := &KubernetesDispatcher{
		Client:    &forbiddenCreateClient{Client: base},
		APIReader: base,
	}

	alerts := []actions.Alert{testBuilderAlert()}

	for attempt := 0; attempt < 2; attempt++ {
		err := d.Dispatch(ctx, alerts)
		if !apierrors.IsForbidden(err) {
			t.Fatalf(
				"attempt %d: expected Forbidden, got %v",
				attempt+1,
				err,
			)
		}
	}

	requests := &actionsv1alpha1.ActionRequestList{}
	if err := base.List(ctx, requests); err != nil {
		t.Fatal(err)
	}

	if len(requests.Items) != 0 {
		t.Fatalf(
			"Forbidden creation persisted %d ActionRequests",
			len(requests.Items),
		)
	}
}
