package credentials_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/credentials"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

func newStore(t *testing.T) (credentials.Store, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	s := credentials.ForPaths(paths.New(map[string]string{"HOME": home, "USERPROFILE": home}, paths.Current(), nil))
	if !strings.HasPrefix(s.Path(), home) || !strings.HasSuffix(s.Path(), filepath.Join("agent-config", "credentials.json")) {
		t.Fatalf("unexpected path %q", s.Path())
	}
	return s, home
}

func TestRoundTrip(t *testing.T) {
	s, _ := newStore(t)
	const u = "https://k.example.com"
	if err := s.Set(u, "tok-1"); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.Get(u)
	if err != nil || !ok || got != "tok-1" {
		t.Fatalf("Get = %q, %v, %v", got, ok, err)
	}
	if err := s.Delete(u); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Get(u); ok || err != nil {
		t.Fatalf("after Delete: ok=%v err=%v", ok, err)
	}
}

func TestTwoInstances(t *testing.T) {
	s, _ := newStore(t)
	a, b := "https://a.example.com", "https://b.example.com"
	if err := s.Set(a, "tok-a"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(b, "tok-b"); err != nil {
		t.Fatal(err)
	}
	for u, want := range map[string]string{a: "tok-a", b: "tok-b"} {
		if got, ok, err := s.Get(u); err != nil || !ok || got != want {
			t.Fatalf("Get(%s) = %q, %v, %v", u, got, ok, err)
		}
	}
	if err := s.Delete(a); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Get(a); ok {
		t.Error("a still present")
	}
	if got, ok, _ := s.Get(b); !ok || got != "tok-b" {
		t.Errorf("b = %q, %v", got, ok)
	}
}

func TestMissingFile(t *testing.T) {
	s, _ := newStore(t)
	if got, ok, err := s.Get("https://k.example.com"); got != "" || ok || err != nil {
		t.Fatalf("Get = %q, %v, %v", got, ok, err)
	}
	if err := s.Delete("https://k.example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Path()); !os.IsNotExist(err) {
		t.Errorf("Delete created a file: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(s.Path())); !os.IsNotExist(err) {
		t.Errorf("Delete created a directory: %v", err)
	}
}

func TestNormalizeURL(t *testing.T) {
	good := map[string]string{
		"https://k.example.com":       "https://k.example.com",
		"https://k.example.com/":      "https://k.example.com",
		"https://k.example.com///":    "https://k.example.com",
		"  https://k.example.com/  ":  "https://k.example.com",
		"HTTPS://K.Example.COM":       "https://k.example.com",
		"https://K.Example.com:443":   "https://k.example.com",
		"http://localhost:80/":        "http://localhost",
		"http://localhost:443":        "http://localhost:443",
		"https://k.example.com:80":    "https://k.example.com:80",
		"https://k.example.com:8443/": "https://k.example.com:8443",
		"https://x.io/kaneo/":         "https://x.io/kaneo",
		"https://x.io/a/b":            "https://x.io/a/b",
		"http://localhost:1337":       "http://localhost:1337",
	}
	for in, want := range good {
		got, err := credentials.NormalizeURL(in)
		if err != nil || got != want {
			t.Errorf("NormalizeURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{
		"", "   ", "ftp://k.example.com", "http://k.example.com:80/", "http://k.example.com:443", "k.example.com", "https://", "https:///path",
		"https://user:pw@k.example.com", "https://user@k.example.com",
		"https://k.example.com?a=b", "https://k.example.com?", "https://k.example.com#frag", "https://k.example.com#",
	} {
		if got, err := credentials.NormalizeURL(in); err == nil {
			t.Errorf("NormalizeURL(%q) = %q, want error", in, got)
		}
	}
}

func TestCheckScheme(t *testing.T) {
	cases := map[string]bool{
		"https://example.com":   true,
		"https://localhost":     true,
		"http://localhost:3000": true,
		"http://127.0.0.1:3000": true,
		"HTTP://LOCALHOST":      true,
		"http://example.com":    false,
		"HTTP://EXAMPLE.COM":    false,
		"http://localhost.evil": false,
		"http://127.0.0.2":      false,
		"http://[::1]:3000":     false,
		"ftp://localhost":       false,
		"http://sub.localhost":  false,
	}
	for raw, ok := range cases {
		if err := credentials.CheckScheme(raw); (err == nil) != ok {
			t.Errorf("CheckScheme(%s) = %v, want ok=%v", raw, err, ok)
		}
	}
}

func TestNormalizeURLEnforcesScheme(t *testing.T) {
	for _, in := range []string{"https://example.com", "http://localhost:3000", "http://127.0.0.1:3000"} {
		if _, err := credentials.NormalizeURL(in); err != nil {
			t.Errorf("NormalizeURL(%q) = %v, want ok", in, err)
		}
	}
	_, err := credentials.NormalizeURL("http://example.com")
	if err == nil || !strings.Contains(err.Error(), "must use https") || strings.Contains(err.Error(), "example.com") {
		t.Errorf("NormalizeURL(http://example.com) = %v", err)
	}
}

func TestGetNormalizesKey(t *testing.T) {
	s, _ := newStore(t)
	if err := s.Set("https://k.example.com", "tok-1"); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := s.Get("https://K.example.com/"); err != nil || !ok || got != "tok-1" {
		t.Fatalf("Get = %q, %v, %v", got, ok, err)
	}
}

func TestEmptyToken(t *testing.T) {
	s, _ := newStore(t)
	if err := s.Set("https://k.example.com", ""); err == nil {
		t.Fatal("want error")
	}
	if _, err := os.Stat(s.Path()); !os.IsNotExist(err) {
		t.Errorf("file written: %v", err)
	}
}

func TestCorruptFileDoesNotLeakContent(t *testing.T) {
	s, _ := newStore(t)
	if err := os.MkdirAll(filepath.Dir(s.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Path(), []byte(`{"instances": tok-SECRET-123`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := s.Get("https://k.example.com")
	if err == nil {
		t.Fatal("want error")
	}
	if strings.Contains(err.Error(), "tok-SECRET-123") {
		t.Errorf("error leaks content: %v", err)
	}
	if err := s.Set("https://k.example.com", "x"); err == nil || strings.Contains(err.Error(), "tok-SECRET-123") {
		t.Errorf("Set error = %v", err)
	}
}

func TestBadURLErrorDoesNotLeakUserinfo(t *testing.T) {
	s, _ := newStore(t)
	err := s.Set("https://user:pw-SECRET@x.io", "tok")
	if err == nil {
		t.Fatal("want error")
	}
	if strings.Contains(err.Error(), "pw-SECRET") {
		t.Errorf("error leaks userinfo: %v", err)
	}
	if _, _, err := s.Get("https://user:pw-SECRET@x.io"); err == nil || strings.Contains(err.Error(), "pw-SECRET") {
		t.Errorf("Get error = %v", err)
	}
}

func TestFileShapeAndNoTempLeftovers(t *testing.T) {
	s, _ := newStore(t)
	if err := s.Set("https://k.example.com/", "tok-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("https://k.example.com", "tok-2"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(data), "}\n") {
		t.Errorf("missing trailing newline: %q", data)
	}
	var f struct {
		Instances map[string]struct {
			Token string `json:"token"`
		} `json:"instances"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Instances) != 1 || f.Instances["https://k.example.com"].Token != "tok-2" {
		t.Errorf("unexpected content: %s", data)
	}
	if !strings.Contains(string(data), "\n  \"instances\"") {
		t.Errorf("not 2-space indented: %s", data)
	}
	entries, err := os.ReadDir(filepath.Dir(s.Path()))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".credentials-") {
			t.Errorf("leftover temp file %s", e.Name())
		}
	}
}

func TestTokensEmpty(t *testing.T) {
	s, _ := newStore(t)
	got, err := s.Tokens()
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("no file: Tokens = %v (nil=%v), %v", got, got == nil, err)
	}
	if err := os.MkdirAll(filepath.Dir(s.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Path(), []byte(`{"instances":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = s.Tokens()
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty instances: Tokens = %v (nil=%v), %v", got, got == nil, err)
	}
}

func TestTokensOne(t *testing.T) {
	s, _ := newStore(t)
	if err := s.Set("https://k.example.com", "fake-one"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Tokens()
	if err != nil || len(got) != 1 || got[0] != "fake-one" {
		t.Fatalf("Tokens = %v, %v", got, err)
	}
}

func TestTokensSeveral(t *testing.T) {
	s, _ := newStore(t)
	for u, tok := range map[string]string{
		"https://b.example.com": "fake-three",
		"https://a.example.com": "fake-two",
		"http://localhost:3000": "fake-one",
	} {
		if err := s.Set(u, tok); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"fake-one", "fake-two", "fake-three"}
	got, err := s.Tokens()
	if err != nil || len(got) != len(want) {
		t.Fatalf("Tokens = %v, %v", got, err)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Tokens[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if err := s.Delete("https://a.example.com"); err != nil {
		t.Fatal(err)
	}
	got, err = s.Tokens()
	if err != nil || len(got) != 2 || got[0] != "fake-one" || got[1] != "fake-three" {
		t.Errorf("after Delete: Tokens = %v, %v", got, err)
	}
}

func TestTokensInvalidFile(t *testing.T) {
	s, _ := newStore(t)
	if err := os.MkdirAll(filepath.Dir(s.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Path(), []byte(`{"instances": fake-leak-probe`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := s.Tokens()
	if err == nil {
		t.Fatalf("want error, got %d tokens", len(got))
	}
	if strings.Contains(err.Error(), "fake-leak-probe") {
		t.Errorf("error leaks content: %v", err)
	}
}

func TestTokensSkipsEmpty(t *testing.T) {
	s, _ := newStore(t)
	if err := os.MkdirAll(filepath.Dir(s.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	data := `{"instances":{"https://a.example.com":{"token":""},"https://b.example.com":{"token":"fake-two"}}}`
	if err := os.WriteFile(s.Path(), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := s.Tokens()
	if err != nil || len(got) != 1 || got[0] != "fake-two" {
		t.Fatalf("Tokens = %v, %v", got, err)
	}
}
