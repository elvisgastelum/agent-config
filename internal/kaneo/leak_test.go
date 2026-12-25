package kaneo_test

// End-to-end token leak test for two Kaneo instances. Two distinct canary tokens are stored,
// every kind of request outcome is run against both servers, and the canaries are then looked
// for in every place a token could escape to. Sinks checked:
//
//  1. every file under the temp HOME and temp repo other than credentials.json (recursive,
//     dotfiles, .git, config file, temp files);
//  2. (Kaneo tab view/render output: covered by internal/tui/configscreen/kaneo_leak_test.go);
//  3. (status and error lines of the screen: covered by the same configscreen test);
//  4. client errors via Error(), %v/%+v/%#v/%q for success, 401, 403, 500, non-https, no-token
//     and transport error;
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
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/credentials"
	"github.com/elvisgastelum/agent-config/internal/kaneo"
	"github.com/elvisgastelum/agent-config/internal/paths"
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

// leakIsolate points every config location at temp dirs and returns the temp HOME and repo.
func leakIsolate(t *testing.T) (home, repo string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, k := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"} {
		dir := filepath.Join(home, "xdg-"+strings.ToLower(strings.TrimPrefix(k, "XDG_")))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv(k, dir)
	}
	repo = t.TempDir()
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
	return home, repo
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

// leakHandler answers by path; no body ever holds a token.
func leakHandler(w http.ResponseWriter, r *http.Request) {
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
}

type leakFailRT struct{}

func (leakFailRT) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("simulated transport failure")
}

// leakRunCases runs success, 401, 403, 500 and transport error against one instance.
func leakRunCases(t *testing.T, p paths.Paths, inst kaneo.Instance, logger *slog.Logger, toks ...leakTok) {
	t.Helper()
	c, err := kaneo.New(p, inst, kaneo.Options{Logger: logger})
	if err != nil {
		t.Fatalf("%s: %v", inst.Name, err)
	}
	leakClient(t, inst.Name, c, toks...)
	do := func(cl *kaneo.Client, path string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return cl.Get(ctx, path, nil)
	}
	if err := do(c, "/ok"); err != nil {
		t.Errorf("%s success: %v", inst.Name, err)
	}
	for _, tc := range []struct {
		path   string
		status int
	}{{"/unauthorized", 401}, {"/forbidden", 403}, {"/boom", 500}} {
		err := do(c, tc.path)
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
	terr := do(tc, "/ok")
	if terr == nil {
		t.Errorf("%s transport error: expected an error", inst.Name)
	}
	leakErr(t, inst.Name+" transport error", terr, toks...)
	leakClient(t, inst.Name+" transport", tc, toks...)
}

// leakRunNoToken checks the no-token and non-https errors.
func leakRunNoToken(t *testing.T, p paths.Paths, inst kaneo.Instance, logger *slog.Logger, toks ...leakTok) {
	t.Helper()
	c, err := kaneo.New(p, inst, kaneo.Options{Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = c.Get(ctx, "/ok", nil)
	if !errors.Is(err, kaneo.ErrNoToken) {
		t.Errorf("%s: err = %v, want ErrNoToken", inst.Name, err)
	}
	leakErr(t, inst.Name+" no-token error", err, toks...)
	leakClient(t, inst.Name+" no-token", c, toks...)
}

func leakCheckServer(t *testing.T, name string, r *recorder, own leakTok, other leakTok) {
	t.Helper()
	seen := r.seen()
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

func TestTokenLeakTwoInstances(t *testing.T) {
	stop := leakCapture(t)
	home, repo := leakIsolate(t)
	tokA, tokB := leakNewTok(t, "A"), leakNewTok(t, "B")
	toks := []leakTok{tokA, tokB}

	p := paths.New(map[string]string{"HOME": home, "USERPROFILE": home}, paths.Current(), nil)
	store := credentials.ForPaths(p)
	credPath := store.Path()
	srvA, srvB := newServer(t, leakHandler), newServer(t, leakHandler)
	instA := kaneo.Instance{Name: "alpha", URL: srvA.srv.URL}
	instB := kaneo.Instance{Name: "bravo", URL: srvB.srv.URL}
	if err := store.Set(instA.URL, tokA.val); err != nil {
		t.Fatal(err)
	}
	if err := store.Set(instB.URL, tokB.val); err != nil {
		t.Fatal(err)
	}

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

	// Deleting A's token leaves B working.
	if err := store.Delete(instA.URL); err != nil {
		t.Fatal(err)
	}
	leakRunNoToken(t, p, instA, logger, toks...)
	cB, err := kaneo.New(p, instB, kaneo.Options{Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := cB.Get(ctx, "/ok", nil); err != nil {
		t.Errorf("bravo after alpha delete: %v", err)
	}
	leakCheckCreds(t, credPath, []leakTok{tokB}, []leakTok{tokA})

	leakCheckServer(t, "A", srvA, tokA, tokB)
	leakCheckServer(t, "B", srvB, tokB, tokA)

	captured := stop()
	if logBuf.Len() == 0 {
		t.Errorf("the logger wrote no records")
	}
	leakScan(t, "slog debug buffer", logBuf.String(), toks...)
	leakScan(t, "captured stdout/stderr", captured, toks...)
	leakScanFiles(t, []string{home, repo}, credPath, toks...)
}
