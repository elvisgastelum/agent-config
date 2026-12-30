package planrepo_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// TestSyncAfterAFetchByHand: git fetch in the clone moves refs/remotes/origin/main to a commit that nobody
// checked. agi writes nothing of it, neither with a fetch of its own nor without.
func TestSyncAfterAFetchByHand(t *testing.T) {
	r, _, b := Machines(t)
	good := r.A.Git("rev-parse", "HEAD")
	blob := object(t, r.A, "blob", []byte("x"))
	up := tree(t, r.A, [2]string{"100644 escaped.txt", blob})
	settings := r.A.Git("rev-parse", "HEAD:plan-repo.json")
	bad := tree(t, r.A, [2]string{"40000 ..", up}, [2]string{"100644 plan-repo.json", settings})
	commit := object(t, r.A, "commit", []byte("tree "+bad+"\nparent "+good+"\nauthor x <x@x> 1 +0000\ncommitter x <x@x> 1 +0000\n\nx\n"))
	// During a command, which then does not fetch again before it pushes.
	Contains(t, b.Command(false, func() {
		r.A.Git("push", "-q", "origin", commit+":refs/heads/main")
		r.B.Git("-C", b.C.Root, "fetch", "-q")
		b.Write(Plan+"progress/events/E1.json", "{}\n")
	}), "agi does not use commit", "leaves its folder")
	if at := b.Git("rev-parse", "refs/remotes/origin/main"); at != commit {
		t.Fatalf("origin/main = %s", at)
	}
	for range 2 {
		Contains(t, b.Command(false, nil), "agi does not use commit", "leaves its folder")
	}
	if _, err := os.Lstat(filepath.Join(b.C.Home, "escaped.txt")); err == nil {
		t.Error("a file was written outside the clone")
	}
	if out := b.Git("for-each-ref", "refs/agi/next"); out != "" || b.Git("rev-parse", "HEAD") == commit {
		t.Errorf("agi began to use the commit: %s", out)
	}

	// The server is repaired by force, which is no rewritten history for whoever never used the commit.
	r.A.Git("push", "-q", "-f", "origin", good+":refs/heads/main")
	b.Quiet(nil)
	last := b.Git("rev-parse", "HEAD")
	// A fetch by hand does not hide a history that was rewritten either.
	r.A.Git("push", "-q", "-f", "origin", good+":refs/heads/main")
	r.B.Git("-C", b.C.Root, "fetch", "-q")
	Contains(t, b.Command(false, nil), "was rewritten")
	if at := r.A.Git("--git-dir="+r.Remote, "rev-parse", "main"); at != good || last == good {
		t.Errorf("the remote has %s: something was pushed back", at)
	}
}

func TestInsteadOf(t *testing.T) {
	const query = `agi run query --plan 12-2026/shop "`
	for name, want := range map[string]string{
		Plan + "plan.json":               query + `UPDATE plan SET state = 'archived'", or set it to cancelled`,
		Plan + "plan.md":                 query + `UPDATE plan SET body = NULL"`,
		Plan + "tickets/T1.json":         query + `DELETE FROM tickets WHERE id = 'T1'"`,
		Plan + "Tickets/T1.md":           query + `UPDATE tickets SET body = NULL WHERE id = 'T1'"`,
		Plan + "epics/E%27%24.md":        query + `UPDATE epics SET body = NULL WHERE id = '<id>'"`,
		Plan + "blocks/x.json":           "run a DELETE FROM blocks with " + query + `..."`,
		Plan + "progress/events/E1.json": "Events are the history of the plan and stay",
		"sprints/roadmap.md":             "run agi run sprint remove sprints/roadmap.md",
		"prds/app/alpha.md":              "To remove a PRD for everyone, run agi run prd remove <id>",
		"plan-repo.json":                 "Do not delete files in the clone by hand.",
		"plans/12-2026/a b/plan.md":      `agi run query --plan <plan> "UPDATE plan SET body = NULL"`,
	} {
		if got := planrepo.InsteadOf([]string{name}); !strings.HasPrefix(got, "Do not delete files in the clone by hand.") || !strings.Contains(got, want) {
			t.Errorf("%s: %s", name, got)
		}
	}
	Contains(t, planrepo.InsteadOf([]string{Plan + "facts/1.json", Plan + "plan.json"}), "'archived'")
}

func TestSyncOfAnEmptyRemote(t *testing.T) {
	r := New(t)
	planrepo.AllowFileRemotes(t)
	r.A.Git("--git-dir="+r.Remote, "update-ref", "-d", "refs/heads/main")
	c := locate(t, t.TempDir(), PlanRemote)
	if err := c.Make(t.Context(), Yes); err != nil {
		t.Fatal(err)
	}
	m := &Machine{T: t, M: r.A, C: c}
	m.Quiet(nil)
	r.A.Write("plan-repo.json", Settings)
	r.A.Commit("set up")
	r.A.Git("push", "-q", "origin", "HEAD:refs/heads/main")
	m.Quiet(nil)
	if m.Read("plan-repo.json") != Settings {
		t.Error("the first commit did not arrive")
	}
	m.Clean()
}

func TestQuietEnv(t *testing.T) {
	r := New(t)
	c := r.A.Connect(r).Clone
	get := func(environ ...string) string {
		t.Helper()
		env, err := c.QuietEnv(t.Context(), environ)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(env, " ")
	}
	Contains(t, get(), "GIT_SSH_COMMAND=ssh -o BatchMode=yes", "GIT_ASKPASS=", "SSH_ASKPASS_REQUIRE=never")
	if got := get("GIT_SSH_COMMAND=mine", "GIT_ASKPASS=mine"); strings.Contains(got, "GIT_SSH") || strings.Contains(got, "GIT_ASKPASS") {
		t.Errorf("the settings of the person are replaced: %s", got)
	}
	r.A.Git("config", "--global", "core.sshCommand", "mine")
	r.A.Git("config", "--global", "core.askPass", "mine")
	if got := get(); strings.Contains(got, "GIT_SSH") || strings.Contains(got, "GIT_ASKPASS") {
		t.Errorf("the config of the person is replaced: %s", got)
	}
}
