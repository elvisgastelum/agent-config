package kaneo

import (
	"net/url"
	"testing"
)

func TestCheckScheme(t *testing.T) {
	cases := map[string]bool{
		"https://example.com":   true,
		"https://localhost":     true,
		"http://localhost:3000": true,
		"http://127.0.0.1:3000": true,
		"http://example.com":    false,
		"http://localhost.evil": false,
		"http://127.0.0.2":      false,
		"http://[::1]:3000":     false,
		"ftp://localhost":       false,
		"http://sub.localhost":  false,
	}
	for raw, ok := range cases {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if err := checkScheme(u); (err == nil) != ok {
			t.Errorf("checkScheme(%s) = %v, want ok=%v", raw, err, ok)
		}
	}
}
