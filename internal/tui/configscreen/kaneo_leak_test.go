package configscreen_test

// End-to-end token leak test through the Kaneo tab. Two instances are added with distinct
// canary tokens, a non-https entry is rejected, a Kaneo client talks to both servers, then one
// instance is removed with d/y. The canaries are looked for in every place a token could
// escape to. Sinks checked:
//
//  1. every file under the sandbox root and the env HOME other than credentials.json
//     (recursive, dotfiles, .git, config file, temp files);
//  2. Kaneo tab view/render output at every step (typed, saved, error, confirm, removed);
//  3. the status and error lines the screen shows;
//  4. client errors via Error(), %v/%+v/%#v/%q for success, 401, 403, 500, non-https,
//     no-token and transport error;
//  5. client String(), GoString() and %v/%+v/%#v of the client;
//  6. a slog Debug logger buffer passed as kaneo.Options.Logger;
//  7. os.Stdout and os.Stderr, captured through pipes for the whole test;
//  8. each httptest server receives only its own instance's token.
//
// credentials.json is the one place the tokens live: it must hold the expected tokens and not
// the removed ones, with mode 0600.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/exp/teatest"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/kaneo"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tui/apptest"
)

// leakTok is a canary token with a marker name that is safe to print.
type leakTok struct{ name, val string }

func leakNewTok(t *testing.T, name string) leakTok {
	t.Helper()
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return leakTok{name: name, val: "LEAKCANARY-" + name + "-" + hex.EncodeToString(b)}
}

// leakScan reports every token found in text, naming only the marker.
func leakScan(t *testing.T, label, text string, toks ...leakTok) {
	t.Helper()
	for _, tok := range toks {
		if strings.Contains(text, tok.val) {
			t.Errorf("token %s leaked into %s", tok.name, label)
		}
	}
}

// leakErr scans an error through Error() and the common fmt verbs.
func leakErr(t *testing.T, label string, err error, toks ...leakTok) {
	t.Helper()
	if err == nil {
		return
	}
	leakScan(t, label+" Error()", err.Error(), toks...)
	for _, verb := range []string{"%v", "%+v", "%#v", "%q"} {
		leakScan(t, label+" "+verb, fmt.Sprintf(verb, err), toks...)
	}
}

// leakClient scans every string form of a client.
func leakClient(t *testing.T, label string, c *kaneo.Client, toks ...leakTok) {
	t.Helper()
	leakScan(t, label+" String()", c.String(), toks...)
	leakScan(t, label+" GoString()", c.GoString(), toks...)
	for _, verb := range []string{"%v", "%+v", "%#v"} {
		leakScan(t, label+" client "+verb, fmt.Sprintf(verb, c), toks...)
	}
}

// leakCapture swaps os.Stdout and os.Stderr for pipes. The returned stop is idempotent: it
// restores the originals, waits for the drains and returns what was written.
func leakCapture(t *testing.T) func() string {
	t.Helper()
	origOut, origErr := os.Stdout, os.Stderr
	var bufs [2]bytes.Buffer
	var wg sync.WaitGroup
	var writers [2]*os.File
	for i := range writers {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		writers[i] = w
		wg.Add(1)
		go func(i int, r *os.File) {
			defer wg.Done()
			defer r.Close()
			_, _ = io.Copy(&bufs[i], r)
		}(i, r)
	}
	os.Stdout, os.Stderr = writers[0], writers[1]
	var once sync.Once
	var text string
	stop := func() string {
		once.Do(func() {
			os.Stdout, os.Stderr = origOut, origErr
			writers[0].Close()
			writers[1].Close()
			wg.Wait()
			text = bufs[0].String() + bufs[1].String()
		})
		return text
	}
	t.Cleanup(func() { stop() })
	return stop
}

// leakIsolate points every config location at temp dirs under home and makes repo the
// working directory, as a git repository.
func leakIsolate(t *testing.T, home, repo string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, k := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"} {
		dir := filepath.Join(home, "xdg-"+strings.ToLower(strings.TrimPrefix(k, "XDG_")))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv(k, dir)
	}
	if git, err := exec.LookPath("git"); err == nil {
		cmd := exec.Command(git, "init", "-q")
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git init: %v: %s", err, out)
		}
	} else if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)
}

// leakScanFiles reads every regular file under roots, dotfiles and .git included, except skip.
func leakScanFiles(t *testing.T, roots []string, skip string, toks ...leakTok) {
	t.Helper()
	skipAbs, _ := filepath.Abs(skip)
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.Type().IsRegular() {
				return nil
			}
			if abs, aerr := filepath.Abs(p); aerr == nil && filepath.Clean(abs) == filepath.Clean(skipAbs) {
				return nil
			}
			b, rerr := os.ReadFile(p)
			if rerr != nil {
				t.Errorf("read %s: %v", p, rerr)
				return nil
			}
			for _, tok := range toks {
				if bytes.Contains(b, []byte(tok.val)) {
					t.Errorf("token %s leaked into file %s", tok.name, p)
				}
			}
			return nil
		})
		if err != nil {
			t.Errorf("walk %s: %v", root, err)
		}
	}
}

// leakCheckCreds checks credentials.json holds the want tokens, none of gone, with mode 0600.
func leakCheckCreds(t *testing.T, path string, want, gone []leakTok) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tok := range want {
		if !bytes.Contains(raw, []byte(tok.val)) {
			t.Errorf("credentials.json lacks token %s", tok.name)
		}
	}
	for _, tok := range gone {
		if bytes.Contains(raw, []byte(tok.val)) {
			t.Errorf("credentials.json still holds token %s", tok.name)
		}
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("credentials.json mode = %v, want 0600", info.Mode().Perm())
		}
	}
}

// leakServer records every Authorization header it receives.
type leakServer struct {
	mu    sync.Mutex
	auths []string
	srv   *httptest.Server
}

func (s *leakServer) seen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.auths...)
}

func leakNewServer(t *testing.T) *leakServer {
	t.Helper()
	s := &leakServer{}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.auths = append(s.auths, r.Header.Get("Authorization"))
		s.mu.Unlock()
		switch r.URL.Path {
		case "/ok":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{}`)
		case "/unauthorized":
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		case "/forbidden":
			http.Error(w, "forbidden", http.StatusForbidden)
		default:
			http.Error(w, "server error", http.StatusInternalServerError)
		}
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func leakCheckServer(t *testing.T, name string, s *leakServer, own, other leakTok) {
	t.Helper()
	seen := s.seen()
	if len(seen) == 0 {
		t.Errorf("server %s saw no request", name)
	}
	for _, h := range seen {
		if h != "Bearer "+own.val {
			t.Errorf("server %s saw an Authorization header that is not its own token %s", name, own.name)
		}
		if strings.Contains(h, other.val) {
			t.Errorf("server %s received token %s of the other instance", name, other.name)
		}
	}
}

type leakFailRT struct{}

func (leakFailRT) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("simulated transport failure")
}

func leakGet(c *kaneo.Client, path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return c.Get(ctx, path, nil)
}

// leakRunCases runs success, 401, 403, 500 and transport error against one instance.
func leakRunCases(t *testing.T, p paths.Paths, inst kaneo.Instance, logger *slog.Logger, toks ...leakTok) {
	t.Helper()
	c, err := kaneo.New(p, inst, kaneo.Options{Logger: logger})
	if err != nil {
		t.Fatalf("%s: %v", inst.Name, err)
	}
	leakClient(t, inst.Name, c, toks...)
	if err := leakGet(c, "/ok"); err != nil {
		t.Errorf("%s success: %v", inst.Name, err)
	}
	for _, tc := range []struct {
		path   string
		status int
	}{{"/unauthorized", 401}, {"/forbidden", 403}, {"/boom", 500}} {
		err := leakGet(c, tc.path)
		label := fmt.Sprintf("%s %d error", inst.Name, tc.status)
		var ke *kaneo.Error
		if !errors.As(err, &ke) || ke.StatusCode != tc.status {
			t.Errorf("%s: got %v", label, err)
		}
		if tc.status == 401 && !errors.Is(err, kaneo.ErrUnauthorized) {
			t.Errorf("%s: not ErrUnauthorized", label)
		}
		leakErr(t, label, err, toks...)
	}
	tc, err := kaneo.New(p, inst, kaneo.Options{Logger: logger, HTTPClient: &http.Client{Transport: leakFailRT{}}})
	if err != nil {
		t.Fatal(err)
	}
	terr := leakGet(tc, "/ok")
	if terr == nil {
		t.Errorf("%s transport error: expected an error", inst.Name)
	}
	leakErr(t, inst.Name+" transport error", terr, toks...)
	leakClient(t, inst.Name+" transport", tc, toks...)
}

// leakRunNoToken checks that an instance without a stored token fails with ErrNoToken.
func leakRunNoToken(t *testing.T, p paths.Paths, inst kaneo.Instance, logger *slog.Logger, toks ...leakTok) {
	t.Helper()
	c, err := kaneo.New(p, inst, kaneo.Options{Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	err = leakGet(c, "/ok")
	if !errors.Is(err, kaneo.ErrNoToken) {
		t.Errorf("%s: err = %v, want ErrNoToken", inst.Name, err)
	}
	leakErr(t, inst.Name+" no-token error", err, toks...)
	leakClient(t, inst.Name+" no-token", c, toks...)
}

func TestKaneoTokenLeakEndToEnd(t *testing.T) {
	stop := leakCapture(t)
	tokA, tokB := leakNewTok(t, "A"), leakNewTok(t, "B")
	toks := []leakTok{tokA, tokB}
	srvA, srvB := leakNewServer(t), leakNewServer(t)

	s := start(t, nil)
	leakIsolate(t, s.Env.Home, s.Env.Project)
	p := s.App.Paths()
	credPath := p.CredentialsPath()

	var transcript strings.Builder
	add := func(out string) { transcript.WriteString(out + "\n") }
	rest := func(s *session) {
		s.Press("esc")
		s.Finish()
		b, err := io.ReadAll(s.TM.FinalOutput(t, teatest.WithFinalTimeout(apptest.Timeout)))
		if err != nil {
			t.Fatal(err)
		}
		add(string(b))
		add(s.seen.String())
	}

	s.toKaneo()
	s.addInstance("alpha", srvA.srv.URL, tokA.val)
	add(s.waitMore("Saved alpha to"))
	s.addInstance("bravo", srvB.srv.URL, tokB.val)
	add(s.waitMore("Saved bravo to"))

	// Error step: a non-https URL is rejected on screen, then the entry is cancelled.
	s.Press("enter")
	add(s.waitMore("name"))
	s.typeText("gamma")
	s.Press("enter")
	add(s.waitMore("URL"))
	s.typeText("http://kaneo.example.com")
	s.Press("enter")
	add(s.waitMore("must use https"))
	s.Press("esc")
	add(s.waitMore("Cancelled"))
	rest(s)

	instA := kaneo.Instance{Name: "alpha", URL: srvA.srv.URL}
	instB := kaneo.Instance{Name: "bravo", URL: srvB.srv.URL}
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	leakRunCases(t, p, instA, logger, toks...)
	leakRunCases(t, p, instB, logger, toks...)
	leakRunNoToken(t, p, kaneo.Instance{Name: "ghost", URL: "http://127.0.0.1:1"}, logger, toks...)
	if _, err := kaneo.New(p, kaneo.Instance{Name: "plain", URL: "http://kaneo.example.com"}, kaneo.Options{Logger: logger}); err == nil {
		t.Errorf("non-https: expected an error")
	} else {
		leakErr(t, "non-https error", err, toks...)
	}
	leakCheckCreds(t, credPath, toks, nil)

	// Removal: the cursor rests on the first instance, alpha.
	s2 := reopen(t, s)
	s2.toKaneo("alpha", "bravo")
	s2.Press("d")
	add(s2.waitMore("Remove alpha?"))
	s2.Press("y")
	add(s2.waitMore("Removed alpha"))
	s2.Press("esc")
	s2.Finish()
	rest2, err := io.ReadAll(s2.TM.FinalOutput(t, teatest.WithFinalTimeout(apptest.Timeout)))
	if err != nil {
		t.Fatal(err)
	}
	add(string(rest2))
	add(s2.seen.String())
	assertNoTokenLeak(t, s2, rest2, tokA.val, tokB.val)

	// After removal: only bravo and its token remain.
	leakCheckCreds(t, credPath, []leakTok{tokB}, []leakTok{tokA})
	if got := load(t, s.App).KaneoInstances; len(got) != 1 || got[0] != (config.KaneoInstance{Name: "bravo", URL: srvB.srv.URL}) {
		t.Errorf("instances = %+v, want only bravo", got)
	}
	leakRunNoToken(t, p, instA, logger, toks...)
	cB, err := kaneo.New(p, instB, kaneo.Options{Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	if err := leakGet(cB, "/ok"); err != nil {
		t.Errorf("bravo after the removal: %v", err)
	}
	leakCheckServer(t, "A", srvA, tokA, tokB)
	leakCheckServer(t, "B", srvB, tokB, tokA)

	captured := stop()
	if logBuf.Len() == 0 {
		t.Errorf("the logger wrote no records")
	}
	leakScan(t, "the screen transcript", transcript.String(), toks...)
	leakScan(t, "slog debug buffer", logBuf.String(), toks...)
	leakScan(t, "captured stdout/stderr", captured, toks...)
	roots := []string{s.Env.Root}
	if rel, err := filepath.Rel(s.Env.Root, s.Env.Home); err != nil || strings.HasPrefix(rel, "..") {
		roots = append(roots, s.Env.Home)
	}
	leakScanFiles(t, roots, credPath, toks...)
}
