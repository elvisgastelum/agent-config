package basic_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
)

func TestSyncSharesChanges(t *testing.T) {
	_, a, b := Machines(t)
	b.Quiet(nil)
	a.Quiet(func() {
		a.Write(Plan+"progress/events/E1.json", "{}\n")
		a.Write(Plan+"tickets/T2.json", "{}\n")
	})
	// b changes something else and has not fetched since: its push is rejected and tried again.
	b.M.Use()
	s := b.C.NewSync(false, TestLimit)
	if err := s.Before(t.Context()); err != nil {
		t.Fatal(err)
	}
	if b.Read(Plan+"tickets/T2.json") == "" {
		t.Fatal("the change of the other machine is missing")
	}
	a.Quiet(func() { a.Write(Plan+"progress/events/E2.json", "{}\n") })
	b.M.Use()
	b.Write(Plan+"progress/events/E3.json", "{}\n")
	if err := s.After(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.Quiet(nil)
	for _, m := range []*Machine{a, b} {
		for _, e := range []string{"E1", "E2", "E3"} {
			if m.Read(Plan+"progress/events/"+e+".json") == "" {
				t.Errorf("%s lacks %s", m.M.Name, e)
			}
		}
		m.Clean()
	}
	if out := a.Git("log", "--merges", "--format=%h"); out != "" {
		t.Errorf("the history has merges: %s", out)
	}
	if out := a.Git("log", "-1", "--format=%an <%ae> %B"); !strings.HasPrefix(out, "ben <ben@example.com> agi: ") {
		t.Errorf("last commit: %s", out)
	}
	before := a.Git("rev-parse", "HEAD")
	a.Quiet(nil)
	if after := a.Git("rev-parse", "HEAD"); after != before {
		t.Error("a command that changed nothing made a commit")
	}
}

func TestSyncOffline(t *testing.T) {
	r, a, b := Machines(t)
	away := r.Remote + ".away"
	if err := os.Rename(r.Remote, away); err != nil {
		t.Fatal(err)
	}
	for _, e := range []string{"E1", "E2"} {
		Contains(t, a.Command(false, func() { a.Write(Plan+"progress/events/"+e+".json", "{}\n") }), "could not reach the plan repo git.example.com/team/plans", "kept on this machine")
	}
	if err := os.Rename(away, r.Remote); err != nil {
		t.Fatal(err)
	}
	b.Quiet(func() { b.Write(Plan+"progress/events/E3.json", "{}\n") })
	a.Quiet(nil)
	b.Quiet(nil)
	if b.Read(Plan+"progress/events/E1.json") == "" || b.Read(Plan+"progress/events/E2.json") == "" || a.Read(Plan+"progress/events/E3.json") == "" {
		t.Error("an offline change did not arrive")
	}
	a.Clean()
}

func TestSyncNoPush(t *testing.T) {
	r, a, b := Machines(t)
	b.Quiet(func() { b.Write(Plan+"progress/events/E2.json", "{}\n") })
	remote := r.A.Git("ls-remote", r.URL())
	if said := a.Command(true, func() { a.Write(Plan+"progress/events/E1.json", "{}\n") }); said != "" {
		t.Error(said)
	}
	if a.Read(Plan+"progress/events/E2.json") == "" {
		t.Error("a planning run does not fetch")
	}
	a.Clean() // committed
	if now := r.A.Git("ls-remote", r.URL()); now != remote {
		t.Error("a planning run pushed")
	}
	a.Quiet(nil)
	b.Quiet(nil)
	if b.Read(Plan+"progress/events/E1.json") == "" {
		t.Error("the next command did not push")
	}
}

// TestSyncStops: states of the remote that agi does not follow. The change of this machine and the plans stay.
func TestSyncStops(t *testing.T) {
	r, a, b := Machines(t)
	b.Quiet(nil)
	refused := func(name string, parts ...string) {
		t.Helper()
		head := b.Git("rev-parse", "refs/remotes/origin/main")
		was := r.A.Git("ls-remote", r.URL())
		event := Plan + "progress/events/" + name + ".json"
		Contains(t, b.Command(false, func() { b.Write(event, "{}\n") }), parts...)
		if b.Read(event) == "" || b.Read(Body) == "" || b.Read("plan-repo.json") != Settings {
			t.Errorf("%s: a file is gone", name)
		}
		if out := b.Git("status", "--porcelain"); out != "" {
			t.Errorf("%s: git status: %s", name, out)
		}
		if now := r.A.Git("ls-remote", r.URL()); now != was {
			t.Errorf("%s: something was pushed", name)
		}
		if b.Git("rev-parse", "HEAD") == head {
			t.Errorf("%s: the change is not committed", name)
		}
	}
	good := r.A.Git("rev-parse", "HEAD")
	push := func(message string, change func()) {
		t.Helper()
		change()
		r.A.Commit(message)
		r.A.Git("push", "-q")
	}
	push("ignore", func() { r.A.Write(".gitignore", "*.x\n") })
	refused("tree", ".gitignore", "agi does not use commit")
	push("newer", func() {
		r.A.Git("rm", "-q", ".gitignore")
		r.A.Write("plan-repo.json", strings.Replace(Settings, "\"format\": 1", "\"format\": 9", 1))
	})
	refused("newer", "plan-repo.json", "agi self-update", "has not pushed waits here")
	push("broken", func() { r.A.Write("plan-repo.json", "{") })
	refused("broken", "plan-repo.json", "invalid JSON")
	push("settings gone", func() { r.A.Git("rm", "-q", "plan-repo.json") })
	refused("gone", "plan-repo.json", "was deleted in the plan repo")

	last := r.A.Git("rev-parse", "HEAD")
	r.A.Git("push", "-q", "-f", "origin", good+":refs/heads/main")
	refused("rewritten", "was rewritten", b.C.Home)
	r.A.Git("push", "-q", "origin", last+":refs/heads/main")
	r.A.Git("push", "-q", "origin", "HEAD:refs/heads/other")
	r.A.Git("--git-dir="+r.Remote, "update-ref", "-d", "refs/heads/main")
	refused("deleted", "no longer has the branch main")
	r.A.Git("push", "-q", "origin", last+":refs/heads/main")

	// Once the remote is good again everything arrives.
	push("repaired", func() { r.A.Write("plan-repo.json", Settings) })
	b.Quiet(nil)
	b.Clean()
	a.Quiet(nil)
	for _, name := range []string{"tree", "newer", "broken", "gone", "rewritten", "deleted"} {
		if a.Read(Plan+"progress/events/"+name+".json") == "" {
			t.Errorf("%s did not arrive", name)
		}
	}

	// A record that changed on both sides cannot be merged. A person settles it with git.
	Both(a, b, Plan+"plan.json", `{"a": 1}`, `{"b": 1}`)
	before := b.Read(Plan + "plan.json")
	said := b.Command(false, nil)
	Contains(t, said, Plan+"plan.json was changed on this machine and in the plan repo", "git rebase --autostash origin/main", "git rebase --continue")
	if b.Read(Plan+"plan.json") != before {
		t.Error("the record changed")
	}
	b.M.Use()
	if _, err := b.C.Git(t.Context(), "rebase", "origin/main"); err == nil {
		t.Fatal("no conflict")
	}
	Contains(t, b.Command(false, nil), "by hand", "git rebase --abort")
	b.Write(Plan+"plan.json", `{"a": 1, "b": 1}`)
	b.Git("add", "-A")
	b.Git("rebase", "--continue")
	Contains(t, b.Command(false, nil), Plan+"plan.json has a text that was never shared") // the one before
	b.Quiet(nil)
	b.Clean()
}

func TestSyncHoldsBack(t *testing.T) {
	_, a, b := Machines(t)
	a.Write("notes.txt", "mine")
	a.Write(Plan+"tickets/T1.json~", "x")
	a.Write(Plan+"tickets/.tmp-1", "x")
	a.Write(Plan+"other/T1.json", "{}")
	a.Write(Plan+"tickets/T5.json", `{"half": `)
	a.Write(Plan+"tickets/T9.md", "no record")
	a.Write(Plan+"epics/E1.json", "{}\n")
	a.Write(Plan+"epics/E1.md", "half a letter \xc3")
	a.Write("sprints/new.md", "draft")
	a.Write("plan-repo.json", Settings+" ")
	a.Write("sprints/roadmap.md", Lines+"eight\n")
	if err := os.Remove(a.Path(Plan + "tickets/T1.json")); err != nil {
		t.Fatal(err)
	}
	said := a.Command(false, nil)
	Contains(t, said, "notes.txt is not a file that agi shares", Plan+"other/T1.json is not", Plan+"tickets/T5.json is not valid JSON",
		Plan+"tickets/T9.md describes no record", Plan+"epics/E1.md is not UTF-8 text", "sprints/new.md is a new page",
		"plan-repo.json is not a file that agi shares", Plan+"tickets/T1.json had been deleted on this machine")
	if a.Read(Plan+"tickets/T1.json") == "" {
		t.Error("the record is still gone")
	}
	if strings.Contains(said, "~") || strings.Contains(said, ".tmp") {
		t.Errorf("a temporary file is named:\n%s", said)
	}
	b.Quiet(nil)
	if out := b.Git("show", "--format=", "--name-only", "HEAD"); out != Plan+"epics/E1.json\nsprints/roadmap.md" {
		t.Errorf("shared:\n%s", out)
	}
}

func TestSyncSteps(t *testing.T) {
	r, a, b := Machines(t)
	planrepo.OnlySteps(t)
	var ran []string
	var block error
	planrepo.BeforeCommit(20, "second", func(context.Context, *planrepo.Clone, []planrepo.CommitFile) error {
		ran = append(ran, "second")
		return nil
	})
	planrepo.BeforeCommit(10, "first", func(_ context.Context, _ *planrepo.Clone, files []planrepo.CommitFile) error {
		for _, f := range files {
			ran = append(ran, f.Path+"="+string(f.Data))
			if strings.Contains(string(f.Data), "token") {
				return errors.New("a secret in " + f.Path)
			}
		}
		return nil
	})
	event := Plan + "progress/events/E1.json"
	a.Quiet(func() { a.Write(event, "{}\n") })
	if got := strings.Join(ran, " "); got != event+"={}\n second "+event+"={}\n second" { // for the commit, then for the push
		t.Errorf("ran %q", got)
	}
	was := a.Git("rev-parse", "HEAD")
	Contains(t, a.Command(false, func() { a.Write(Body, "a token") }), "first: a secret in "+Body)
	if a.Git("rev-parse", "HEAD") != was || a.Read(Body) != "a token" {
		t.Error("the commit was made, or the file is gone")
	}
	a.Write(Body, Lines)

	// A merged text is new, so the step sees it before it is committed.
	Both(a, b, Body, Swap("two", "two a"), Swap("six", "six b"))
	ran = nil
	b.Quiet(nil)
	Contains(t, strings.Join(ran, " "), Body+"="+strings.Replace(Swap("two", "two a"), "six", "six b", 1))

	// What an after-fetch step writes is pushed at once. Its error keeps everything on this machine.
	planrepo.AfterFetch(1, "claims", func(ctx context.Context, c *planrepo.Clone, commit string) error {
		if out, err := c.Git(ctx, "rev-parse", "refs/remotes/origin/main"); err != nil || strings.TrimSpace(out) != commit {
			t.Errorf("commit = %s, want %s, %v", commit, out, err)
		}
		if block == nil {
			WriteText(t, filepath.Join(c.Root, filepath.FromSlash(Plan+"progress/events/E2.json")), "{}\n", 0o644)
		}
		return block
	})
	a.Quiet(nil)
	remote := r.A.Git("ls-remote", r.URL())
	block = errors.New("an id is taken")
	Contains(t, b.Command(false, func() { b.Write(Plan+"progress/events/E3.json", "{}\n") }), "claims: an id is taken")
	if b.Read(Plan+"progress/events/E2.json") == "" {
		t.Error("what the step wrote did not arrive")
	}
	if r.A.Git("ls-remote", r.URL()) != remote {
		t.Error("something was pushed after a step failed")
	}
	defer func() {
		if recover() == nil {
			t.Error("two steps with one order")
		}
	}()
	planrepo.AfterFetch(1, "other", nil)
}

// TestSyncGivesUp: another machine pushes right before every push.
func TestSyncGivesUp(t *testing.T) {
	r, a, _ := Machines(t)
	planrepo.OnlySteps(t)
	tries := 0
	planrepo.AfterFetch(1, "rival", func(context.Context, *planrepo.Clone, string) error {
		tries++
		r.B.Git("pull", "-q")
		r.B.Git("commit", "-q", "--allow-empty", "-m", "rival")
		r.B.Git("push", "-q")
		return nil
	})
	Contains(t, a.Command(false, func() { a.Write(Plan+"tickets/T2.json", "{}\n") }), "first, 5 times in a row", "kept on this machine")
	if tries != planrepo.PushTries+1 { // one in Before
		t.Errorf("%d tries", tries)
	}
	planrepo.OnlySteps(t)
	a.Quiet(nil)
	a.Clean()
}

func TestSyncWithoutAName(t *testing.T) {
	r, a, b := Machines(t)
	b.Quiet(func() { b.Write(Plan+"tickets/T2.json", "{}\n") })
	config := filepath.Join(r.A.Home, ".gitconfig")
	text := ReadText(t, config)
	WriteText(t, config, strings.Replace(strings.Replace(text, "name = ana", "", 1), "email = ana@example.com", "", 1), 0o600)
	a.Quiet(nil) // reading needs no name
	if a.Read(Plan+"tickets/T2.json") == "" {
		t.Error("nothing was fetched")
	}
	Contains(t, a.Command(false, func() { a.Write(Plan+"tickets/T3.json", "{}\n") }), "git config --global user.email")
	WriteText(t, config, text, 0o600)
	a.Quiet(nil)
	a.Clean()
}

// TestSyncOfManyAgents: commands that run at once on one machine take turns and lose nothing.
func TestSyncOfManyAgents(t *testing.T) {
	_, a, b := Machines(t)
	a.M.Use()
	const n = 6
	done := make(chan error, n)
	for i := range n {
		go func() {
			s := a.C.NewSync(false, 60*time.Second)
			err := s.Before(t.Context())
			if err == nil {
				err = os.WriteFile(a.Path(Plan+"tickets/N"+string(rune('0'+i))+".json"), []byte("{}\n"), 0o644)
			}
			done <- errors.Join(err, s.After(t.Context()))
		}()
	}
	for range n {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	a.Clean()
	b.Quiet(nil)
	if got, _ := filepath.Glob(b.Path(Plan + "tickets/N*.json")); len(got) != n {
		t.Errorf("arrived: %v", got)
	}
}

// TestSyncSilentRemote: a server that does not answer holds a command only for the limit, and the lock of the
// clone not at all. The next command does not try.
func TestSyncSilentRemote(t *testing.T) {
	r, a, _ := Machines(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	a.M.Use()
	config := filepath.Join(r.A.Home, ".gitconfig")
	WriteText(t, config, strings.Replace(ReadText(t, config), "insteadOf = ", "insteadOf = x", 1)+
		"[url \"ssh://git.example.com/\"]\n\tinsteadOf = https://git.example.com/\n", 0o600)
	t.Setenv("GIT_ALLOW_PROTOCOL", "ssh")
	t.Setenv("GIT_SSH_VARIANT", "simple")
	t.Setenv("GIT_SSH_COMMAND", "'"+filepath.ToSlash(exe)+"' -test.run=TestSilentServer --")
	started := filepath.Join(t.TempDir(), "started")
	t.Setenv("SILENT_SERVER", started)
	planrepo.OnlySSH(t)

	// A sync that had less time than the user set does not blame the remote: the next one still tries.
	short := a.C.NewSync(false, planrepo.DefaultSyncLimit)
	short.Within(5 * time.Second)
	if err := short.Before(t.Context()); err == nil || !strings.Contains(err.Error(), "agi had only 5s left") {
		t.Errorf("err = %v", err)
	}
	if err := os.Remove(started); err != nil { // it did try
		t.Error(err)
	}

	done := make(chan error, 1)
	begin := time.Now()
	go func() { done <- a.C.NewSync(false, 2*time.Second).Before(t.Context()) }()
	for deadline := begin.Add(20 * time.Second); ReadText(t, started) == ""; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("ssh was not started")
		}
	}
	_, unlock, err := a.C.Lock(t.Context())
	if err != nil || len(done) > 0 {
		t.Fatalf("the clone is locked while the server is silent: %v", err)
	}
	unlock()
	if err := <-done; err == nil || !strings.Contains(err.Error(), "did not answer within 2s") {
		t.Errorf("err = %v", err)
	}
	if took := time.Since(begin); took > 10*time.Second {
		t.Errorf("it took %v", took)
	}
	begin = time.Now()
	Contains(t, a.Command(false, nil), "did not answer a moment ago")
	if took := time.Since(begin); took > 1900*time.Millisecond {
		t.Errorf("the next command took %v", took)
	}
}

// TestSyncRenames: a file whose name changes only in case, which is one file on some disks, a file that
// becomes a folder, and one name used for both.
func TestSyncRenames(t *testing.T) {
	r, a, b := Machines(t)
	b.Quiet(nil)
	push := func() {
		t.Helper()
		r.A.Commit("rename")
		r.A.Git("push", "-q")
		b.Quiet(nil)
		b.Quiet(nil) // nothing of it is taken for a change of this machine
		b.Clean()
		if now := r.A.Git("--git-dir="+r.Remote, "rev-parse", "main"); now != r.A.Git("rev-parse", "HEAD") {
			t.Fatalf("something was pushed: %s", r.A.Git("--git-dir="+r.Remote, "show", "--stat", "main"))
		}
	}
	r.A.Git("mv", "sprints/roadmap.md", "sprints/Roadmap.md")
	push()
	r.A.Git("mv", "sprints/Roadmap.md", "sprints/x")
	r.A.Git("mv", "sprints/x", "sprints/roadmap.md")
	r.A.Write("sprints/roadmap.md", Lines+"new\n")
	push()
	r.A.Git("rm", "-q", "sprints/roadmap.md")
	r.A.Write("sprints/roadmap.md/index.md", Lines)
	push()
	r.A.Git("rm", "-q", "-r", "sprints/roadmap.md")
	r.A.Write("sprints/roadmap.md", Lines)
	push()
	if b.Read("sprints/roadmap.md") != Lines {
		t.Errorf("roadmap: %q", b.Read("sprints/roadmap.md"))
	}

	a.Quiet(nil)
	b.Write("sprints/s1/notes.md", "b")
	b.Git("add", "sprints")
	a.Write("sprints/s1", "a")
	a.Git("add", "sprints")
	a.Quiet(nil)
	Contains(t, b.Command(false, nil), "sprints/s1 is a file in the plan repo")
	if b.Read("sprints/s1/notes.md") != "b" {
		t.Error("the page is gone")
	}
	a.Quiet(nil)
	if a.Read("sprints/s1") != "a" {
		t.Error("the page of the other machine is gone")
	}
}

// TestSyncOfHandMadeCommits: what a person committed in the clone goes through the steps as well, also when a
// later commit took it back.
func TestSyncOfHandMadeCommits(t *testing.T) {
	r, a, b := Machines(t)
	planrepo.OnlySteps(t)
	planrepo.BeforeCommit(1, "scan", func(_ context.Context, _ *planrepo.Clone, files []planrepo.CommitFile) error {
		for _, f := range files {
			if strings.Contains(string(f.Data), "token") {
				return errors.New("a secret in " + f.Path)
			}
		}
		return nil
	})
	a.Write(Body, "a token\n")
	a.Git("commit", "-q", "-a", "-m", "by hand")
	Contains(t, a.Command(false, nil), "scan: a secret in "+Body)
	a.Write(Body, Lines+"more\n")
	a.Quiet(nil)
	if out := r.A.Git("--git-dir="+r.Remote, "log", "-p", "main"); strings.Contains(out, "token") {
		t.Error("the secret is in the history of the remote")
	}
	b.Quiet(nil)
	Contains(t, b.Read(Body), "more\n")
	a.Write(Body, "<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n")
	a.Git("commit", "-q", "-a", "-m", "by hand")
	Contains(t, a.Command(false, nil), Body, "holds the markers of a conflict")
	a.Clean()
}

// TestSyncOfAnEmptiedPage: one side deletes the text of a page and the other changes it.
func TestSyncOfAnEmptiedPage(t *testing.T) {
	_, a, b := Machines(t)
	const page = "sprints/roadmap.md"
	Both(a, b, page, "", Swap("one", "one b"))
	Contains(t, b.Command(false, nil), page+" was changed on this machine and in the plan repo")
	if got := MarkerID.ReplaceAllString(b.Read(page), "$1"); got != "<<<<<<< this machine\n"+Swap("one", "one b")+"=======\n>>>>>>> plan repo\n" {
		t.Errorf("%q", got)
	}
	b.Write(page, "settled\n")
	b.Git("add", page)
	b.Quiet(nil)
	a.Quiet(nil)
	if a.Read(page) != "settled\n" {
		t.Errorf("%q", a.Read(page))
	}
}

func TestSyncDropsStaleLocks(t *testing.T) {
	_, a, b := Machines(t)
	old := time.Now().Add(-time.Hour)
	for _, name := range []string{"refs/agi/next", "refs/heads/main", "index"} {
		lock := filepath.Join(b.C.Root, ".git", filepath.FromSlash(name)+".lock")
		WriteText(t, lock, "", 0o644)
		if err := os.Chtimes(lock, old, old); err != nil {
			t.Fatal(err)
		}
	}
	a.Quiet(func() { a.Write(Body, "new\n") })
	b.Quiet(nil)
	if b.Read(Body) != "new\n" {
		t.Error("the change did not arrive")
	}
}

// TestSyncOfARemovedPlan: a folder that somebody deleted in the clone is not deleted for the others.
func TestSyncOfARemovedPlan(t *testing.T) {
	_, a, b := Machines(t)
	if err := os.RemoveAll(a.Path(Plan)); err != nil {
		t.Fatal(err)
	}
	Contains(t, a.Command(false, nil), Plan+"plan.json and 2 more had been deleted on this machine")
	Arrived := func() {
		t.Helper()
		b.Quiet(nil)
		for _, m := range []*Machine{a, b} {
			if m.Read(Body) != Lines || m.Read(Plan+"tickets/T1.json") == "" || m.Read(Plan+"plan.json") == "" {
				t.Errorf("%s: the plan is gone", m.M.Name)
			}
			m.Clean()
		}
	}
	Arrived()
	// Also when the deletion is a commit, and beside another change.
	a.Git("rm", "-q", "-r", Plan)
	a.Git("commit", "-q", "-m", "by hand")
	Contains(t, a.Command(false, func() { a.Write("sprints/roadmap.md", "new\n") }), "had been deleted on this machine")
	Arrived()
	if b.Read("sprints/roadmap.md") != "new\n" {
		t.Error("the other change did not arrive")
	}
	for i := range 14 {
		a.Write("file"+string(rune('a'+i)), "x")
	}
	if said := a.Command(false, nil); strings.Count(said, "\n") != 10 || !strings.Contains(said, "4 more files are not shared") {
		t.Errorf("notes:\n%s", said)
	}
}

// TestSyncAfterARewriteDuringACommand: the push must not bring back what was taken out since the fetch.
func TestSyncAfterARewriteDuringACommand(t *testing.T) {
	r, a, b := Machines(t)
	good := a.Git("rev-parse", "HEAD")
	a.Quiet(func() { a.Write(Plan+"progress/events/E1.json", "{}\n") })
	said := b.Command(false, func() {
		b.Write(Plan+"progress/events/E2.json", "{}\n")
		r.A.Git("push", "-q", "-f", "origin", good+":refs/heads/main")
	})
	Contains(t, said, "was rewritten")
	if at := r.A.Git("--git-dir="+r.Remote, "rev-parse", "main"); at != good {
		t.Errorf("the remote has %s, want %s", at, good)
	}
	if b.Read(Plan+"progress/events/E2.json") == "" {
		t.Error("the change is gone")
	}
}

// TestSyncOfABrokenClone: the message names the cause.
func TestSyncOfABrokenClone(t *testing.T) {
	_, a, b := Machines(t)
	Both(a, b, Body, "a\n", "b\n")
	b.Write("plan-repo.json", "{")
	Contains(t, b.Command(false, nil), "plan-repo.json", "invalid JSON")
	if b.Read(Body) != "b\n" {
		t.Error("the body changed")
	}
}

// TestSilentServer is the ssh command of TestSyncSilentRemote.
func TestSilentServer(t *testing.T) {
	file := paths.FromOS().Var("SILENT_SERVER")
	if file == "" || len(os.Args) < 3 {
		t.Skip("only for TestSyncSilentRemote")
	}
	WriteText(t, file, "x", 0o600)
	time.Sleep(8 * time.Second)
}
