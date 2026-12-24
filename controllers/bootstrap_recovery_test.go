package controllers

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kubevirtv1 "kubevirt.io/api/core/v1"

	"github.com/portworx/kubevirt-observability-operator/api"
)

func vmWith(ann map[string]string) *kubevirtv1.VirtualMachine {
	return &kubevirtv1.VirtualMachine{
		ObjectMeta: metav1.ObjectMeta{
			Name:        "test-vm",
			Namespace:   "ns",
			Annotations: ann,
		},
	}
}

func TestBootstrapHasTimedOut_NoStartMarker(t *testing.T) {
	vm := vmWith(map[string]string{})
	if bootstrapHasTimedOut(vm, 1*time.Minute) {
		t.Fatal("expected false when no start marker")
	}
}

func TestBootstrapHasTimedOut_WithinTimeout(t *testing.T) {
	vm := vmWith(map[string]string{
		api.AnnBootstrapStartedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if bootstrapHasTimedOut(vm, 30*time.Minute) {
		t.Fatal("expected false when within timeout")
	}
}

func TestBootstrapHasTimedOut_PastTimeout(t *testing.T) {
	vm := vmWith(map[string]string{
		api.AnnBootstrapStartedAt: time.Now().
			Add(-2 * time.Hour).UTC().Format(time.RFC3339),
	})
	if !bootstrapHasTimedOut(vm, 30*time.Minute) {
		t.Fatal("expected true when past timeout")
	}
}

func TestVMIRestartedDuringBootstrap(t *testing.T) {
	cases := []struct {
		name     string
		recorded string
		current  string
		want     bool
	}{
		{"same uid", "uid-1", "uid-1", false},
		{"no recorded", "", "uid-1", false},
		{"no current", "uid-1", "", false},
		{"different uid", "uid-1", "uid-2", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			vm := vmWith(map[string]string{api.AnnBootstrapVMIUID: c.recorded})
			got := vmiRestartedDuringBootstrap(vm, c.current)
			if got != c.want {
				t.Fatalf("want %v got %v", c.want, got)
			}
		})
	}
}

func TestRecoveryAttempts(t *testing.T) {
	if recoveryAttempts(vmWith(nil)) != 0 {
		t.Fatal("expected 0 for nil annotations")
	}
	if recoveryAttempts(vmWith(map[string]string{api.AnnBootstrapRecoveryAttempts: "garbage"})) != 0 {
		t.Fatal("expected 0 for garbage value")
	}
	if recoveryAttempts(vmWith(map[string]string{api.AnnBootstrapRecoveryAttempts: "3"})) != 3 {
		t.Fatal("expected 3")
	}
}

func TestDecideBootstrapRecovery(t *testing.T) {
	now := time.Now().UTC()
	fresh := now.Format(time.RFC3339)
	stale := now.Add(-40 * time.Minute).Format(time.RFC3339)
	cold := now.Add(-5 * time.Hour).Format(time.RFC3339)

	cases := []struct {
		name   string
		ann    map[string]string
		vmiUID string
		want   recoveryDecision
	}{
		{
			name: "fresh within timeout, same uid",
			ann: map[string]string{
				api.AnnBootstrapStartedAt: fresh,
				api.AnnBootstrapVMIUID:    "uid-1",
			},
			vmiUID: "uid-1",
			want:   recoveryContinueWaiting,
		},
		{
			name: "timeout elapsed, under attempt cap",
			ann: map[string]string{
				api.AnnBootstrapStartedAt:        stale,
				api.AnnBootstrapVMIUID:           "uid-1",
				api.AnnBootstrapRecoveryAttempts: "1",
			},
			vmiUID: "uid-1",
			want:   recoveryTrigger,
		},
		{
			name: "vmi uid changed",
			ann: map[string]string{
				api.AnnBootstrapStartedAt: fresh,
				api.AnnBootstrapVMIUID:    "uid-1",
			},
			vmiUID: "uid-2",
			want:   recoveryTrigger,
		},
		{
			name: "exhausted but still within cool-down",
			ann: map[string]string{
				api.AnnBootstrapStartedAt:        stale,
				api.AnnBootstrapVMIUID:           "uid-1",
				api.AnnBootstrapRecoveryAttempts: "5",
			},
			vmiUID: "uid-1",
			want:   recoveryExhausted,
		},
		{
			name: "exhausted past cool-down -> retry",
			ann: map[string]string{
				api.AnnBootstrapStartedAt:        cold,
				api.AnnBootstrapVMIUID:           "uid-1",
				api.AnnBootstrapRecoveryAttempts: "5",
			},
			vmiUID: "uid-1",
			want:   recoveryTrigger,
		},
		{
			name: "no start marker (guest unreachable) -> wait",
			ann: map[string]string{
				api.AnnBootstrapVMIUID: "uid-1",
			},
			vmiUID: "uid-1",
			want:   recoveryContinueWaiting,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := decideBootstrapRecovery(
				vmWith(c.ann),
				c.vmiUID,
				30*time.Minute,
				5,
				15*time.Minute,
			)
			if got != c.want {
				t.Fatalf("want %v got %v", c.want, got)
			}
		})
	}
}

func TestAcquireRemediationLock_SerializesSameVM(t *testing.T) {
	key := "vm-uid-xyz"
	if !acquireRemediationLock(key) {
		t.Fatal("first acquire should succeed")
	}
	if acquireRemediationLock(key) {
		t.Fatal("second acquire for same key should fail while held")
	}
	releaseRemediationLock(key)
	if !acquireRemediationLock(key) {
		t.Fatal("re-acquire after release should succeed")
	}
	releaseRemediationLock(key)
}

func TestBootstrapTimeout_EnvOverride(t *testing.T) {
	t.Setenv(envBootstrapTimeout, "5m")
	if got := bootstrapTimeout(); got != 5*time.Minute {
		t.Fatalf("expected 5m got %v", got)
	}
	t.Setenv(envBootstrapTimeout, "garbage")
	if got := bootstrapTimeout(); got != defaultBootstrapTimeout {
		t.Fatalf("expected default on garbage got %v", got)
	}
}

func TestMaxBootstrapRecoveryAttempts_EnvOverride(t *testing.T) {
	t.Setenv(envBootstrapRecoveryMaxAttempts, "2")
	if got := maxBootstrapRecoveryAttempts(); got != 2 {
		t.Fatalf("expected 2 got %d", got)
	}
}
