package actions

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

const executionNamePrefix = "kvo-action-"

// OccurrenceID returns a deterministic identity for one action applied to one
// alert occurrence.
//
// Alertmanager may deliver the same firing occurrence repeatedly. Those
// deliveries must resolve to the same ActionRequest identity, while a later
// occurrence with a different StartsAt produces a different identity.
func OccurrenceID(
	actionName string,
	fingerprint string,
	startsAt time.Time,
) string {
	value := fmt.Sprintf(
		"%s\x00%s\x00%s",
		actionName,
		fingerprint,
		startsAt.UTC().Format(time.RFC3339Nano),
	)

	sum := sha256.Sum256([]byte(value))

	return hex.EncodeToString(sum[:16])
}

// ActionRequestName returns a deterministic Kubernetes object name for an
// action occurrence.
func ActionRequestName(
	actionName string,
	fingerprint string,
	startsAt time.Time,
) string {
	id := OccurrenceID(
		actionName,
		fingerprint,
		startsAt,
	)

	name := executionNamePrefix +
		sanitizeName(actionName) +
		"-" +
		id

	return limitDNSLabel(name)
}

// JobName derives the execution Job name from the durable ActionRequest name.
//
// This is intentionally deterministic. If the operator crashes after creating
// a Job but before updating ActionRequest.status.execution, reconciliation can
// calculate the same name and adopt the existing Job instead of creating a
// duplicate.
func JobName(actionRequestName string) string {
	name := executionNamePrefix + sanitizeName(actionRequestName)

	return limitDNSLabel(name)
}

func limitDNSLabel(name string) string {
	const maxDNSLabelLength = 63

	if len(name) <= maxDNSLabelLength {
		return name
	}

	sum := sha256.Sum256([]byte(name))
	suffix := hex.EncodeToString(sum[:6])

	keep := maxDNSLabelLength - len(suffix) - 1

	return strings.TrimRight(name[:keep], "-") + "-" + suffix
}

func sanitizeName(value string) string {
	value = strings.ToLower(value)

	var b strings.Builder

	lastDash := false

	for _, r := range value {
		valid := (r >= 'a' && r <= 'z') ||
			(r >= '0' && r <= '9')

		if valid {
			b.WriteRune(r)
			lastDash = false
			continue
		}

		if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}

	return strings.Trim(b.String(), "-")
}
