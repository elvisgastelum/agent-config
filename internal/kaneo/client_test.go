package kaneo_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/credentials"
	"github.com/elvisgastelum/agent-config/internal/kaneo"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

func newEnv(t *testing.T) (credentials.Store, paths.Paths) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	p := paths.New(map[string]string{"HOME": home, "USERPROFILE": home}, paths.Current(), nil)
	return credentials.ForPaths(p), p
}

type recorder struct {
	mu    sync.Mutex
	auths []string
	srv   *httptest.Server
}

func (r *recorder) seen() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.auths...)
}

func newServer(t *testing.T, h http.HandlerFunc) *recorder {
	t.Helper()
	r := &recorder{}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.auths = append(r.auths, req.Header.Get("Authorization"))
		r.mu.Unlock()
		h(w, req)
	}))
	t.Cleanup(r.srv.Close)
	return r
}

func okJSON(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"name":%q}`, name)
	}
}

func noSecret(t *testing.T, what string, err error, token string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: expected an error", what)
	}
	if strings.Contains(err.Error(), token) || strings.Contains(fmt.Sprintf("%+v", err), token) {
		t.Errorf("%s: error contains the token: %v", what, err)
	}
}

func TestTwoInstancesSideBySide(t *testing.T) {
	store, p := newEnv(t)
	a := newServer(t, okJSON("a"))
	b := newServer(t, okJSON("b"))
	if err := store.Set(a.srv.URL, "tok-alpha-SECRET"); err != nil {
		t.Fatal(err)
	}
	if err := store.Set(b.srv.URL, "tok-bravo-SECRET"); err != nil {
		t.Fatal(err)
	}
	clients, err := kaneo.Open(p, []kaneo.Instance{{Name: "alpha", URL: a.srv.URL}, {Name: "bravo", URL: b.srv.URL}}, kaneo.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		for _, n := range []string{"alpha", "bravo"} {
			var got struct{ Name string }
			if err := clients[n].Get(context.Background(), "/api/x?y=1", &got); err != nil {
				t.Fatal(err)
			}
			if got.Name != map[string]string{"alpha": "a", "bravo": "b"}[n] {
				t.Errorf("%s decoded %q", n, got.Name)
			}
		}
	}
	for _, s := range a.seen() {
		if s != "Bearer tok-alpha-SECRET" {
			t.Errorf("A saw %q", s)
		}
	}
	for _, s := range b.seen() {
		if s != "Bearer tok-bravo-SECRET" {
			t.Errorf("B saw %q", s)
		}
	}
	if len(a.seen()) != 4 || len(b.seen()) != 4 {
		t.Errorf("requests: A=%d B=%d", len(a.seen()), len(b.seen()))
	}
}

func TestOpenDuplicateName(t *testing.T) {
	_, p := newEnv(t)
	_, err := kaneo.Open(p, []kaneo.Instance{{Name: "work", URL: "http://localhost:1"}, {Name: "work", URL: "http://localhost:2"}}, kaneo.Options{})
	if err == nil || !strings.Contains(err.Error(), `"work"`) {
		t.Fatalf("err = %v", err)
	}
}

func TestUnauthorized(t *testing.T) {
	store, p := newEnv(t)
	s := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "bad token tok-SECRET-body", http.StatusUnauthorized)
	})
	store.Set(s.srv.URL, "tok-SECRET")
	c, err := kaneo.New(p, kaneo.Instance{Name: "work", URL: s.srv.URL}, kaneo.Options{})
	if err != nil {
		t.Fatal(err)
	}
	err = c.Get(context.Background(), "/api/me", nil)
	noSecret(t, "401", err, "tok-SECRET")
	if !errors.Is(err, kaneo.ErrUnauthorized) {
		t.Errorf("not ErrUnauthorized: %v", err)
	}
	var ke *kaneo.Error
	if !errors.As(err, &ke) || ke.StatusCode != 401 {
		t.Fatalf("errors.As: %v", err)
	}
	if !strings.Contains(err.Error(), `"work"`) || !strings.Contains(err.Error(), s.srv.URL) {
		t.Errorf("message lacks instance: %v", err)
	}
}

func TestNoTokenInErrors(t *testing.T) {
	const tok = "tok-leak-SECRET"
	store, p := newEnv(t)
	other := newServer(t, okJSON("x"))
	status := 500
	s := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, other.srv.URL+"/landed", http.StatusFound)
		case "/bad":
			w.Write([]byte("{not json"))
		default:
			http.Error(w, "body "+tok, status)
		}
	})
	store.Set(s.srv.URL, tok)
	store.Set(other.srv.URL, "tok-other")
	c, err := kaneo.New(p, kaneo.Instance{Name: "work", URL: s.srv.URL}, kaneo.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	noSecret(t, "500", c.Get(ctx, "/boom", nil), tok)
	status = 403
	err = c.Get(ctx, "/boom", nil)
	noSecret(t, "403", err, tok)
	if !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "/boom") {
		t.Errorf("403 message: %v", err)
	}
	var v map[string]any
	noSecret(t, "bad json", c.Get(ctx, "/bad", &v), tok)

	err = c.Get(ctx, "/redirect", nil)
	noSecret(t, "redirect", err, tok)
	var ke *kaneo.Error
	if !errors.As(err, &ke) || ke.StatusCode != 302 {
		t.Errorf("redirect error: %v", err)
	}
	if n := len(other.seen()); n != 0 {
		t.Errorf("redirect target received %d requests", n)
	}

	for _, path := range []string{"http://evil", "//evil", "/../x", "/a/../x", "x", "/a?u=http://evil", "/a/..#x", "/%2e%2e/x", "/a/%2E/x", "/a%2fb", "/%zz"} {
		noSecret(t, "path "+path, c.Get(ctx, path, nil), tok)
	}
	if n := len(s.seen()); n != 4 {
		t.Errorf("server saw %d requests, invalid paths must not be sent", n)
	}

	noSecret(t, "client %+v", errors.New(fmt.Sprintf("%+v %#v %v", c, c, c)), tok)

	// Missing token.
	store.Delete(s.srv.URL)
	err = c.Get(ctx, "/x", nil)
	if !errors.Is(err, kaneo.ErrNoToken) || !strings.Contains(err.Error(), `"work"`) {
		t.Errorf("missing token: %v", err)
	}

	// Closed server.
	store.Set(s.srv.URL, tok)
	s.srv.Close()
	noSecret(t, "closed", c.Get(ctx, "/x", nil), tok)
}

func TestHTTPSRule(t *testing.T) {
	store, p := newEnv(t)
	if _, err := kaneo.New(p, kaneo.Instance{URL: "http://example.com"}, kaneo.Options{}); err == nil || !strings.Contains(err.Error(), "must use https") {
		t.Errorf("http://example.com: %v", err)
	}
	for _, u := range []string{"http://localhost:1234", "http://127.0.0.1:1234", "https://example.com"} {
		c, err := kaneo.New(p, kaneo.Instance{URL: u}, kaneo.Options{})
		if err != nil {
			t.Errorf("%s: %v", u, err)
			continue
		}
		if c.Instance().Name != u {
			t.Errorf("default name = %q", c.Instance().Name)
		}
	}

	srv := httptest.NewTLSServer(okJSON("tls"))
	t.Cleanup(srv.Close)
	store.Set(srv.URL, "tok-tls")
	c, err := kaneo.NewWithStore(store, kaneo.Instance{Name: "tls", URL: srv.URL}, kaneo.Options{HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	var got struct{ Name string }
	if err := c.Get(context.Background(), "/", &got); err != nil || got.Name != "tls" {
		t.Fatalf("tls request: %v %+v", err, got)
	}
}

func TestRedactHeader(t *testing.T) {
	h := http.Header{}
	h.Set("Authorization", "Bearer secret")
	h.Set("Cookie", "a=b")
	h.Set("Accept", "application/json")
	r := kaneo.RedactHeader(h)
	if r.Get("Authorization") != "[REDACTED]" || r.Get("Cookie") != "[REDACTED]" || r.Get("Accept") != "application/json" {
		t.Errorf("redacted = %v", r)
	}
	if _, ok := r["Set-Cookie"]; ok {
		t.Error("absent key was added")
	}
	if h.Get("Authorization") != "Bearer secret" {
		t.Error("original mutated")
	}
}

func TestLoggingRedacts(t *testing.T) {
	const tok = "tok-log-SECRET"
	store, p := newEnv(t)
	fail := false
	s := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if fail {
			http.Error(w, "no", 500)
			return
		}
		okJSON("x")(w, r)
	})
	store.Set(s.srv.URL, tok)
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	c, err := kaneo.New(p, kaneo.Instance{Name: "logged", URL: s.srv.URL}, kaneo.Options{Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	c.Get(context.Background(), "/ok", nil)
	fail = true
	c.Get(context.Background(), "/fail", nil)
	out := buf.String()
	if !strings.Contains(out, "[REDACTED]") || !strings.Contains(out, "logged") || !strings.Contains(out, "kaneo request") {
		t.Errorf("log = %s", out)
	}
	if strings.Contains(out, tok) {
		t.Errorf("log contains token: %s", out)
	}
}

func TestTokenWithControlCharacters(t *testing.T) {
	store, p := newEnv(t)
	s := newServer(t, okJSON("x"))
	const tok = "tok-nl-SECRET\nX-Evil: 1"
	store.Set(s.srv.URL, tok)
	c, err := kaneo.New(p, kaneo.Instance{Name: "nl", URL: s.srv.URL}, kaneo.Options{})
	if err != nil {
		t.Fatal(err)
	}
	err = c.Get(context.Background(), "/x", nil)
	noSecret(t, "newline", err, "tok-nl-SECRET")
	if !strings.Contains(err.Error(), `"nl"`) {
		t.Errorf("error lacks instance: %v", err)
	}
	if len(s.seen()) != 0 {
		t.Error("request was sent")
	}
}

func TestResponseTooLarge(t *testing.T) {
	store, p := newEnv(t)
	s := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`"`))
		w.Write(bytes.Repeat([]byte("a"), 10<<20))
		w.Write([]byte(`"`))
	})
	const tok = "tok-large-SECRET"
	if err := store.Set(s.srv.URL, tok); err != nil {
		t.Fatal(err)
	}
	c, err := kaneo.New(p, kaneo.Instance{Name: "work", URL: s.srv.URL}, kaneo.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var out string
	err = c.Get(context.Background(), "/big", &out)
	noSecret(t, "large response", err, tok)
	if !strings.Contains(err.Error(), "larger than") {
		t.Errorf("large response: %v", err)
	}
}
