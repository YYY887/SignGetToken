package platform

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
)

// Route preserves the original upstream proxy for HTTP and HTTPS requests.
type Route struct {
	HTTP   string
	HTTPS  string
	Bypass string
}

func explicitRoute(upstream string) Route {
	if upstream == "direct" {
		return Route{}
	}
	return Route{HTTP: upstream, HTTPS: upstream}
}

func routeFromSettings(settings ProxySettings, override string) (Route, error) {
	if override != "" {
		return explicitRoute(override), nil
	}
	if settings.Flags&2 == 0 {
		if settings.Flags&12 != 0 {
			return Route{}, errors.New("原代理使用 PAC/自动发现，请用 -upstream 指定转发代理，或用 -upstream direct 直连")
		}
		return Route{}, nil
	}
	route := Route{Bypass: settings.Bypass}
	for _, entry := range strings.Split(settings.Server, ";") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		scheme, address, specific := strings.Cut(entry, "=")
		if !specific {
			address = scheme
		}
		if !strings.Contains(address, "://") {
			address = "http://" + address
		}
		switch {
		case !specific:
			route.HTTP, route.HTTPS = address, address
		case scheme == "http":
			route.HTTP = address
		case scheme == "https":
			route.HTTPS = address
		}
	}
	if route.HTTP == "" && route.HTTPS == "" {
		return Route{}, errors.New("原系统代理没有可用的 HTTP(S) 配置，请用 -upstream 指定转发方式")
	}
	return route, nil
}

// Validate rejects unsupported upstreams and proxy loops.
func (r Route) Validate(listen string) error {
	listenHost, listenPort, _ := net.SplitHostPort(listen)
	for _, address := range []string{r.HTTP, r.HTTPS} {
		if address == "" {
			continue
		}
		u, err := url.Parse(address)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return errors.New("上游代理必须使用 HTTP 或 HTTPS")
		}
		port := u.Port()
		if port == "" {
			port = "80"
			if u.Scheme == "https" {
				port = "443"
			}
		}
		ip := net.ParseIP(u.Hostname())
		if port == listenPort && (strings.EqualFold(u.Hostname(), listenHost) || strings.EqualFold(u.Hostname(), "localhost") || ip.IsLoopback()) {
			return fmt.Errorf("上游代理与抓包监听端口相同，可能形成循环: %s", listen)
		}
	}
	return nil
}

// Proxy selects an upstream without consulting the temporary system settings.
func (r Route) Proxy(request *http.Request) (*url.URL, error) {
	host := strings.ToLower(request.URL.Hostname())
	for _, pattern := range strings.Split(r.Bypass, ";") {
		pattern = strings.ToLower(strings.TrimSpace(pattern))
		if pattern == "<local>" && !strings.ContainsAny(host, ".:") {
			return nil, nil
		}
		if pattern != "" {
			if matched, _ := path.Match(pattern, host); matched {
				return nil, nil
			}
		}
	}
	address := r.HTTP
	if request.URL.Scheme == "https" {
		address = r.HTTPS
	}
	if address == "" {
		return nil, nil
	}
	return url.Parse(address)
}
