package planrepo_test

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// writeSettings writes the committed settings of a code repo at root.
func writeSettings(t *testing.T, root, text string) {
	t.Helper()
	dir := filepath.Join(root, ".plans")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func locate(t *testing.T, data, remote string) *planrepo.Clone {
	t.Helper()
	c, err := planrepo.Locate(data, remote, "app")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCloneFolder(t *testing.T) {
	data := t.TempDir()
	want := locate(t, data, "https://git.example.com/team/plans.git")
	for _, same := range []string{"git@git.example.com:team/plans.git", "ssh://git@GIT.example.com:22/team/plans", "https://git.example.com/team/plans/"} {
		if got := locate(t, data, same); got.Home != want.Home {
			t.Errorf("%s: %s, want %s", same, got.Home, want.Home)
		}
	}
	safe := regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,15}-[0-9a-f]{24}$`)
	seen := map[string]string{want.Home: "team/plans"}
	for _, remote := range []string{
		"https://git.example.com/Team/plans", // another repo on a server that tells case apart
		"https://con/nul", "https://git.example.com/a:b*c/%2e%2e", "https://git.example.com/-/-",
		"https://git.example.com/équipe/計画", "https://git.example.com/" + strings.Repeat("long/", 60) + "x",
	} {
		c := locate(t, data, remote)
		if rel, err := filepath.Rel(filepath.Join(data, "plan-repos"), c.Home); err != nil || !safe.MatchString(rel) {
			t.Errorf("%s: folder %q, %v", remote, rel, err)
		}
		// Different also where the file system ignores case.
		if other := seen[strings.ToLower(c.Home)]; other != "" {
			t.Errorf("%s shares its folder with %s", remote, other)
		}
		seen[strings.ToLower(c.Home)] = remote
	}
	for _, bad := range []string{"", "/etc", "../x", "file:///etc", "https://h.example.com/../x", `C:\x`, "C:/x"} {
		if c, err := planrepo.Locate(data, bad, "app"); err == nil {
			t.Errorf("%q: %+v, want an error", bad, c)
		}
	}
	if _, err := planrepo.Locate("relative", "https://h.example.com/x", "app"); err == nil {
		t.Error("a relative data folder was taken")
	}
}

func TestFind(t *testing.T) {
	data := t.TempDir()
	connected := `{"planRepo": {"remote": "git@h.example.com:t/p.git", "product": "app"}}`
	for name, c := range map[string]struct {
		text      string
		connected bool
		err       string
	}{
		"no plan repo":                {text: `{"tracking": "local"}`},
		"broken, without a plan repo": {text: `{"tracking": `},
		"connected":                   {text: connected, connected: true},
		"broken, with a plan repo":    {text: connected[:len(connected)-1], err: "settings.json"},
		"a folder of the machine":     {text: `{"planRepo": {"remote": "/etc", "product": "app"}}`, err: "planRepo.remote"},
		"a relative folder":           {text: `{"planRepo": {"remote": "../../x", "product": "app"}}`, err: "planRepo.remote"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeSettings(t, root, c.text)
			clone, err := planrepo.Find(data, root)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) || clone != nil {
					t.Fatalf("%+v, %v", clone, err)
				}
				return
			}
			if err != nil || (clone != nil) != c.connected {
				t.Fatalf("%+v, %v", clone, err)
			}
		})
	}
	if c, err := planrepo.Find(data, t.TempDir()); c != nil || err != nil {
		t.Errorf("no settings file: %+v, %v", c, err)
	}
	odd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(odd, ".plans", "settings.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if c, err := planrepo.Find(data, odd); c != nil || err != nil {
		t.Errorf("a folder in its place: %+v, %v", c, err)
	}
	entries, err := os.ReadDir(data)
	if err != nil || len(entries) != 0 {
		t.Errorf("Find wrote %v, %v", entries, err)
	}
}

func TestEnter(t *testing.T) {
	ctx := context.Background()
	c := locate(t, t.TempDir(), planrepotest.PlanRemote)
	refused := func(what string, want func(error) bool) {
		t.Helper()
		if _, _, err := c.Enter(ctx); err == nil || !want(err) {
			t.Errorf("%s: %v", what, err)
		}
	}
	missing := func(err error) bool {
		var none *planrepo.NoCloneError
		return errors.As(err, &none) && strings.Contains(err.Error(), "git.example.com/team/plans")
	}
	mkdir := func(dir string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	refused("nothing there", missing)
	if _, err := os.Lstat(c.Home); err == nil {
		t.Error("Enter made the folder of a clone that is not there")
	}
	if err := c.Prepare(); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(c.Home); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o700 {
		t.Errorf("the folder of the clone: %v, %v", st, err)
	}
	refused("no clone", missing)
	mkdir(c.Root)
	refused("a folder without git", missing)
	mkdir(filepath.Join(c.Root, ".git"))
	refused("no git config", func(err error) bool { return strings.Contains(err.Error(), "config") })
	config := "[remote \"origin\"]\n\turl = " + planrepotest.PlanRemote + "\n[branch \"main\"]\n\tmerge = refs/heads/main\n"
	if err := os.WriteFile(filepath.Join(c.Root, ".git", "config"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	refused("no settings file", func(err error) bool { return strings.Contains(err.Error(), "not a plan repo") })
	settings := filepath.Join(c.Root, planrepo.SettingsFile)
	if err := os.WriteFile(settings, []byte(`{"format": 99, "minAgiVersion": "0.30.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	refused("a newer format", func(err error) bool { return errors.Is(err, planrepo.ErrTooOld) })
	if err := os.WriteFile(settings, []byte(planrepotest.Settings), 0o644); err != nil {
		t.Fatal(err)
	}
	// Every refusal above gave the lock back.
	planrepo.SetLockWait(t, 0)
	_, leave, err := c.Enter(ctx)
	if err != nil {
		t.Fatal(err)
	}
	leave()

	if err := os.Symlink(t.TempDir(), c.Plans); err != nil {
		t.Skip("no symlinks here")
	}
	refused("plans is a link", func(err error) bool { return strings.Contains(err.Error(), "is not a folder") })
}

func TestLock(t *testing.T) {
	ctx := context.Background()
	c := locate(t, t.TempDir(), planrepotest.PlanRemote)
	if err := c.Prepare(); err != nil {
		t.Fatal(err)
	}
	planrepo.SetLockWait(t, 50*time.Millisecond)
	held, unlock, err := c.Lock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// A step of the holder does not wait, and does not release the lock of the whole.
	_, inner, err := c.Lock(held)
	if err != nil {
		t.Fatal(err)
	}
	inner()
	var busy *planrepo.BusyError
	if _, _, err := c.Lock(ctx); !errors.As(err, &busy) || !strings.Contains(err.Error(), "git.example.com/team/plans") {
		t.Errorf("a second holder: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := c.Lock(cancelled); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled wait: %v", err)
	}
	// Another clone has a lock of its own, also with this context.
	other := locate(t, filepath.Dir(filepath.Dir(c.Home)), "https://git.example.com/team/other")
	if err := other.Prepare(); err != nil {
		t.Fatal(err)
	}
	if _, unlockOther, err := other.Lock(held); err != nil {
		t.Error(err)
	} else {
		unlockOther()
	}
	unlock()
	unlock()
	// The context of a released lock holds nothing.
	_, again, err := c.Lock(held)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Lock(ctx); !errors.As(err, &busy) {
		t.Errorf("a lock taken with an old context does not hold: %v", err)
	}
	again()

	// Goroutines exclude each other.
	planrepo.SetLockWait(t, 30*time.Second)
	var inside, n atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 5 {
				_, unlock, err := c.Lock(ctx)
				if err != nil {
					t.Error(err)
					return
				}
				if inside.Add(1) != 1 {
					t.Error("two goroutines hold the lock")
				}
				time.Sleep(time.Millisecond)
				inside.Add(-1)
				n.Add(1)
				unlock()
			}
		})
	}
	wg.Wait()
	if n.Load() != 40 {
		t.Errorf("n = %d", n.Load())
	}
}

// TestLockHelper is the other process of TestLockBetweenProcesses: it holds the lock until its stdin ends.
func TestLockHelper(t *testing.T) {
	args := flag.Args()
	if len(args) != 2 || args[0] != "hold" {
		t.Skip("only as a child process")
	}
	_, unlock, err := locate(t, args[1], planrepotest.PlanRemote).Lock(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	_, _ = os.Stdout.WriteString("held\n")
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestLockBetweenProcesses(t *testing.T) {
	data := t.TempDir()
	c := locate(t, data, planrepotest.PlanRemote)
	if err := c.Prepare(); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command(exe, "-test.run=^TestLockHelper$", "hold", data)
	if _, err := child.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = child.Process.Kill(); _ = child.Wait() }()
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "held\n" {
		t.Fatalf("%q, %v", line, err)
	}
	planrepo.SetLockWait(t, 50*time.Millisecond)
	var busy *planrepo.BusyError
	if _, _, err := c.Lock(context.Background()); !errors.As(err, &busy) {
		t.Fatalf("while the child holds it: %v", err)
	}
	// The wait ends when the child is killed: it never unlocks.
	planrepo.SetLockWait(t, 30*time.Second)
	go func() { time.Sleep(50 * time.Millisecond); _ = child.Process.Kill() }()
	_, unlock, err := c.Lock(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}

func TestBodyRecord(t *testing.T) {
	for rel, want := range map[string]string{
		"12-2026/x/plan.md": "12-2026/x/plan.json", "12-2026/x/tickets/T1.md": "12-2026/x/tickets/T1.json",
		"12-2026/x/epics/E1.md": "12-2026/x/epics/E1.json",
		"12-2026/x/README.md":   "", "12-2026/plan.md": "", "plan.md": "", "12-2026/x/plan.json": "",
		"12-2026/x/tickets/T1.json": "", "12-2026/x/decisions/1.md": "", "12-2026/x/tickets/a/T1.md": "",
		"12-2026/x/tickets/.md": "", "12-2026/x/tickets/.#T1.md": "", "../x/y/plan.md": "", "12-2026//plan.md": "",
		".git/x/plan.md": "", "": "",
	} {
		if got, ok := planrepo.BodyRecord(rel); got != want || ok != (want != "") {
			t.Errorf("%s: %q, %v", rel, got, ok)
		}
	}
}
