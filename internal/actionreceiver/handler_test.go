package actionreceiver

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/portworx/kubevirt-observability-operator/internal/actions"
)

type fakeDispatcher struct {
	calls  int
	alerts []actions.Alert
	err    error
}

func (d *fakeDispatcher) Dispatch(
	_ context.Context,
	alerts []actions.Alert,
) error {
	d.calls++
	d.alerts = append(d.alerts, alerts...)
	return d.err
}

const validNotification = `{
"version": "4",
"status": "firing",
"receiver": "kvo-actions",
"alerts": [{
"status": "firing",
"labels": {
"alertname": "WindowsVMEvent129Detected",
"namespace": "test",
"vm_name": "windows-vm-1"
},
"fingerprint": "event129-001",
"startsAt": "2026-11-03T18:00:00Z"
}]
}`

const resolvedNotification = `{
"version": "4",
"status": "resolved",
"alerts": [{
"status": "resolved",
"labels": {
"alertname": "WindowsVMEvent129Detected"
},
"fingerprint": "event129-001",
"startsAt": "2026-11-03T18:00:00Z"
}]
}`

func TestHandler(t *testing.T) {
	tests := []struct {
		name          string
		method        string
		token         string
		authorization string
		payload       string
		dispatchErr   error
		wantStatus    int
		wantCalls     int
		wantAlerts    int
	}{
		{
			name:          "valid firing alert",
			method:        http.MethodPost,
			token:         "test-secret",
			authorization: "Bearer test-secret",
			payload:       validNotification,
			wantStatus:    http.StatusOK,
			wantCalls:     1,
			wantAlerts:    1,
		},
		{
			name:       "missing authorization",
			method:     http.MethodPost,
			token:      "test-secret",
			payload:    validNotification,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:          "incorrect token",
			method:        http.MethodPost,
			token:         "test-secret",
			authorization: "Bearer wrong-secret",
			payload:       validNotification,
			wantStatus:    http.StatusUnauthorized,
		},
		{
			name:          "GET rejected",
			method:        http.MethodGet,
			token:         "test-secret",
			authorization: "Bearer test-secret",
			payload:       validNotification,
			wantStatus:    http.StatusMethodNotAllowed,
		},
		{
			name:          "malformed JSON",
			method:        http.MethodPost,
			token:         "test-secret",
			authorization: "Bearer test-secret",
			payload:       `{"version":"4","alerts":[`,
			wantStatus:    http.StatusBadRequest,
		},
		{
			name:          "resolved alert ignored",
			method:        http.MethodPost,
			token:         "test-secret",
			authorization: "Bearer test-secret",
			payload:       resolvedNotification,
			wantStatus:    http.StatusOK,
		},
		{
			name:          "dispatcher failure",
			method:        http.MethodPost,
			token:         "test-secret",
			authorization: "Bearer test-secret",
			payload:       validNotification,
			dispatchErr:   errors.New("simulated API failure"),
			wantStatus:    http.StatusServiceUnavailable,
			wantCalls:     1,
			wantAlerts:    1,
		},
		{
			name:          "payload too large",
			method:        http.MethodPost,
			token:         "test-secret",
			authorization: "Bearer test-secret",
			payload:       strings.Repeat("x", MaxPayloadBytes+1),
			wantStatus:    http.StatusRequestEntityTooLarge,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dispatcher := &fakeDispatcher{
				err: tt.dispatchErr,
			}

			handler := &Handler{
				Token:      tt.token,
				Dispatcher: dispatcher,
			}

			req := httptest.NewRequest(
				tt.method,
				"/alerts",
				strings.NewReader(tt.payload),
			)

			if tt.authorization != "" {
				req.Header.Set(
					"Authorization",
					tt.authorization,
				)
			}

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf(
					"expected HTTP %d, got %d: %s",
					tt.wantStatus,
					rec.Code,
					rec.Body.String(),
				)
			}

			if tt.dispatchErr != nil &&
				strings.Contains(
					rec.Body.String(),
					tt.dispatchErr.Error(),
				) {
				t.Fatal("HTTP response leaked internal dispatcher error")
			}

			if dispatcher.calls != tt.wantCalls {
				t.Fatalf(
					"expected %d dispatch calls, got %d",
					tt.wantCalls,
					dispatcher.calls,
				)
			}

			if len(dispatcher.alerts) != tt.wantAlerts {
				t.Fatalf(
					"expected %d dispatched alerts, got %d",
					tt.wantAlerts,
					len(dispatcher.alerts),
				)
			}
		})
	}
}

func TestHandlerUnavailable(t *testing.T) {
	tests := []struct {
		name    string
		handler *Handler
	}{
		{
			name:    "nil handler",
			handler: nil,
		},
		{
			name: "missing token",
			handler: &Handler{
				Dispatcher: &fakeDispatcher{},
			},
		},
		{
			name: "missing dispatcher",
			handler: &Handler{
				Token: "test-secret",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(
				http.MethodPost,
				"/alerts",
				strings.NewReader(validNotification),
			)
			rec := httptest.NewRecorder()

			tt.handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusServiceUnavailable {
				t.Fatalf(
					"expected HTTP 503, got %d",
					rec.Code,
				)
			}
		})
	}
}
