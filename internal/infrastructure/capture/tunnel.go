package capture

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

func (p *proxyServer) tunnel(client net.Conn, buffered *bufio.ReadWriter, authority string) {
	upstream, err := p.dialTunnel(authority)
	if err != nil {
		buffered.WriteString("HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
		buffered.Flush()
		return
	}
	defer upstream.Close()
	if !connectOK(buffered) {
		return
	}
	client.SetDeadline(time.Now().Add(p.timeout))
	upstream.SetDeadline(time.Now().Add(p.timeout))
	stop := context.AfterFunc(p.ctx, func() { client.Close(); upstream.Close() })
	defer stop()
	done := make(chan struct{}, 2)
	copyStream := func(dst net.Conn, src io.Reader) {
		_, err := io.Copy(dst, src)
		if half, ok := dst.(interface{ CloseWrite() error }); ok && err == nil {
			half.CloseWrite()
		} else {
			dst.Close()
		}
		done <- struct{}{}
	}
	go copyStream(upstream, buffered.Reader)
	go copyStream(client, upstream)
	<-done
	<-done
}

func (p *proxyServer) dialTunnel(authority string) (net.Conn, error) {
	request := &http.Request{URL: &url.URL{Scheme: "https", Host: authority}}
	proxy, err := p.route.Proxy(request)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: p.timeout}
	if proxy == nil {
		return dialer.DialContext(p.ctx, "tcp", authority)
	}
	port := proxy.Port()
	if port == "" {
		port = "80"
		if proxy.Scheme == "https" {
			port = "443"
		}
	}
	conn, err := dialer.DialContext(p.ctx, "tcp", net.JoinHostPort(proxy.Hostname(), port))
	if err != nil {
		return nil, err
	}
	success := false
	defer func() {
		if !success {
			conn.Close()
		}
	}()
	conn.SetDeadline(time.Now().Add(p.timeout))
	rawConnection := conn
	stop := context.AfterFunc(p.ctx, func() { rawConnection.Close() })
	defer stop()
	if proxy.Scheme == "https" {
		tlsConn := tls.Client(conn, &tls.Config{ServerName: proxy.Hostname(), MinVersion: tls.VersionTLS12})
		if err := tlsConn.HandshakeContext(p.ctx); err != nil {
			return nil, err
		}
		conn = tlsConn
	}
	connect := &http.Request{Method: http.MethodConnect, URL: &url.URL{Host: authority}, Host: authority, Header: make(http.Header)}
	if proxy.User != nil {
		password, _ := proxy.User.Password()
		basic := base64.StdEncoding.EncodeToString([]byte(proxy.User.Username() + ":" + password))
		connect.Header.Set("Proxy-Authorization", "Basic "+basic)
	}
	if err := connect.Write(conn); err != nil {
		return nil, err
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, connect)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("上游 CONNECT 返回 HTTP %d", response.StatusCode)
	}
	success = true
	if reader.Buffered() > 0 {
		return &bufferedConn{Conn: conn, reader: reader}, nil
	}
	return conn, nil
}
