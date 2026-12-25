package actionreceiver

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/portworx/kubevirt-observability-operator/internal/actions"
)

// blockingDispatcher lets a test control when dispatch completes.
type blockingDispatcher struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (d *blockingDispatcher) unblock() {
	d.once.Do(func() {
		close(d.release)
	})
}

func (d *blockingDispatcher) Dispatch(
	_ context.Context,
	_ []actions.Alert,
) error {
	select {
	case d.started <- struct{}{}:
	default:
	}
	<-d.release
	return nil
}

func startBlockingReceiver(
	t *testing.T,
	shutdownTimeout time.Duration,
) (
	*Server,
	*blockingDispatcher,
	*http.Client,
	string,
	context.CancelFunc,
	<-chan error,
) {
	t.Helper()

	server, _ := newServerTestFixture(t)
	dispatcher := &blockingDispatcher{
		started: make(chan struct{}, 1),
		release: make(chan struct{}),
	}

	server.Dispatcher = dispatcher
	server.ShutdownTimeout = shutdownTimeout

	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := probe.Addr().String()
	if err := probe.Close(); err != nil {
		t.Fatal(err)
	}
	server.Address = address

	certPEM, err := os.ReadFile(server.CertFile)
	if err != nil {
		t.Fatal(err)
	}

	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(certPEM) {
		t.Fatal("failed to trust test certificate")
	}

	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:    roots,
				MinVersion: tls.VersionTLS12,
			},
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)

	go func() {
		done <- server.Start(ctx)
	}()

	// Wait until the receiver has opened its HTTPS listener.
	readyDeadline := time.NewTimer(5 * time.Second)
	defer readyDeadline.Stop()

	readyTicker := time.NewTicker(5 * time.Millisecond)
	defer readyTicker.Stop()

	for server.Ready(nil) != nil {
		select {
		case err := <-done:
			cancel()
			t.Fatalf("receiver exited before readiness: %v", err)
		case <-readyDeadline.C:
			cancel()
			t.Fatal("receiver did not become ready")
		case <-readyTicker.C:
		}
	}

	url := fmt.Sprintf(
		"https://localhost:%s/alerts",
		strings.TrimPrefix(address, "127.0.0.1:"),
	)

	t.Cleanup(func() {
		cancel()
		dispatcher.unblock()
		client.CloseIdleConnections()
	})

	return server, dispatcher, client, url, cancel, done
}

func sendBlockingAlert(
	client *http.Client,
	url string,
) <-chan error {
	result := make(chan error, 1)

	go func() {
		req, err := http.NewRequest(
			http.MethodPost,
			url,
			strings.NewReader(validNotification),
		)
		if err != nil {
			result <- err
			return
		}

		req.Header.Set(
			"Authorization",
			"Bearer "+serverTestToken,
		)

		resp, err := client.Do(req)
		if err != nil {
			result <- err
			return
		}
		defer func() {
			if err := resp.Body.Close(); err != nil {
				result <- fmt.Errorf("close response body: %w", err)
			}
		}()

		if resp.StatusCode != http.StatusOK {
			result <- fmt.Errorf(
				"unexpected HTTP status %d",
				resp.StatusCode,
			)
			return
		}

		result <- nil
	}()

	return result
}

func TestServerGracefulInflightShutdown(t *testing.T) {
	_, dispatcher, client, url, cancel, done :=
		startBlockingReceiver(t, 2*time.Second)

	result := sendBlockingAlert(client, url)

	select {
	case <-dispatcher.started:
	case <-time.After(5 * time.Second):
		t.Fatal("dispatcher did not start")
	}

	cancel()

	// Allow the active request to complete before the deadline.
	dispatcher.unblock()

	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("request did not finish")
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}
}

func TestServerInflightShutdownTimeout(t *testing.T) {
	_, dispatcher, client, url, cancel, done :=
		startBlockingReceiver(t, 100*time.Millisecond)

	result := sendBlockingAlert(client, url)

	select {
	case <-dispatcher.started:
	case <-time.After(5 * time.Second):
		t.Fatal("dispatcher did not start")
	}

	cancel()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected shutdown deadline error")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server hung after shutdown deadline")
	}

	// Release the blocked dispatcher so the test can clean up.
	dispatcher.unblock()

	select {
	case <-result:
	case <-time.After(5 * time.Second):
		t.Fatal("request goroutine did not finish")
	}
}
