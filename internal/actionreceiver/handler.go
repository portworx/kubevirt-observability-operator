package actionreceiver

import (
	"context"
	"crypto/subtle"
	"io"
	"net/http"
	"strings"

	"github.com/portworx/kubevirt-observability-operator/internal/actions"
)

const MaxPayloadBytes = 1 << 20 // 1 MiB

// Dispatcher durably processes validated firing alerts.
type Dispatcher interface {
	Dispatch(context.Context, []actions.Alert) error
}

type Handler struct {
	Token      string
	Dispatcher Dispatcher
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.Token == "" || h.Dispatcher == nil {
		http.Error(w, "receiver unavailable", http.StatusServiceUnavailable)
		return
	}

	if r.URL.Path != "/alerts" {
		http.NotFound(w, r)
		return
	}

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	const prefix = "Bearer "
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, prefix) ||
		subtle.ConstantTimeCompare(
			[]byte(strings.TrimPrefix(auth, prefix)),
			[]byte(h.Token),
		) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	if r.ContentLength > MaxPayloadBytes {
		http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
		return
	}

	body, err := io.ReadAll(
		io.LimitReader(r.Body, MaxPayloadBytes+1),
	)
	if err != nil {
		http.Error(w, "read request failed", http.StatusBadRequest)
		return
	}
	if len(body) > MaxPayloadBytes {
		http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
		return
	}

	alerts, err := ParseNotification(body)
	if err != nil {
		http.Error(w, "invalid notification", http.StatusBadRequest)
		return
	}

	if len(alerts) > 0 {
		if err := h.Dispatcher.Dispatch(r.Context(), alerts); err != nil {
			http.Error(
				w,
				"action dispatch temporarily unavailable",
				http.StatusServiceUnavailable,
			)
			return
		}
	}

	w.WriteHeader(http.StatusOK)
}
