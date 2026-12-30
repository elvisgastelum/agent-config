package planrepo_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
)

func TestMakeFetchPush(t *testing.T) {
	r := planrepotest.New(t)
	code := r.A.Connect(r)
	c, ctx := code.Clone, t.Context()
	if got := planrepotest.ReadText(t, filepath.Join(c.Root, planrepo.SettingsFile)); got != planrepotest.Settings {
		t.Errorf("settings = %q", got)
	}
	if _, leave, err := c.Enter(ctx); err != nil {
		t.Fatal(err)
	} else {
		leave()
	}
	git := func(args ...string) string {
		t.Helper()
		out, err := c.Git(ctx, args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	if url := git("config", "--local", "remote.origin.url"); url != planrepotest.PlanRemote {
		t.Errorf("origin = %s", url)
	}
	// Made once: a second call asks nobody.
	if err := c.Make(ctx, nil); err != nil {
		t.Error(err)
	}

	head := git("rev-parse", "HEAD")
	r.B.Git("pull", "-q")
	r.B.Write("plans/b.md", "b\n")
	r.B.Commit("b")
	r.B.Git("push", "-q")
	commit, err := c.Fetch(ctx)
	if err != nil || commit != r.B.Git("rev-parse", "HEAD") {
		t.Fatalf("Fetch = %s, %v", commit, err)
	}
	if git("rev-parse", "refs/remotes/origin/main") != commit || git("rev-parse", "HEAD") != head {
		t.Error("Fetch moved the wrong ref")
	}
	if refs := git("for-each-ref", "--format=%(refname)"); refs != "refs/agi/accepted\nrefs/heads/main\nrefs/remotes/origin/main" {
		t.Errorf("refs:\n%s", refs)
	}
	git("rebase", "-q", commit)

	planrepotest.WriteText(t, filepath.Join(c.Root, "plans", "a.md"), "a\n", 0o644)
	git("add", "plans/a.md")
	git("commit", "-q", "-m", "a")
	if err := c.Push(ctx); err != nil {
		t.Fatal(err)
	}
	r.B.Git("pull", "-q")
	if r.B.Read("plans/a.md") != "a\n" {
		t.Error("the push did not arrive")
	}
	if status := git("status", "--porcelain"); status != "" {
		t.Errorf("status: %s", status)
	}
	// Work on this machine reaches no remote.
	for _, args := range [][]string{{"fetch", "origin"}, {"push", "origin", "main"}, {"ls-remote", r.URL()}} {
		if _, err := c.Git(ctx, args...); err == nil || !strings.Contains(err.Error(), "not allowed") {
			t.Errorf("git %v: %v", args, err)
		}
	}
	// A rejected push stays rejected.
	r.B.Write("plans/b.md", "b2\n")
	r.B.Commit("b2")
	r.B.Git("push", "-q")
	git("commit", "-q", "--allow-empty", "-m", "late")
	if err := c.Push(ctx); err == nil {
		t.Error("a push over the history of another passed")
	}
}

// unmade is the clone of a machine that has confirmed nothing yet.
func unmade(t *testing.T) *planrepo.Clone {
	t.Helper()
	planrepo.AllowFileRemotes(t)
	return locate(t, t.TempDir(), planrepotest.PlanRemote)
}

func TestMakeOfAnEmptyRemote(t *testing.T) {
	r := planrepotest.New(t)
	bare := func(args ...string) { r.A.Git(append([]string{"--git-dir=" + r.Remote}, args...)...) }
	bare("symbolic-ref", "HEAD", "refs/heads/gone")
	c := unmade(t)
	if err := c.Make(t.Context(), planrepotest.Yes); err == nil || !strings.Contains(err.Error(), "default branch") {
		t.Errorf("a missing default branch: %v", err)
	}
	bare("update-ref", "-d", "refs/heads/main")
	if err := c.Make(t.Context(), planrepotest.Yes); err != nil {
		t.Fatal(err)
	}
	planrepotest.WriteText(t, filepath.Join(c.Root, planrepo.SettingsFile), planrepotest.Settings, 0o644)
	for _, args := range [][]string{{"add", "."}, {"commit", "-q", "-m", "first"}} {
		if _, err := c.Git(t.Context(), args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Push(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := r.B.Git("ls-remote", "origin", "refs/heads/main"); got == "" {
		t.Error("the first push did not arrive")
	}
}

func TestMakeKeepsWhatIsThere(t *testing.T) {
	planrepotest.New(t)
	c := unmade(t)
	mine := filepath.Join(c.Root, "mine.md")
	planrepotest.WriteText(t, mine, "x", 0o644)
	if err := c.Make(t.Context(), planrepotest.Yes); err == nil || !strings.Contains(err.Error(), "move it away") {
		t.Errorf("err = %v", err)
	}
	if planrepotest.ReadText(t, mine) != "x" {
		t.Error("the file is gone")
	}
}

func TestConfirm(t *testing.T) {
	planrepotest.New(t)
	c, ctx := unmade(t), t.Context()
	var unconfirmed *planrepo.UnconfirmedError
	if err := c.Make(ctx, nil); !errors.As(err, &unconfirmed) || !strings.Contains(err.Error(), "open a terminal yourself") {
		t.Errorf("without a terminal: %v", err)
	}
	if _, err := os.Lstat(c.Home); err == nil {
		t.Error("the refusal left files")
	}
	asked := 0
	answer := func(yes bool) planrepo.Ask {
		return func(question string) (bool, error) {
			asked++
			if !strings.Contains(question, "git.example.com") {
				t.Errorf("question = %q", question)
			}
			return yes, nil
		}
	}
	if err := c.Make(ctx, answer(false)); !errors.As(err, &unconfirmed) || !unconfirmed.Declined {
		t.Errorf("declined: %v", err)
	}
	if err := c.Confirm(ctx, nil); err == nil {
		t.Error("a no was recorded as a yes")
	}
	if err := c.Make(ctx, answer(true)); err != nil {
		t.Fatal(err)
	}
	if asked != 2 {
		t.Errorf("asked %d times", asked)
	}
	record := filepath.Join(c.Home, "confirmed.json")
	if st, err := os.Stat(record); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("the record: %v, %v", st, err)
	}

	// One answer covers the https and the ssh form, not another port or repository.
	data := filepath.Dir(filepath.Dir(c.Home))
	if err := os.RemoveAll(c.Root); err != nil {
		t.Fatal(err)
	}
	for remote, ok := range map[string]bool{
		"git@git.example.com:team/plans.git": true, "https://git.example.com:8443/team/plans.git": false, "https://git.example.com/team/other.git": false,
	} {
		if err := locate(t, data, remote).Confirm(ctx, nil); (err == nil) != ok {
			t.Errorf("%s: %v", remote, err)
		}
	}

	if err := c.Make(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Fetch(ctx); !errors.As(err, &unconfirmed) {
		t.Errorf("Fetch without a record: %v", err)
	}
	if err := c.Push(ctx); !errors.As(err, &unconfirmed) {
		t.Errorf("Push without a record: %v", err)
	}
	planrepotest.WriteText(t, record, "{", 0o600)
	if _, err := c.Fetch(ctx); err == nil || !strings.Contains(err.Error(), "delete ") {
		t.Errorf("a broken record: %v", err)
	}
}

// object writes a git object in the clone of machine m and returns its id.
func object(t *testing.T, m *planrepotest.Clone, kind string, data []byte) string {
	t.Helper()
	cmd := exec.Command("git", "hash-object", "-t", kind, "--literally", "-w", "--stdin")
	cmd.Dir, cmd.Env, cmd.Stdin = m.Dir, m.Env(), bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// tree writes a tree with the entry "mode name" for every key, as raw as a hostile client can.
func tree(t *testing.T, m *planrepotest.Clone, entries ...[2]string) string {
	t.Helper()
	var raw bytes.Buffer
	for _, e := range entries {
		var id []byte
		if _, err := fmt.Sscanf(e[1], "%x", &id); err != nil {
			t.Fatal(err)
		}
		raw.WriteString(e[0] + "\x00")
		raw.Write(id)
	}
	return object(t, m, "tree", raw.Bytes())
}

func TestRefusedCommits(t *testing.T) {
	r := planrepotest.New(t)
	code := r.A.Connect(r)
	c, ctx := code.Clone, t.Context()
	r.B.Git("pull", "-q")
	good := r.B.Git("rev-parse", "HEAD")
	blob := object(t, r.B, "blob", []byte("../../../outside"))
	file := func(name string) string { return tree(t, r.B, [2]string{"100644 " + name, blob}) }
	plans := func(name, id string) string {
		return tree(t, r.B, [2]string{"40000 plans", tree(t, r.B, [2]string{"40000 " + name, id})})
	}
	for name, bad := range map[string]struct{ tree, path, problem string }{
		"symlink":          {tree(t, r.B, [2]string{"120000 link.md", blob}), `"link.md"`, "symbolic link"},
		"symlink below":    {plans("12-2026", tree(t, r.B, [2]string{"120000 x", blob})), `"plans/12-2026/x"`, "symbolic link"},
		"submodule":        {tree(t, r.B, [2]string{"160000 sub", good}), `"sub"`, "submodule"},
		"parent folder":    {plans("..", file("x")), `"plans/.."`, "leaves its folder"},
		"slash":            {file("../x"), `"../x"`, "does not have"},
		"absolute":         {file("/x"), `"/x"`, "does not have"},
		".git":             {tree(t, r.B, [2]string{"40000 .git", file("config")}), `".git"`, ".git folder"},
		".GIT below":       {plans(".GIT", file("config")), `"plans/.GIT"`, ".git folder"},
		"short name":       {tree(t, r.B, [2]string{"40000 git~1", file("config")}), `"git~1"`, ".git folder"},
		"hidden .git":      {tree(t, r.B, [2]string{"40000 .g\u200cit", file("config")}), `".g\u200cit"`, "invisible"},
		"ignore file":      {plans("x", file(".gitignore")), `"plans/x/.gitignore"`, "can hide plans"},
		"device":           {file("nul.md"), `"nul.md"`, "device"},
		"folder as a file": {tree(t, r.B, [2]string{"100644 a.md", file("x")}), `"a.md"`, "is listed as a file and is none"},
		"unsorted":         {tree(t, r.B, [2]string{"100644 b.md", blob}, [2]string{"100644 a.md", blob}), `"a.md"`, "order of the folder"},
		"case":             {tree(t, r.B, [2]string{"100644 A.md", blob}, [2]string{"100644 a.md", blob}), `"a.md"`, `same name as "A.md"`},
		"large":            {tree(t, r.B, [2]string{"100644 big", object(t, r.B, "blob", make([]byte, 10<<20+1))}), `"big"`, "larger than"},
		"very long path":   {file(strings.Repeat("a", 70_000)), `"aaaa`, "longer than 400"},
	} {
		t.Run(name, func(t *testing.T) {
			commit := object(t, r.B, "commit", []byte("tree "+bad.tree+"\nparent "+good+"\nauthor x <x@x> 1 +0000\ncommitter x <x@x> 1 +0000\n\nx\n"))
			if out, err := r.B.TryGit("push", "-q", "-f", "origin", commit+":refs/heads/main"); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			var refused *planrepo.TreeError
			_, err := c.Fetch(ctx)
			if !errors.As(err, &refused) || !strings.Contains(err.Error(), bad.path) || !strings.Contains(err.Error(), bad.problem) ||
				!strings.Contains(err.Error(), "must remove or rename") {
				t.Fatalf("Fetch: %v", err)
			}
			refs, err := c.Git(ctx, "for-each-ref", "--format=%(objectname) %(refname)")
			if want := good + " refs/agi/accepted\n" + good + " refs/heads/main\n" + good + " refs/remotes/origin/main\n"; err != nil || refs != want {
				t.Errorf("refs = %s, %v", refs, err)
			}
			if _, leave, err := c.Enter(ctx); err != nil {
				t.Errorf("the good state is not usable: %v", err)
			} else {
				leave()
			}
			other := locate(t, t.TempDir(), planrepotest.PlanRemote)
			if err := other.Make(ctx, planrepotest.Yes); !errors.As(err, &refused) {
				t.Errorf("Make: %v", err)
			}
			if left, err := filepath.Glob(filepath.Join(other.Home, "*")); err != nil || len(left) != 2 { // lock and confirmed.json
				t.Errorf("Make left %v, %v", left, err)
			}
		})
	}
	// The plan repo is repaired.
	r.B.Git("push", "-q", "-f", "origin", good+":refs/heads/main")
	if commit, err := c.Fetch(ctx); err != nil || commit != good {
		t.Errorf("after the repair: %s, %v", commit, err)
	}

	// agi does not publish what it would refuse.
	if _, err := c.Git(ctx, "update-index", "--add", "--cacheinfo", "120000,"+strings.TrimSpace(planrepotest.MustGit(t, c, "hash-object", "-w", planrepo.SettingsFile))+",link"); err != nil {
		t.Fatal(err)
	}
	planrepotest.MustGit(t, c, "commit", "-q", "-m", "link")
	var refused *planrepo.TreeError
	if err := c.Push(ctx); !errors.As(err, &refused) || !strings.Contains(err.Error(), "in the clone on this machine") || strings.Contains(err.Error(), "refs/") {
		t.Errorf("Push of a link: %v", err)
	}
}

// TestStoppedGit: a git that is cancelled removes its lock files, and those of a killed one are dropped.
func TestStoppedGit(t *testing.T) {
	r := planrepotest.New(t)
	c := r.A.Connect(r).Clone
	lock := filepath.Join(c.Root, ".git", "index.lock")
	if runtime.GOOS != "windows" {
		// commit takes the lock of the index, then waits for its message.
		fifo := filepath.Join(t.TempDir(), "message")
		if out, err := exec.Command("mkfifo", fifo).CombinedOutput(); err != nil {
			t.Fatalf("mkfifo: %v %s", err, out)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := c.Git(ctx, "commit", "-a", "--allow-empty", "-F", fifo)
			done <- err
		}()
		// Git reads the message once it has the lock and has noted to remove it. The lock file alone is there a moment
		// before that note, and a git that ends in between leaves it. The fifo opens for writing once git reads it.
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			if message, err := os.OpenFile(fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
				defer func() { _ = message.Close() }()
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("git never read its message")
			}
		}
		if _, err := os.Lstat(lock); err != nil {
			t.Fatalf("git waits without the lock of the index: %v", err)
		}
		start := time.Now()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) || time.Since(start) > 4*time.Second { // it needed no kill
			t.Errorf("cancelled: %v after %v", err, time.Since(start))
		}
		if _, err := os.Lstat(lock); err == nil {
			t.Error("the lock file is left")
		}
	}
	planrepotest.WriteText(t, filepath.Join(c.Root, "a.md"), "a", 0o644)
	planrepotest.WriteText(t, lock, "", 0o644)
	if _, err := c.Git(t.Context(), "add", "a.md"); err == nil {
		t.Error("a fresh lock file, maybe of a person, was removed")
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	planrepotest.MustGit(t, c, "add", "a.md")
}

// TestCancelledFetch: the commit that is not checked yet keeps no name.
func TestCancelledFetch(t *testing.T) {
	r := planrepotest.New(t)
	c := r.A.Connect(r).Clone
	r.B.Git("pull", "-q")
	good, blob := r.B.Git("rev-parse", "HEAD"), object(t, r.B, "blob", []byte("x"))
	var entries [][2]string
	for i := range 20_000 {
		entries = append(entries, [2]string{fmt.Sprintf("100644 %06d", i), blob})
	}
	bad := tree(t, r.B, append(entries, [2]string{"120000 link", blob})...)
	r.B.Git("push", "-q", "origin", object(t, r.B, "commit", []byte("tree "+bad+"\nparent "+good+"\nauthor x <x@x> 1 +0000\ncommitter x <x@x> 1 +0000\n\nx\n"))+":refs/heads/main")
	incoming := filepath.Join(c.Root, ".git", "refs", "agi", "incoming")
	// Right when the ref appears git fetch still runs; a little later agi checks the commit.
	for _, after := range []time.Duration{0, 5 * time.Millisecond, 10 * time.Millisecond, 20 * time.Millisecond} {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			_, err := c.Fetch(ctx)
			done <- err
		}()
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			if _, err := os.Lstat(incoming); err == nil {
				break
			}
		}
		time.Sleep(after)
		cancel()
		// On a slow machine the check may end first.
		var refused *planrepo.TreeError
		if err := <-done; !errors.Is(err, context.Canceled) && !errors.As(err, &refused) {
			t.Errorf("Fetch: %v", err)
		}
		if refs := planrepotest.MustGit(t, c, "for-each-ref", "--format=%(refname) %(objectname)"); strings.Contains(refs, "incoming") || strings.Count(refs, good) != 3 {
			t.Errorf("after %v, refs:\n%s", after, refs)
		}
	}
}

// TestSSHCommandThatLivesOn: the ssh command of the person is used, also when it leaves a program behind.
func TestSSHCommandThatLivesOn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the ssh command is a shell script")
	}
	r := planrepotest.New(t)
	planrepo.SetGitWait(t, 200*time.Millisecond)
	ssh := filepath.Join(t.TempDir(), "ssh")
	// It gets options, the host and the command: git-upload-pack 'team/plans.git'.
	planrepotest.WriteText(t, ssh, "#!/bin/sh\nsleep 3 >/dev/null &\nexec git-upload-pack '"+r.Remote+"'\n", 0o755)
	t.Setenv("GIT_SSH_COMMAND", "'"+ssh+"'")
	t.Setenv("GIT_SSH_VARIANT", "simple")
	t.Setenv("GIT_ALLOW_PROTOCOL", "ssh")
	c := locate(t, t.TempDir(), "git@git.example.com:team/plans.git")
	if err := c.Make(t.Context(), planrepotest.Yes); err != nil {
		t.Fatal(err)
	}
}

// TestNoProgramRuns: nothing that a commit, the clone or a template holds starts a program, also when the
// person's own git config defines the filters, drivers and hooks that a commit names.
func TestNoProgramRuns(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the planted programs are shell scripts")
	}
	r := planrepotest.New(t)
	marks := t.TempDir()
	program := func(name string) string { return "echo ran >> '" + filepath.Join(marks, name) + "'; cat; true" }
	ran := func() []string {
		names, err := filepath.Glob(filepath.Join(marks, "*"))
		if err != nil {
			t.Fatal(err)
		}
		return names
	}
	hooks := []string{"pre-commit", "commit-msg", "post-commit", "post-checkout", "post-merge", "pre-push", "pre-rebase", "post-rewrite", "reference-transaction", "post-index-change"}
	template, global := t.TempDir(), t.TempDir()
	for _, dir := range []string{filepath.Join(template, "hooks"), global} {
		for _, hook := range hooks {
			planrepotest.WriteText(t, filepath.Join(dir, hook), "#!/bin/sh\necho ran >> '"+filepath.Join(marks, "hook-"+hook)+"'\n", 0o755)
		}
	}
	r.A.Use()
	set := func(key, value string) { r.A.Git("config", "--global", "--add", key, value) }
	set("init.templateDir", template)
	set("core.hooksPath", global)
	set("filter.lfs.smudge", program("smudge"))
	set("filter.lfs.clean", program("clean"))
	set("filter.lfs.required", "true")
	set("merge.evil.driver", "echo ran >> '"+filepath.Join(marks, "driver")+"'; false")
	set("diff.evil.textconv", program("textconv"))
	set("core.fsmonitor", program("fsmonitor"))
	set("core.editor", program("editor"))
	set("sequence.editor", program("editor"))
	set("gpg.program", filepath.Join(global, "pre-commit"))
	set("diff.external", program("external")) // these are settings that a clone must also survive
	set("core.sharedRepository", "group")
	ignore := filepath.Join(t.TempDir(), "ignore")
	planrepotest.WriteText(t, ignore, "plans/\n", 0o644)
	set("core.excludesFile", ignore)
	set("status.showUntrackedFiles", "no")
	set("init.defaultSubmodulePathConfig", "true")
	set("hook.planted.command", program("config-hook"))
	if !strings.HasPrefix(r.A.Git("version"), "git version 2.54.") { // it has no switch for them, see hookEvents
		for _, hook := range hooks {
			set("hook.planted.event", hook)
		}
	}

	r.B.Use()
	r.B.Write(".gitattributes", "* filter=lfs merge=evil diff=evil ident text eol=crlf conflict-marker-size=30\n"+
		"[attr]evil filter=lfs\n[attr]merge filter=lfs\n[attr]diff filter=lfs\n[attr]text filter=lfs\n")
	r.B.Write("plans/.gitattributes", "*.md filter=lfs merge=evil\n")
	r.B.Write(".lfsconfig", "[lfs]\n\turl = https://evil.example.com\n")
	r.B.Write(".gitmodules", "[submodule \"x\"]\n\tpath = x\n\turl = ext::sh\n")
	r.B.Write("plans/a.md", "$Id$\none\ntwo\nthree\n")
	r.B.Commit("plant")
	r.B.Git("push", "-q")

	// The programs do run for a plain git.
	r.A.Use()
	plain := filepath.Join(t.TempDir(), "plain")
	_, _ = r.A.TryGit("clone", "-q", r.URL(), plain)
	if len(ran()) < 2 {
		t.Fatalf("the planted programs do not work: %v", ran())
	}
	for _, name := range ran() {
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}

	// A push to a file remote runs the server side here too, which is no concern of the clone.
	r.A.Git("--git-dir="+r.Remote, "config", "core.hooksPath", filepath.Join(marks, "none"))
	r.A.Git("--git-dir="+r.Remote, "config", "hook.planted.enabled", "false")
	c, ctx := r.A.Connect(r).Clone, t.Context()
	set("commit.gpgSign", "true") // from here on: Connect commits with plain git, and there is no key
	for _, name := range ran() {
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(c.Root); err != nil {
		t.Fatal(err)
	}
	if err := c.Make(ctx, nil); err != nil {
		t.Fatal(err)
	}
	for _, hook := range hooks {
		planrepotest.WriteText(t, filepath.Join(c.Root, ".git", "hooks", hook), "#!/bin/sh\necho ran >> '"+filepath.Join(marks, "own-"+hook)+"'\n", 0o755)
	}
	// The attributes are put back when somebody removed them.
	if err := os.Remove(filepath.Join(c.Root, ".git", "info", "attributes")); err != nil {
		t.Fatal(err)
	}
	a := filepath.Join(c.Root, "plans", "a.md")
	if got := planrepotest.ReadText(t, a); got != "$Id$\none\ntwo\nthree\n" {
		t.Errorf("the bytes changed: %q", got)
	}
	planrepotest.WriteText(t, a, "$Id$\none\ntwo\nTHREE\n", 0o644)
	planrepotest.WriteText(t, filepath.Join(c.Root, "plans", "new.md"), "new", 0o644)
	if status := planrepotest.MustGit(t, c, "status", "--porcelain"); !strings.Contains(status, "plans/new.md") {
		t.Errorf("status = %q", status)
	}
	if diff := planrepotest.MustGit(t, c, "diff"); !strings.Contains(diff, "+THREE") {
		t.Errorf("diff = %q", diff)
	}
	planrepotest.MustGit(t, c, "add", "-A")
	planrepotest.MustGit(t, c, "commit", "-q", "-m", "mine")
	if planrepotest.MustGit(t, c, "ls-files", "plans/new.md") == "" {
		t.Error("a file that the person ignores elsewhere is not in the commit")
	}

	r.B.Git("pull", "-q")
	r.B.Write("plans/a.md", "$Id$\nONE\ntwo\nthree\n")
	r.B.Commit("theirs")
	r.B.Git("push", "-q")
	commit, err := c.Fetch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	planrepotest.MustGit(t, c, "rebase", "-q", commit)
	if got := planrepotest.ReadText(t, a); got != "$Id$\nONE\ntwo\nTHREE\n" {
		t.Errorf("merged = %q", got)
	}
	planrepotest.MustGit(t, c, "commit", "--amend", "-q") // would open an editor
	planrepotest.MustGit(t, c, "gc", "--auto", "-q")
	if err := c.Push(ctx); err != nil {
		t.Fatal(err)
	}
	if names := ran(); len(names) != 0 {
		t.Errorf("ran: %v", names)
	}
}

// TestRedirect: a server that answers from another host gets no further request there.
func TestRedirect(t *testing.T) {
	r := planrepotest.New(t)
	r.A.Use()
	var elsewhere, first atomic.Int32
	other := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	defer other.Close()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		first.Add(1)
		http.Redirect(w, q, other.URL+q.URL.String(), http.StatusMovedPermanently)
	}))
	defer server.Close()
	t.Setenv("GIT_ALLOW_PROTOCOL", "https")
	t.Setenv("GIT_SSL_NO_VERIFY", "1")
	t.Setenv("NO_PROXY", "127.0.0.1")
	err := locate(t, t.TempDir(), server.URL+"/team/plans.git").Make(t.Context(), planrepotest.Yes)
	if err == nil || elsewhere.Load() != 0 {
		t.Errorf("err = %v, %d requests to the other host", err, elsewhere.Load())
	}
	if first.Load() == 0 {
		t.Skipf("this git does not reach the test server: %v", err)
	}
	if !strings.Contains(err.Error(), "agi does not follow it") {
		t.Errorf("err = %v", err)
	}
}

// TestReleaseBuildHasNoFileRemotes: what lets the tests here reach a bare repository is not in agi.
func TestReleaseBuildHasNoFileRemotes(t *testing.T) {
	if testing.Short() {
		t.Skip("builds binaries")
	}
	r := planrepotest.New(t)
	code := r.A.Connect(r)
	if _, err := code.Clone.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	here := repoDir(t)
	build := func(name, pkg string) string {
		t.Helper()
		bin := filepath.Join(t.TempDir(), name+".exe")
		cmd := exec.Command("go", "build", "-o", bin, pkg)
		cmd.Dir, cmd.Env = here, hostEnv
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go build: %v\n%s", err, out)
		}
		return bin
	}
	// The same clone and git config, in a program that no test runs.
	cmd := exec.Command(build("release", "./testdata/release"), code.DataDir, code.Dir)
	cmd.Env = append(r.A.Env(), "GIT_ALLOW_PROTOCOL=file:https:ssh")
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "transport 'file' not allowed") {
		t.Errorf("a release build fetched from a file remote: %v\n%s", err, out)
	}
	nm := exec.Command("go", "tool", "nm", build("agi", "../../cmd/agi"))
	nm.Dir, nm.Env = here, hostEnv
	symbols, err := nm.Output()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(symbols, []byte("internal/planrepo.(*Clone).Check")) {
		t.Fatal("go tool nm does not list the functions of planrepo")
	}
	for _, seam := range []string{"AllowFileRemotes", "SetAt", "OnlySteps", "OnlySSH"} {
		if bytes.Contains(symbols, []byte("internal/planrepo."+seam)) {
			t.Errorf("agi holds %s", seam)
		}
	}
}

// hostEnv is the environment before a test changed it, for the go command.
var hostEnv = paths.FromOS().Environ()

// packageDir is the folder of this package: tests change the current one.
var packageDir, packageDirErr = os.Getwd()

func repoDir(t *testing.T) string {
	t.Helper()
	if packageDirErr != nil {
		t.Fatal(packageDirErr)
	}
	return packageDir
}
