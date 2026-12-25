package actionreceiver

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestServerReadinessLifecycle(t *testing.T) {
	server, _ := newServerTestFixture(t)

	if err := server.Ready(nil); err == nil {
		t.Fatal("receiver should not be ready before startup")
	}

	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server.Address = probe.Addr().String()
	if err := probe.Close(); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- server.Start(ctx)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if err := server.Ready(nil); err == nil {
			break
		}

		select {
		case err := <-done:
			t.Fatalf("receiver exited before readiness: %v", err)
		default:
		}

		if time.Now().After(deadline) {
			t.Fatal("receiver did not become ready")
		}
		time.Sleep(10 * time.Millisecond)
	}

	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("receiver shutdown failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("receiver did not stop")
	}

	if err := server.Ready(nil); err == nil {
		t.Fatal("receiver should not remain ready after shutdown")
	}
}

func TestServerReadinessFailures(t *testing.T) {
	var nilServer *Server

	if err := nilServer.Ready(nil); err == nil {
		t.Fatal("nil receiver should not be ready")
	}

	server, _ := newServerTestFixture(t)
	server.TokenFile = "/nonexistent/action-receiver-token"

	if err := server.Start(context.Background()); err == nil {
		t.Fatal("expected startup failure")
	}

	if err := server.Ready(&http.Request{}); err == nil {
		t.Fatal("failed receiver should not be ready")
	}
}
