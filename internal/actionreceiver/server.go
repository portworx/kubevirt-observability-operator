package actionreceiver

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

const (
	DefaultListenAddress = ":9444"

	DefaultTLSCertFile = "/etc/kvo/action-receiver/tls/tls.crt"
	DefaultTLSKeyFile  = "/etc/kvo/action-receiver/tls/tls.key"
	DefaultTokenFile   = "/etc/kvo/action-receiver/auth/token"
)

// Server runs the authenticated HTTPS action receiver.
// It is registered as a controller-runtime manager Runnable.
type Server struct {
	ready           atomic.Bool
	Address         string
	CertFile        string
	KeyFile         string
	TokenFile       string
	Dispatcher      Dispatcher
	ShutdownTimeout time.Duration
}

// Ready reports whether the HTTPS receiver is running.
func (s *Server) Ready(_ *http.Request) error {
	if s == nil || !s.ready.Load() {
		return fmt.Errorf("action receiver is not ready")
	}
	return nil
}

// NeedLeaderElection allows every manager replica to receive alerts.
// Durable ActionRequest identity prevents duplicate execution.
func (s *Server) NeedLeaderElection() bool {
	return false
}

// Start runs the HTTPS receiver until the manager context is canceled.
func (s *Server) Start(ctx context.Context) error {
	if s == nil || s.Dispatcher == nil {
		return fmt.Errorf("action receiver dispatcher is not configured")
	}

	address := s.Address
	if address == "" {
		address = DefaultListenAddress
	}

	certFile := s.CertFile
	if certFile == "" {
		certFile = DefaultTLSCertFile
	}

	keyFile := s.KeyFile
	if keyFile == "" {
		keyFile = DefaultTLSKeyFile
	}

	tokenFile := s.TokenFile
	if tokenFile == "" {
		tokenFile = DefaultTokenFile
	}

	tokenBytes, err := os.ReadFile(tokenFile)
	if err != nil {
		return fmt.Errorf("read action receiver token: %w", err)
	}

	token := strings.TrimSpace(string(tokenBytes))
	if len(token) != 64 {
		return fmt.Errorf("action receiver token has invalid length")
	}

	decoded, err := hex.DecodeString(token)
	if err != nil || len(decoded) != 32 {
		return fmt.Errorf("action receiver token has invalid encoding")
	}

	certificate, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return fmt.Errorf("load action receiver TLS credentials: %w", err)
	}

	listener, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("listen for action alerts: %w", err)
	}

	server := &http.Server{
		Handler: &Handler{
			Token:      token,
			Dispatcher: s.Dispatcher,
		},
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}

	tlsListener := tls.NewListener(listener, &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{certificate},
	})

	errCh := make(chan error, 1)
	go func() {
		s.ready.Store(true)
		defer s.ready.Store(false)
		errCh <- server.Serve(tlsListener)
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("action receiver HTTPS server: %w", err)

	case <-ctx.Done():
		s.ready.Store(false)
		shutdownTimeout := s.ShutdownTimeout
		if shutdownTimeout <= 0 {
			shutdownTimeout = 10 * time.Second
		}

		shutdownCtx, cancel := context.WithTimeout(
			context.Background(),
			shutdownTimeout,
		)
		defer cancel()

		shutdownErr := server.Shutdown(shutdownCtx)

		// Force-close remaining connections if graceful shutdown
		// exceeded its deadline.
		if shutdownErr != nil {
			if err := server.Close(); err != nil &&
				!errors.Is(err, http.ErrServerClosed) {
				return fmt.Errorf(
					"shutdown action receiver: %w; close: %v",
					shutdownErr,
					err,
				)
			}
		}

		// Observe the serving goroutine after shutdown/close.
		serveErr := <-errCh

		if shutdownErr != nil {
			return fmt.Errorf(
				"shutdown action receiver HTTPS server: %w",
				shutdownErr,
			)
		}

		if serveErr != nil &&
			!errors.Is(serveErr, http.ErrServerClosed) {
			return fmt.Errorf(
				"action receiver stopped unexpectedly: %w",
				serveErr,
			)
		}

		return nil
	}
}
