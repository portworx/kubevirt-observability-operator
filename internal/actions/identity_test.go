package actions

import (
	"strings"
	"testing"
	"time"
)

func TestOccurrenceIDStableForSameOccurrence(t *testing.T) {
	start := time.Date(
		2026, 10, 7, 1, 30, 0, 0, time.UTC,
	)

	first := OccurrenceID(
		"collect-diag",
		"abc123",
		start,
	)

	second := OccurrenceID(
		"collect-diag",
		"abc123",
		start,
	)

	if first != second {
		t.Fatalf(
			"expected stable occurrence ID: %q != %q",
			first,
			second,
		)
	}
}

func TestOccurrenceIDDifferentForLaterOccurrence(t *testing.T) {
	first := OccurrenceID(
		"collect-diag",
		"abc123",
		time.Date(2026, 10, 7, 1, 30, 0, 0, time.UTC),
	)

	second := OccurrenceID(
		"collect-diag",
		"abc123",
		time.Date(2026, 10, 7, 3, 30, 0, 0, time.UTC),
	)

	if first == second {
		t.Fatal("expected different IDs for different occurrences")
	}
}

func TestJobNameStableAndDNSLengthSafe(t *testing.T) {
	requestName := strings.Repeat("very-long-action-", 10)

	first := JobName(requestName)
	second := JobName(requestName)

	if first != second {
		t.Fatalf(
			"expected deterministic Job name: %q != %q",
			first,
			second,
		)
	}

	if len(first) > 63 {
		t.Fatalf(
			"Job name exceeds DNS label limit: %d",
			len(first),
		)
	}

	if !strings.HasPrefix(first, "kvo-action-") {
		t.Fatalf(
			"unexpected Job name %q",
			first,
		)
	}
}

func TestActionRequestNameDNSLengthSafe(t *testing.T) {
	name := ActionRequestName(
		strings.Repeat("extremely-long-action-name-", 10),
		"abc123",
		time.Date(2026, 10, 7, 1, 30, 0, 0, time.UTC),
	)

	if len(name) > 63 {
		t.Fatalf(
			"ActionRequest name exceeds DNS label limit: %d",
			len(name),
		)
	}

	if !strings.HasPrefix(name, "kvo-action-") {
		t.Fatalf(
			"unexpected ActionRequest name %q",
			name,
		)
	}
}

func TestActionRequestNameSanitizesActionName(t *testing.T) {
	name := ActionRequestName(
		"My Action / Windows Event 129 !!!",
		"abc123",
		time.Date(2026, 10, 7, 1, 30, 0, 0, time.UTC),
	)

	if len(name) > 63 {
		t.Fatalf("ActionRequest name exceeds DNS label limit: %d", len(name))
	}

	for _, r := range name {
		valid := (r >= 'a' && r <= 'z') ||
			(r >= '0' && r <= '9') ||
			r == '-'

		if !valid {
			t.Fatalf(
				"ActionRequest name contains invalid character %q: %q",
				r,
				name,
			)
		}
	}
}
