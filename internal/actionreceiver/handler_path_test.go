package actionreceiver

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerRejectsWrongPath(t *testing.T) {
	paths := []string{
		"/",
		"/wrong-path",
		"/webhook/alerts",
		"/alerts/",
	}

	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			dispatcher := &fakeDispatcher{}

			handler := &Handler{
				Token:      "test-secret",
				Dispatcher: dispatcher,
			}

			req := httptest.NewRequest(
				http.MethodPost,
				path,
				strings.NewReader(validNotification),
			)

			req.Header.Set(
				"Authorization",
				"Bearer test-secret",
			)

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusNotFound {
				t.Fatalf(
					"expected HTTP 404, got %d",
					rec.Code,
				)
			}

			if dispatcher.calls != 0 {
				t.Fatalf(
					"wrong path dispatched %d times",
					dispatcher.calls,
				)
			}
		})
	}
}
