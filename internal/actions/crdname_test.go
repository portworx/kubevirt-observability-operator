package actions

import (
	"strings"
	"testing"
)

func TestCRDNameStable(t *testing.T) {
	a := CRDName("vm-ns", "collect-diags", "uid-1")
	b := CRDName("vm-ns", "collect-diags", "uid-1")

	if a != b {
		t.Fatalf("expected stable names: %s != %s", a, b)
	}
}

func TestCRDNameChangesWithUID(t *testing.T) {
	a := CRDName("vm-ns", "collect-diags", "uid-1")
	b := CRDName("vm-ns", "collect-diags", "uid-2")

	if a == b {
		t.Fatal("different UIDs produced identical names")
	}
}

func TestCRDNameLength(t *testing.T) {
	name := CRDName(
		"vm-ns",
		strings.Repeat("a", 200),
		"uid-1",
	)

	if len(name) > 63 {
		t.Fatalf("name exceeds DNS label length: %d", len(name))
	}
}

func TestCRDNameSanitizesCharacters(t *testing.T) {
	name := CRDName(
		"test",
		"Collect_PX.Diags@Event129",
		"uid-1",
	)

	if !strings.HasPrefix(name, "kvo-collect-px-diags-event129-") {
		t.Fatalf("unexpected sanitized name: %s", name)
	}

	for _, c := range name {
		if !strings.ContainsRune(
			"abcdefghijklmnopqrstuvwxyz0123456789-",
			c,
		) {
			t.Fatalf("invalid character %q in %s", c, name)
		}
	}
}
