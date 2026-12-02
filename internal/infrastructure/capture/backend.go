// Package capture implements a real, one-shot HTTPS interception proxy.
package capture

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"checkin-diagnostics/config"
	"checkin-diagnostics/internal/application/diagnostics"
	"checkin-diagnostics/internal/infrastructure/certificate"
	"checkin-diagnostics/internal/infrastructure/platform"
)

// Environment applies and restores the platform-specific proxy and trust state.
type Environment interface {
	Prepare(context.Context, string, []byte) (platform.Route, error)
	Restore(context.Context) error
}

// Backend owns the temporary listener, TLS authority, and forwarding connections.
type Backend struct {
	cfg config.Config
	env Environment
	log *slog.Logger
	// OnReady runs after the real proxy starts listening.
	OnReady func()
}

// NewBackend validates capture settings and required dependencies.
func NewBackend(cfg config.Config, env Environment, logger *slog.Logger) (*Backend, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if env == nil || logger == nil {
		return nil, errors.New("缺少系统环境或日志依赖")
	}
	return &Backend{cfg: cfg, env: env, log: logger}, nil
}

// Capture waits for traffic, forwards the response, restores settings, and exits.
func (b *Backend) Capture(ctx context.Context) (report diagnostics.Report, resultErr error) {
	target, _ := url.Parse(b.cfg.Target)
	ca, err := certificate.NewStore(b.cfg.DataDir).Ensure()
	if err != nil {
		return report, err
	}
	if time.Now().After(ca.Certificate.NotAfter) {
		return report, errors.New("本地 CA 已过期，请重新安装证书")
	}
	leaf, err := ca.Issue(target.Hostname())
	if err != nil {
		return report, err
	}
	if err := os.MkdirAll(b.cfg.DataDir, 0700); err != nil {
		return report, err
	}
	certPath := filepath.Join(b.cfg.DataDir, "ca.pem")
	if err := os.WriteFile(certPath, ca.PEM(), 0600); err != nil {
		return report, err
	}

	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", b.cfg.Listen)
	if err != nil {
		return report, fmt.Errorf("监听代理端口: %w", err)
	}
	defer listener.Close()

	scope, cancel := context.WithCancel(ctx)
	defer cancel()
	var proxy *proxyServer
	defer func() {
		// Cleanup must survive cancellation of the capture itself.
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		restoreErr := b.env.Restore(cleanup)
		if restoreErr != nil {
			restoreErr = fmt.Errorf("%w: %w", diagnostics.ErrRestore, restoreErr)
		}
		cancel()
		if proxy != nil {
			proxy.close()
		}
		resultErr = errors.Join(resultErr, restoreErr)
	}()
	route, err := b.env.Prepare(ctx, listener.Addr().String(), ca.Certificate.Raw)
	if err != nil {
		return report, err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = route.Proxy
	transport.DisableCompression = true
	transport.ResponseHeaderTimeout = b.cfg.IOTimeout
	transport.TLSHandshakeTimeout = b.cfg.IOTimeout
	transport.DialContext = (&net.Dialer{Timeout: b.cfg.IOTimeout, KeepAlive: 30 * time.Second}).DialContext
	defer transport.CloseIdleConnections()
	proxy = newProxy(scope, target, leaf, route, transport, b.cfg.IOTimeout, b.log)
	serveErr := make(chan error, 1)
	go func() { serveErr <- proxy.server.Serve(listener) }()
	if b.OnReady != nil {
		b.OnReady()
	}
	b.log.Info("真实抓包代理已就绪，请在原应用中打开签到页面",
		"listen", listener.Addr().String(), "target", b.cfg.Target,
		"ca_file", certPath, "system_proxy", b.cfg.SystemProxy, "certificate_installed", b.cfg.InstallCert)

	select {
	case report = <-proxy.hits:
		b.log.Info("已匹配请求并完成响应转发", "method", report.Method, "status", report.StatusCode)
		return report, nil
	case <-ctx.Done():
		return report, ctx.Err()
	case err := <-serveErr:
		if err == nil {
			err = errors.New("代理监听意外结束")
		}
		return report, err
	}
}

func tlsConfig(certificate tls.Certificate) *tls.Config {
	return &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}}
}
