package platform

import (
	"net/http"
	"net/url"
	"testing"
)

func TestOriginalProxyRoutes(t *testing.T) {
	route, err := routeFromSettings(ProxySettings{Flags: 3, Server: "http=127.0.0.1:7897;https=127.0.0.1:7898", Bypass: "*.local;<local>"}, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ target, want string }{
		{"http://example.org/a", "http://127.0.0.1:7897"},
		{"https://example.org/a", "http://127.0.0.1:7898"},
		{"https://host.local/a", ""},
		{"http://intranet/a", ""},
	} {
		u, _ := url.Parse(test.target)
		proxy, err := route.Proxy(&http.Request{URL: u})
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		if proxy != nil {
			got = proxy.String()
		}
		if got != test.want {
			t.Fatalf("%s: %q, want %q", test.target, got, test.want)
		}
	}
}

func TestPACAndProxyLoops(t *testing.T) {
	if _, err := routeFromSettings(ProxySettings{Flags: 5, AutoConfigURL: "https://example.org/proxy.pac"}, ""); err == nil {
		t.Fatal("PAC without explicit route was accepted")
	}
	if _, err := routeFromSettings(ProxySettings{Flags: 5}, "direct"); err != nil {
		t.Fatal(err)
	}
	for _, proxy := range []string{"http://127.0.0.1:8899", "http://localhost:8899", "http://[::1]:8899"} {
		if err := explicitRoute(proxy).Validate("127.0.0.1:8899"); err == nil {
			t.Fatal("proxy loop accepted")
		}
	}
}
