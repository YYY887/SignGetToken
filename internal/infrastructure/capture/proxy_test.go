package capture

import (
	"bufio"
	"bytes"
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

	"checkin-diagnostics/internal/infrastructure/platform"
)

func TestHTTPSCaptureForwardsEntireResponse(t *testing.T) {
	const authorization = "Bearer integration-test-only"
	body := strings.Repeat("response-data-", 100000)
	received := make(chan string, 1)
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- r.Header.Get("Authorization")
		w.Header().Set("Trailer", "X-Result")
		w.Header().Add("Set-Cookie", "one=1")
		w.Header().Add("Set-Cookie", "two=2")
		w.WriteHeader(http.StatusCreated)
		w.(http.Flusher).Flush()
		io.WriteString(w, body)
		w.Header().Set("X-Result", "complete")
	}))
	defer origin.Close()
	p, client, _ := testProxy(t, origin, platform.Route{})
	request, _ := http.NewRequest(http.MethodGet, origin.URL+"/api/checkin/available-rules?source=real", nil)
	request.Header.Set("Authorization", authorization)
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusCreated || string(payload) != body || response.Trailer.Get("X-Result") != "complete" || len(response.Cookies()) != 2 {
		t.Fatal("response status, body, trailers, or cookies changed during forwarding")
	}
	if got := <-received; got != authorization {
		t.Fatalf("origin header = %q", got)
	}
	select {
	case report := <-p.hits:
		if report.Authorization != authorization || report.Token != "integration-test-only" || report.StatusCode != http.StatusCreated {
			t.Fatalf("unexpected report: %+v", report)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("matching request was not captured after forwarding")
	}
}

func TestFilteringAndTunnelPassthrough(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "origin")
	}))
	defer origin.Close()
	anotherPort := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "same-domain-other-port")
	}))
	defer anotherPort.Close()
	otherCA, err := newAuthority("localhost")
	if err != nil {
		t.Fatal(err)
	}
	other := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "other")
	}))
	other.TLS = tlsConfig(otherCA.leaf)
	other.StartTLS()
	defer other.Close()
	p, client, _ := testProxy(t, origin, platform.Route{})
	otherRoot, err := x509.ParseCertificate(otherCA.der)
	if err != nil {
		t.Fatal(err)
	}
	client.Transport.(*http.Transport).TLSClientConfig.RootCAs.AddCert(otherRoot)
	otherURL := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	tests := []struct {
		url      string
		auth     []string
		captured bool
	}{
		{origin.URL + "/api/checkin/status", []string{"Bearer any-path"}, true},
		{origin.URL + "/api/checkin/available-rules/", []string{"Bearer trailing"}, true},
		{origin.URL + "/api/checkin/%61vailable-rules", []string{"Bearer escaped"}, true},
		{anotherPort.URL + "/other-port", []string{"Bearer other-port"}, true},
		{origin.URL + "/api/checkin/available-rules", nil, false},
		{origin.URL + "/api/checkin/available-rules", []string{"Basic abc"}, false},
		{origin.URL + "/api/checkin/available-rules", []string{"Bearer first", "Bearer second"}, false},
		{otherURL + "/api/checkin/available-rules", []string{"Bearer other-host"}, false},
		{origin.URL + "/api/checkin/available-rules", []string{"Bearer real-request"}, true},
	}
	for _, test := range tests {
		request, _ := http.NewRequest(http.MethodGet, test.url, nil)
		for _, value := range test.auth {
			request.Header.Add("Authorization", value)
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(test.url, otherURL) && !bytes.Equal(response.TLS.PeerCertificates[0].Raw, other.Certificate().Raw) {
			t.Fatal("non-target HTTPS traffic was intercepted")
		}
		select {
		case <-p.hits:
			if !test.captured {
				t.Fatalf("captured nonmatching request %s", test.url)
			}
		case <-time.After(30 * time.Millisecond):
			if test.captured {
				select {
				case <-p.hits:
				case <-time.After(3 * time.Second):
					t.Fatal("matching request not captured")
				}
			}
		}
	}
}

func TestHTTPDomainCaptureAndMethod(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		io.WriteString(w, strings.Repeat("plain-response", 10000))
	}))
	defer origin.Close()
	tlsOrigin := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer tlsOrigin.Close()
	p, client, _ := testProxy(t, tlsOrigin, platform.Route{})
	request, _ := http.NewRequest(http.MethodPost, origin.URL+"/different/path?real=1", strings.NewReader("request body"))
	request.Header.Set("Authorization", "Bearer plain-test")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || len(payload) != len("plain-response")*10000 {
		t.Fatal("plain response was incomplete")
	}
	select {
	case report := <-p.hits:
		if report.Token != "plain-test" || report.URL != request.URL.String() || report.Method != http.MethodPost {
			t.Fatalf("wrong report: %+v", report)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("HTTP domain request was not captured")
	}
}

func TestChainedProxyForHTTPSAndTunnels(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "through-upstream")
	}))
	defer origin.Close()
	upstreamTarget, _ := url.Parse("https://unused.invalid:443/capture")
	upstreamTransport := http.DefaultTransport.(*http.Transport).Clone()
	upstreamTransport.Proxy = nil
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	upstream := newProxy(context.Background(), upstreamTarget, tls.Certificate{}, platform.Route{}, upstreamTransport, 3*time.Second, logger)
	upstreamListener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go upstream.server.Serve(upstreamListener)
	defer upstream.close()
	proxyURL := "http://" + upstreamListener.Addr().String()
	p, client, _ := testProxy(t, origin, platform.Route{HTTP: proxyURL, HTTPS: proxyURL})
	request, _ := http.NewRequest(http.MethodGet, origin.URL+"/api/checkin/available-rules", nil)
	request.Header.Set("Authorization", "Bearer chained")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || string(payload) != "through-upstream" {
		t.Fatalf("chained response: %s, %v", payload, err)
	}
	select {
	case report := <-p.hits:
		if report.Token != "chained" {
			t.Fatal("wrong captured token")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("chained request not captured")
	}

	// Exercise this proxy's own CONNECT chaining for a different hostname.
	echo, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		conn, err := echo.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		io.Copy(conn, conn)
	}()
	localProxy, _ := client.Transport.(*http.Transport).Proxy(&http.Request{})
	conn, err := net.DialTimeout("tcp", localProxy.Host, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	_, port, _ := net.SplitHostPort(echo.Addr().String())
	authority := net.JoinHostPort("localhost", port)
	connect := &http.Request{Method: http.MethodConnect, URL: &url.URL{Host: authority}, Host: authority}
	if err := connect.Write(conn); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	connected, err := http.ReadResponse(reader, connect)
	if err != nil || connected.StatusCode != http.StatusOK {
		t.Fatalf("CONNECT failed: %v", err)
	}
	const message = "opaque-tunnel-data"
	if _, err := io.WriteString(conn, message); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(message))
	if _, err := io.ReadFull(reader, got); err != nil {
		t.Fatal(err)
	}
	if string(got) != message {
		t.Fatal("chained tunnel changed bytes")
	}
}

func TestCapturesHeaderEvenWhenUpstreamFails(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	p, client, logs := testProxy(t, origin, platform.Route{})
	origin.Close()
	p.transport.DialContext = func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("test upstream connection failure")
	}
	request, _ := http.NewRequest(http.MethodGet, origin.URL+"/api/checkin/available-rules", nil)
	request.Header.Set("Authorization", "Bearer dont-log-this")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d", response.StatusCode)
	}
	select {
	case report := <-p.hits:
		if report.Token != "dont-log-this" || report.StatusCode != http.StatusBadGateway {
			t.Fatal("failed request did not preserve its captured header")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("observed header was lost after upstream failure")
	}
	if strings.Contains(logs.String(), "dont-log-this") {
		t.Fatal("credential leaked into logs")
	}
}

func testProxy(t *testing.T, origin *httptest.Server, route platform.Route) (*proxyServer, *http.Client, *bytes.Buffer) {
	t.Helper()
	target, _ := url.Parse(origin.URL + "/api/checkin/available-rules")
	ca, err := newAuthority(target.Hostname())
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	certificate, err := x509.ParseCertificate(ca.der)
	if err != nil {
		t.Fatal(err)
	}
	roots.AddCert(certificate)
	roots.AddCert(origin.Certificate())
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = route.Proxy
	transport.TLSClientConfig = &tls.Config{RootCAs: roots}
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logs, nil))
	ctx, cancel := context.WithCancel(context.Background())
	p := newProxy(ctx, target, ca.leaf, route, transport, 3*time.Second, logger)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go p.server.Serve(listener)
	proxyURL, _ := url.Parse("http://" + listener.Addr().String())
	clientTransport := &http.Transport{Proxy: http.ProxyURL(proxyURL), TLSClientConfig: &tls.Config{RootCAs: roots}}
	t.Cleanup(func() { cancel(); p.close(); clientTransport.CloseIdleConnections() })
	return p, &http.Client{Transport: clientTransport, Timeout: 5 * time.Second}, logs
}
