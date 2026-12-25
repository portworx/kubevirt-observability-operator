package actions

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// CRDName generates a stable DNS-1123 resource name.
// The hash includes the ActionRequest namespace, name, and UID.
func CRDName(namespace, name, uid string) string {
	sum := sha256.Sum256([]byte(namespace + "/" + name + "/" + uid))
	suffix := hex.EncodeToString(sum[:])[:12]

	const maxNameLength = 63
	const prefix = "kvo-"
	const separator = "-"

	maxPrefixLength := maxNameLength -
		len(prefix) -
		len(separator) -
		len(suffix)

	// Normalize the name to valid DNS-1123 characters.
	var builder strings.Builder

	for _, c := range strings.ToLower(name) {
		if (c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') {
			builder.WriteRune(c)
		} else {
			builder.WriteByte('-')
		}
	}

	cleanName := strings.Trim(builder.String(), "-")

	if cleanName == "" {
		cleanName = "action"
	}

	if len(cleanName) > maxPrefixLength {
		cleanName = strings.TrimRight(
			cleanName[:maxPrefixLength],
			"-",
		)
	}

	return prefix + cleanName + separator + suffix
}
