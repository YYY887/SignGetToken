package capture

import (
	"bufio"
	"context"
	"crypto/tls"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"checkin-diagnostics/internal/application/diagnostics"
	"checkin-diagnostics/internal/domain/authheader"
	"checkin-diagnostics/internal/infrastructure/platform"
)

type proxyServer struct {
	ctx         context.Context
	target      *url.URL
	certificate tls.Certificate
	route       platform.Route
	transport   *http.Transport
	timeout     time.Duration
	log         *slog.Logger
	server      *http.Server
	hits        chan diagnostics.Report
	mu          sync.Mutex
	closed      bool
	connections map[net.Conn]struct{}
	active      sync.WaitGroup
	pending     sync.Map
}

type pendingKey struct{}

func newProxy(ctx context.Context, target *url.URL, cert tls.Certificate, route platform.Route, transport *http.Transport, timeout time.Duration, logger *slog.Logger) *proxyServer {
	p := &proxyServer{ctx: ctx, target: target, certificate: cert, route: route, transport: transport,
		timeout: timeout, log: logger, hits: make(chan diagnostics.Report, 1), connections: make(map[net.Conn]struct{})}
	p.server = &http.Server{Handler: http.HandlerFunc(p.serveHTTP), ReadHeaderTimeout: timeout,
		IdleTimeout: timeout, WriteTimeout: timeout,
		BaseContext: func(net.Listener) context.Context { return ctx },
		ConnContext: func(ctx context.Context, conn net.Conn) context.Context {
			pending := make(chan diagnostics.Report, 1)
			p.pending.Store(conn, pending)
			return context.WithValue(ctx, pendingKey{}, pending)
		},
		ConnState: p.connectionState,
		ErrorLog:  slog.NewLogLogger(logger.Handler(), slog.LevelDebug)}
	return p
}

func (p *proxyServer) connectionState(conn net.Conn, state http.ConnState) {
	if state != http.StateIdle && state != http.StateClosed && state != http.StateHijacked {
		return
	}
	if value, ok := p.pending.Load(conn); ok && state != http.StateHijacked {
		select {
		case report := <-value.(chan diagnostics.Report):
			p.publish(report)
		default:
		}
	}
	if state == http.StateClosed || state == http.StateHijacked {
		p.pending.Delete(conn)
	}
}

func (p *proxyServer) publish(report diagnostics.Report) {
	select {
	case p.hits <- report:
	default:
	}
}

func (p *proxyServer) close() {
	p.mu.Lock()
	p.closed = true
	for conn := range p.connections {
		conn.Close()
	}
	p.mu.Unlock()
	p.server.Close()
	p.active.Wait()
	p.transport.CloseIdleConnections()
}

func (p *proxyServer) track(conn net.Conn) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		conn.Close()
		return false
	}
	p.connections[conn] = struct{}{}
	p.active.Add(1)
	return true
}

func (p *proxyServer) untrack(conn net.Conn) {
	conn.Close()
	p.mu.Lock()
	delete(p.connections, conn)
	p.mu.Unlock()
	p.active.Done()
}

func (p *proxyServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodConnect {
		if r.URL.Scheme != "http" || r.URL.Host == "" {
			http.Error(w, "explicit HTTP proxy required", http.StatusBadRequest)
			return
		}
		pending, _ := r.Context().Value(pendingKey{}).(chan diagnostics.Report)
		p.forward(w, r, nil, pending)
		return
	}
	host, port, err := net.SplitHostPort(r.Host)
	n, portErr := strconv.Atoi(port)
	if err != nil || host == "" || portErr != nil || n < 1 || n > 65535 {
		http.Error(w, "invalid CONNECT authority", http.StatusBadRequest)
		return
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijacking unavailable", http.StatusInternalServerError)
		return
	}
	conn, buffered, err := hijacker.Hijack()
	if err != nil {
		return
	}
	if !p.track(conn) {
		return
	}
	defer p.untrack(conn)
	if sameHostname(r.Host, p.target.Host) {
		conn.SetDeadline(time.Now().Add(p.timeout))
		if !connectOK(buffered) {
			return
		}
		p.intercept(conn, buffered.Reader, r.Host)
		return
	}
	p.tunnel(conn, buffered, r.Host)
}

func connectOK(buffered *bufio.ReadWriter) bool {
	if _, err := buffered.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return false
	}
	return buffered.Flush() == nil
}

func (p *proxyServer) intercept(conn net.Conn, reader *bufio.Reader, authority string) {
	secure := tls.Server(&bufferedConn{Conn: conn, reader: reader}, tlsConfig(p.certificate))
	if err := secure.HandshakeContext(p.ctx); err != nil {
		p.log.Warn("目标应用 TLS 握手失败，请检查证书信任或证书固定策略")
		return
	}
	secure.SetDeadline(time.Time{})
	pending := make(chan diagnostics.Report, 1)
	connection := &completionConn{Conn: secure, done: make(chan struct{}), completed: func() {
		select {
		case report := <-pending:
			p.publish(report)
		default:
		}
	}}
	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !sameAuthority(r.Host, authority) || (r.URL.Host != "" && !sameAuthority(r.URL.Host, authority)) {
				http.Error(w, "authority mismatch", http.StatusMisdirectedRequest)
				return
			}
			p.forward(w, r, &url.URL{Scheme: "https", Host: authority}, pending)
		}),
		ReadHeaderTimeout: p.timeout, ReadTimeout: p.timeout, WriteTimeout: p.timeout,
		BaseContext: func(net.Listener) context.Context { return p.ctx },
		ErrorLog:    slog.NewLogLogger(p.log.Handler(), slog.LevelDebug),
	}
	server.SetKeepAlivesEnabled(false)
	// The listener stays alive until the HTTP server finishes flushing and closes
	// this connection. Only then is the result published for automatic shutdown.
	listener := &singleListener{conn: connection}
	server.Serve(listener)
	server.Close()
}

func (p *proxyServer) forward(w http.ResponseWriter, r *http.Request, origin *url.URL, pending chan<- diagnostics.Report) {
	requestURL := *r.URL
	if origin != nil {
		requestURL.Scheme, requestURL.Host = origin.Scheme, origin.Host
	}
	targetDomain := sameHostname(requestURL.Host, p.target.Host)
	authorization, token, valid := authheader.Bearer(r.Header.Values("Authorization"))
	matched := targetDomain && valid
	if targetDomain && !valid {
		p.log.Debug("目标请求缺少单一有效 Bearer，继续等待")
	}
	report := diagnostics.Report{Method: r.Method, URL: requestURL.String(), Authorization: authorization, Token: token, ObservedAt: time.Now().UTC()}
	proxy := &httputil.ReverseProxy{
		Transport: p.transport,
		Rewrite: func(request *httputil.ProxyRequest) {
			request.Out.Header.Del("Proxy-Authorization")
			request.Out.Header.Del("Proxy-Connection")
			if origin != nil {
				request.Out.URL.Scheme = origin.Scheme
				request.Out.URL.Host = origin.Host
			}
		},
		ModifyResponse: func(response *http.Response) error {
			report.StatusCode = response.StatusCode
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			report.StatusCode = http.StatusBadGateway
			p.log.Warn("上游转发失败，请检查网络或上游代理")
			http.Error(w, "upstream unavailable", http.StatusBadGateway)
		},
		ErrorLog: slog.NewLogLogger(p.log.Handler(), slog.LevelDebug),
	}
	proxy.ServeHTTP(w, r)
	if matched && pending != nil {
		pending <- report
	}
}

func sameHostname(a, b string) bool {
	left, right := &url.URL{Host: a}, &url.URL{Host: b}
	return strings.EqualFold(left.Hostname(), right.Hostname())
}

func sameAuthority(a, b string) bool {
	canonical := func(value string) string {
		u := &url.URL{Host: value}
		port := u.Port()
		if port == "" {
			port = "443"
		}
		return net.JoinHostPort(strings.ToLower(u.Hostname()), port)
	}
	return canonical(a) == canonical(b)
}
