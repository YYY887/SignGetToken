package capture

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"checkin-diagnostics/config"
	"checkin-diagnostics/internal/infrastructure/platform"
)

type testEnvironment struct {
	ready             chan struct{}
	err               error
	restored          bool
	restoreContextErr error
	certificate       []byte
	restoreErr        error
}

func (e *testEnvironment) Prepare(_ context.Context, _ string, der []byte) (platform.Route, error) {
	e.certificate = der
	close(e.ready)
	return platform.Route{}, e.err
}
func (e *testEnvironment) Restore(ctx context.Context) error {
	e.restored = true
	e.restoreContextErr = ctx.Err()
	return e.restoreErr
}

func TestBackendCompletesRealRequestThenRestores(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, strings.Repeat("whole-response", 10000))
	}))
	defer origin.Close()
	// Configure the same upstream trust that an installed server certificate
	// supplies in production, without changing this computer's certificate store.
	originalTransport := http.DefaultTransport
	transport := originalTransport.(*http.Transport).Clone()
	upstreamRoots := x509.NewCertPool()
	upstreamRoots.AddCert(origin.Certificate())
	transport.TLSClientConfig = &tls.Config{RootCAs: upstreamRoots}
	http.DefaultTransport = transport
	defer func() { http.DefaultTransport = originalTransport; transport.CloseIdleConnections() }()

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	cfg := config.Default()
	cfg.Listen, cfg.DataDir, cfg.Target = address, t.TempDir(), origin.URL
	cfg.SystemProxy, cfg.InstallCert = false, false
	env := &testEnvironment{ready: make(chan struct{})}
	backend, err := NewBackend(cfg, env, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		report, err := backend.Capture(ctx)
		if err == nil && report.Token != "backend-real-request" {
			err = errors.New("wrong result")
		}
		done <- err
	}()
	<-env.ready
	ca, err := x509.ParseCertificate(env.certificate)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	proxyURL, _ := url.Parse("http://" + address)
	clientTransport := &http.Transport{Proxy: http.ProxyURL(proxyURL), TLSClientConfig: &tls.Config{RootCAs: roots}}
	defer clientTransport.CloseIdleConnections()
	client := &http.Client{Transport: clientTransport, Timeout: 5 * time.Second}
	request, _ := http.NewRequest(http.MethodGet, origin.URL+"/any/authenticated/endpoint", nil)
	request.Header.Set("Authorization", "Bearer backend-real-request")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || len(payload) != len("whole-response")*10000 {
		t.Fatal("capture truncated the client response")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !env.restored || env.restoreContextErr != nil {
		t.Fatal("platform state was not restored before completion")
	}
	conn, err := net.DialTimeout("tcp", address, time.Second)
	if err == nil {
		conn.Close()
		t.Fatal("capture listener was left open")
	}
}

func TestBackendRestoresOnCancelAndSetupFailure(t *testing.T) {
	for _, setupFails := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancel", true: "setup-failure"}[setupFails], func(t *testing.T) {
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			address := listener.Addr().String()
			listener.Close()
			cfg := config.Default()
			cfg.Listen, cfg.DataDir = address, t.TempDir()
			cfg.SystemProxy, cfg.InstallCert = false, false
			env := &testEnvironment{ready: make(chan struct{})}
			if setupFails {
				env.err = errors.New("setup interrupted")
			}
			backend, err := NewBackend(cfg, env, slog.New(slog.NewTextHandler(io.Discard, nil)))
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { _, err := backend.Capture(ctx); done <- err }()
			<-env.ready
			cancel()
			select {
			case err := <-done:
				if err == nil || !env.restored || env.restoreContextErr != nil {
					t.Fatalf("cleanup failed: err=%v, restored=%v, cleanup-context=%v", err, env.restored, env.restoreContextErr)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("capture did not stop")
			}
			conn, err := net.DialTimeout("tcp", address, time.Second)
			if err == nil {
				conn.Close()
				t.Fatal("listener remained open")
			}
		})
	}
}
