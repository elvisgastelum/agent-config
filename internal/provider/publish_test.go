package provider

import "testing"

func TestWebPort(t *testing.T) {
	for url, want := range map[string]string{
		"http://h/o/r":             "",
		"http://h:80/o/r":          "",
		"http://h:443/o/r":         "443",
		"https://h:443/o/r":        "",
		"HTTPS://h:443/o/r":        "",
		"https://h:80/o/r":         "80",
		"https://h:8443/o/r":       "8443",
		"https://u:p@h/o/r":        "",
		"https://u:p@x@h:8443/o/r": "8443",
		"https://u:p@h/o/r@x:1":    "",
		"ssh://h:22/o/r":           "",
		"ssh://git@h:2222/o/r":     "",
		"git@h:o/r.git":            "",
		"h:8443/o/r":               "",
	} {
		if got := webPort(url); got != want {
			t.Errorf("webPort(%q) = %q, want %q", url, got, want)
		}
	}
}
