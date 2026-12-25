package actionreceiver

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const serverTestToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func newServerTestFixture(t *testing.T) (*Server, *fakeDispatcher) {
	t.Helper()

	dir := t.TempDir()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			CommonName: "localhost",
		},
		DNSNames:    []string{"localhost"},
		NotBefore:   now.Add(-time.Hour),
		NotAfter:    now.Add(time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}

	der, err := x509.CreateCertificate(
		rand.Reader, cert, cert, &key.PublicKey, key,
	)
	if err != nil {
		t.Fatal(err)
	}

	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	certPath := filepath.Join(dir, "tls.crt")
	keyPath := filepath.Join(dir, "tls.key")
	tokenPath := filepath.Join(dir, "token")

	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}

	write(certPath, pem.EncodeToMemory(&pem.Block{
		Type: "CERTIFICATE", Bytes: der,
	}))
	write(keyPath, pem.EncodeToMemory(&pem.Block{
		Type: "EC PRIVATE KEY", Bytes: keyDER,
	}))
	write(tokenPath, []byte(serverTestToken))

	dispatcher := &fakeDispatcher{}

	return &Server{
		Address:    "127.0.0.1:0",
		CertFile:   certPath,
		KeyFile:    keyPath,
		TokenFile:  tokenPath,
		Dispatcher: dispatcher,
	}, dispatcher
}

func TestServerRejectsInvalidStartup(t *testing.T) {
	tests := []struct {
		name    string
		modify  func(*Server)
		wantErr string
	}{
		{
			name: "missing dispatcher",
			modify: func(s *Server) {
				s.Dispatcher = nil
			},
			wantErr: "dispatcher",
		},
		{
			name: "missing token",
			modify: func(s *Server) {
				s.TokenFile = filepath.Join(
					filepath.Dir(s.TokenFile), "missing-token",
				)
			},
			wantErr: "read action receiver token",
		},
		{
			name: "weak token",
			modify: func(s *Server) {
				_ = os.WriteFile(s.TokenFile, []byte("weak"), 0600)
			},
			wantErr: "invalid length",
		},
		{
			name: "invalid token encoding",
			modify: func(s *Server) {
				_ = os.WriteFile(
					s.TokenFile, []byte(strings.Repeat("z", 64)), 0600,
				)
			},
			wantErr: "invalid encoding",
		},
		{
			name: "missing TLS certificate",
			modify: func(s *Server) {
				s.CertFile = filepath.Join(
					filepath.Dir(s.CertFile), "missing.crt",
				)
			},
			wantErr: "load action receiver TLS credentials",
		},
		{
			name: "invalid TLS key",
			modify: func(s *Server) {
				_ = os.WriteFile(s.KeyFile, []byte("invalid"), 0600)
			},
			wantErr: "load action receiver TLS credentials",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server, _ := newServerTestFixture(t)
			tt.modify(server)

			err := server.Start(context.Background())
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestServerOccupiedPort(t *testing.T) {
	server, _ := newServerTestFixture(t)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := listener.Close(); err != nil {
			t.Errorf("close test listener: %v", err)
		}
	}()

	server.Address = listener.Addr().String()

	err = server.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "listen") {
		t.Fatalf("expected listener failure, got %v", err)
	}
}

func TestServerHTTPSLifecycle(t *testing.T) {
	server, dispatcher := newServerTestFixture(t)

	// Reserve an available local port, then release it.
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
		t.Fatal("unable to trust test certificate")
	}

	client := &http.Client{
		Timeout: 500 * time.Millisecond,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:    roots,
				MinVersion: tls.VersionTLS12,
			},
		},
	}
	defer client.CloseIdleConnections()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- server.Start(ctx)
	}()

	url := "https://localhost:" +
		strings.TrimPrefix(address, "127.0.0.1:") + "/alerts"

	// Wait until HTTPS is serving, without using an arbitrary sleep.
	deadline := time.Now().Add(5 * time.Second)
	for {
		req, reqErr := http.NewRequest(
			http.MethodPost, url, strings.NewReader(validNotification),
		)
		if reqErr != nil {
			t.Fatal(reqErr)
		}

		req.Header.Set("Authorization", "Bearer "+serverTestToken)
		resp, callErr := client.Do(req)
		if callErr == nil {
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("expected HTTP 200, got %d", resp.StatusCode)
			}
			break
		}

		select {
		case startErr := <-done:
			t.Fatalf("server exited during startup: %v", startErr)
		default:
		}

		if time.Now().After(deadline) {
			t.Fatalf("HTTPS listener did not become ready: %v", callErr)
		}
		time.Sleep(20 * time.Millisecond)
	}

	if dispatcher.calls != 1 {
		t.Fatalf("expected one dispatch, got %d", dispatcher.calls)
	}

	unauthorized, err := http.NewRequest(
		http.MethodPost, url, strings.NewReader(validNotification),
	)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := client.Do(unauthorized)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected HTTP 401, got %d", resp.StatusCode)
	}

	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("graceful shutdown failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("HTTPS server did not stop after cancellation")
	}
}

func TestServerDoesNotNeedLeaderElection(t *testing.T) {
	server, _ := newServerTestFixture(t)
	if server.NeedLeaderElection() {
		t.Fatal("action receiver must not require leader election")
	}
}
