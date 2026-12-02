package config

import (
	"io"
	"testing"
)

func TestParseRejectsInvalidCaptureSettings(t *testing.T) {
	for _, args := range [][]string{
		{"-target", "http://example.org/path"},
		{"-target", "https://user:password@example.org/path"},
		{"-target", "https://example.org:99999/path"},
		{"-listen", "0.0.0.0:8899"},
		{"-listen", "127.0.0.1:0"},
		{"-timeout", "0s"},
		{"-io-timeout", "-1s"},
		{"-upstream", "socks5://127.0.0.1:1080"},
		{"-upstream", "http://127.0.0.1:99999"},
	} {
		if _, err := Parse(args, io.Discard); err == nil {
			t.Fatalf("accepted invalid arguments: %v", args)
		}
	}
	if _, err := Parse(nil, io.Discard); err != nil {
		t.Fatal(err)
	}
}
