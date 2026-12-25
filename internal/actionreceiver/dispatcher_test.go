package actionreceiver

import (
	"context"
	"strings"
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actions"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func newDispatcherTestClient(t *testing.T) client.Client {
	t.Helper()

	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := actionsv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}

	return fake.NewClientBuilder().
		WithScheme(scheme).
		Build()
}

func configureDispatcherAction(
	t *testing.T,
	c client.Client,
	action actions.Action,
) {
	t.Helper()

	store := &actions.Store{Client: c}
	if err := store.Apply(context.Background(), action); err != nil {
		t.Fatal(err)
	}
}

func getDispatcherRequest(
	t *testing.T,
	c client.Reader,
) *actionsv1alpha1.ActionRequest {
	t.Helper()

	action := testBuilderCRDAction()
	alert := testBuilderAlert()

	key := types.NamespacedName{
		Namespace: alert.Labels["namespace"],
		Name: actions.ActionRequestName(
			action.Name,
			alert.Fingerprint,
			alert.StartsAt,
		),
	}

	request := &actionsv1alpha1.ActionRequest{}
	if err := c.Get(context.Background(), key, request); err != nil {
		t.Fatal(err)
	}
	return request
}

func TestDispatcherCreatesAndReplays(t *testing.T) {
	ctx := context.Background()
	c := newDispatcherTestClient(t)

	configureDispatcherAction(t, c, testBuilderCRDAction())

	d := &KubernetesDispatcher{
		Client:    c,
		APIReader: c,
	}

	alert := testBuilderAlert()

	if err := d.Dispatch(ctx, []actions.Alert{alert}); err != nil {
		t.Fatal(err)
	}

	first := getDispatcherRequest(t, c)

	if err := d.Dispatch(ctx, []actions.Alert{alert}); err != nil {
		t.Fatalf("duplicate delivery failed: %v", err)
	}

	second := getDispatcherRequest(t, c)

	if first.UID != second.UID ||
		first.Name != second.Name ||
		first.ResourceVersion != second.ResourceVersion {
		t.Fatal("duplicate delivery modified existing request")
	}

	requests := &actionsv1alpha1.ActionRequestList{}
	if err := c.List(ctx, requests); err != nil {
		t.Fatal(err)
	}
	if len(requests.Items) != 1 {
		t.Fatalf(
			"expected one ActionRequest, got %d",
			len(requests.Items),
		)
	}
}

func TestDispatcherRejectsIdentityConflict(t *testing.T) {
	ctx := context.Background()
	c := newDispatcherTestClient(t)
	configureDispatcherAction(t, c, testBuilderCRDAction())

	d := &KubernetesDispatcher{
		Client:    c,
		APIReader: c,
	}

	alert := testBuilderAlert()
	if err := d.Dispatch(ctx, []actions.Alert{alert}); err != nil {
		t.Fatal(err)
	}

	existing := getDispatcherRequest(t, c)
	existing.Spec.Occurrence.Fingerprint = "different-fingerprint"

	if err := c.Update(ctx, existing); err != nil {
		t.Fatal(err)
	}

	err := d.Dispatch(ctx, []actions.Alert{alert})
	if err == nil ||
		!strings.Contains(err.Error(), "conflicting identity") {
		t.Fatalf("expected identity conflict, got %v", err)
	}
}

func TestDispatcherIgnoresDisabledAction(t *testing.T) {
	ctx := context.Background()
	c := newDispatcherTestClient(t)

	action := testBuilderCRDAction()
	action.Enabled = false
	configureDispatcherAction(t, c, action)

	d := &KubernetesDispatcher{
		Client:    c,
		APIReader: c,
	}

	if err := d.Dispatch(
		ctx,
		[]actions.Alert{testBuilderAlert()},
	); err != nil {
		t.Fatal(err)
	}

	requests := &actionsv1alpha1.ActionRequestList{}
	if err := c.List(ctx, requests); err != nil {
		t.Fatal(err)
	}

	if len(requests.Items) != 0 {
		t.Fatal("disabled action created an ActionRequest")
	}
}

func TestDispatcherUsesAuthoritativeConfig(t *testing.T) {
	ctx := context.Background()

	// Simulate a stale cached client with an enabled action.
	stale := newDispatcherTestClient(t)
	configureDispatcherAction(t, stale, testBuilderCRDAction())

	// The authoritative API sees the action as disabled.
	direct := newDispatcherTestClient(t)
	action := testBuilderCRDAction()
	action.Enabled = false
	configureDispatcherAction(t, direct, action)

	d := &KubernetesDispatcher{
		Client:    stale,
		APIReader: direct,
	}

	if err := d.Dispatch(
		ctx,
		[]actions.Alert{testBuilderAlert()},
	); err != nil {
		t.Fatal(err)
	}

	requests := &actionsv1alpha1.ActionRequestList{}
	if err := stale.List(ctx, requests); err != nil {
		t.Fatal(err)
	}

	if len(requests.Items) != 0 {
		t.Fatal("dispatcher used stale enabled configuration")
	}
}

func TestDispatcherPreservesExecutionSnapshot(t *testing.T) {
	ctx := context.Background()
	c := newDispatcherTestClient(t)

	action := testBuilderCRDAction()
	configureDispatcherAction(t, c, action)

	d := &KubernetesDispatcher{
		Client:    c,
		APIReader: c,
	}
	alert := testBuilderAlert()

	if err := d.Dispatch(ctx, []actions.Alert{alert}); err != nil {
		t.Fatal(err)
	}

	original := getDispatcherRequest(t, c)
	originalRaw := append(
		[]byte(nil),
		original.Spec.Execution.CRD.Template.Raw...,
	)
	originalRV := original.ResourceVersion

	// Change the configured execution after the first delivery.
	action.CRD.Template = map[string]interface{}{
		"spec": map[string]interface{}{
			"changed": true,
		},
	}
	configureDispatcherAction(t, c, action)

	if err := d.Dispatch(ctx, []actions.Alert{alert}); err != nil {
		t.Fatalf("replay after configuration change: %v", err)
	}

	after := getDispatcherRequest(t, c)

	if string(after.Spec.Execution.CRD.Template.Raw) !=
		string(originalRaw) {
		t.Fatal("existing execution snapshot was overwritten")
	}

	if after.ResourceVersion != originalRV {
		t.Fatal("replay modified the existing ActionRequest")
	}
}

func TestDispatcherConcurrentReplay(t *testing.T) {
	ctx := context.Background()
	c := newDispatcherTestClient(t)
	configureDispatcherAction(t, c, testBuilderCRDAction())

	d := &KubernetesDispatcher{
		Client:    c,
		APIReader: c,
	}

	const workers = 12
	results := make(chan error, workers)

	for i := 0; i < workers; i++ {
		go func() {
			results <- d.Dispatch(
				ctx,
				[]actions.Alert{testBuilderAlert()},
			)
		}()
	}

	for i := 0; i < workers; i++ {
		if err := <-results; err != nil {
			t.Fatalf("concurrent dispatch failed: %v", err)
		}
	}

	requests := &actionsv1alpha1.ActionRequestList{}
	if err := c.List(ctx, requests); err != nil {
		t.Fatal(err)
	}

	if len(requests.Items) != 1 {
		t.Fatalf(
			"expected exactly one ActionRequest, got %d",
			len(requests.Items),
		)
	}
}
