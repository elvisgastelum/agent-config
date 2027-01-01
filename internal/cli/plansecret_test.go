package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// TestSecretsStayOutOfThePlanRepo: a write that holds a secret changes nothing, so no event keeps it, and each way
// that docs/plan-repo.md names to go on works.
func TestSecretsStayOutOfThePlanRepo(t *testing.T) {
	r, a, b, on := syncMachines(t)
	secret := "gh" + "p_" + strings.Repeat("Zq9x", 9)
	never := func(where, text string) {
		t.Helper()
		if strings.Contains(text, secret) {
			t.Errorf("%s has the secret: %s", where, text)
		}
	}
	refused := func(args ...string) {
		t.Helper()
		before := treeState(t, a.Clone.Root)
		code, out, errs := run(args...)
		never("the output", out+errs)
		if code != ExitFailure || !strings.Contains(errs, "agi wrote nothing") || !strings.Contains(errs, "GitHub token") {
			t.Errorf("code=%d out=%q err=%q", code, out, errs)
		}
		for name, was := range before {
			if now := treeState(t, a.Clone.Root)[name]; now != was && !strings.Contains(name, ".git") {
				t.Errorf("%s changed", name)
			}
		}
	}
	history := func() string { return r.A.Git("--git-dir="+r.Remote, "log", "-p", "--all") }

	refused("run", "plan", "new", "feat", "demo", "use "+secret)
	mustRun(t, "run", "plan", "new", "feat", "demo", "build it")
	addRecord(t, "INSERT INTO epics (title, goal, done_when, position) VALUES ('x', 'x', 'x', 1)")
	refused("run", "query", "UPDATE epics SET goal = '"+secret+"'")
	refused("run", "query", "UPDATE epics SET body = 'one\n"+secret+"'")
	refused("run", "query", "INSERT INTO facts (topic, fact, source) VALUES ('x', '"+secret+"', 'x')")
	code, out, errs := run("run", "query", "INSERT INTO epics (id, title, goal, done_when, position) VALUES ('"+secret+"', 'x', 'x', 'x', 1)")
	if never("the output", out+errs); code == ExitOK || !strings.Contains(errs, "nothing was written") {
		t.Errorf("code=%d err=%q", code, errs)
	}
	if out, _ := mustRun(t, "run", "query", "SELECT goal, body FROM epics"); strings.Contains(out, secret) {
		t.Error("the engine has the secret")
	}
	mustRun(t, "run", "query", "UPDATE epics SET goal = 'see the vault'")
	never("the remote", history())

	// An event that holds one, as an older agi could write it: to edit the file is enough.
	dir := filepath.Dir(globOne(t, filepath.Join(a.Clone.Plans, "*", "demo", "plan.json")))
	var event, text string
	files, err := filepath.Glob(filepath.Join(dir, "progress", "events", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if s := planrepotest.ReadText(t, f); strings.Contains(s, "see the vault") {
			event, text = f, s
		}
	}
	planrepotest.WriteText(t, event, strings.Replace(text, "see the vault", secret, 1), 0o644)
	_, errs = mustRun(t, "run", "query", "SELECT 1")
	never("the warning", errs)
	if strings.Count(errs, "warning: secret scan: ") != 1 || !strings.Contains(errs, filepath.Base(event)+" (line ") {
		t.Errorf("err = %q", errs)
	}
	planrepotest.WriteText(t, event, strings.Replace(text, "see the vault", "in the vault", 1), 0o644)
	if out, errs := mustRun(t, "run", "query", "SELECT goal FROM epics"); !strings.Contains(out, "in the vault") || errs != "" {
		t.Errorf("out=%q err=%q", out, errs)
	}
	never("the remote", history())

	// One that is shared already: the same edit takes it out of the files of every machine.
	planrepotest.Upstream(r, func(git func(args ...string)) {
		rel, err := filepath.Rel(a.Clone.Root, event)
		if err != nil {
			t.Fatal(err)
		}
		r.A.Write(filepath.ToSlash(rel), strings.Replace(text, "see the vault", secret, 1))
		git("commit", "-q", "-a", "-m", "by hand")
	})
	for _, m := range []struct {
		c    *planrepotest.Clone
		code *planrepotest.Code
	}{{r.B, b}, {r.A, a}} {
		on(m.c, m.code)
		if out, errs := mustRun(t, "run", "query", "SELECT goal FROM epics"); !strings.Contains(out, secret) || errs != "" {
			t.Fatalf("out=%q err=%q", out, errs)
		}
	}
	planrepotest.WriteText(t, event, strings.Replace(text, "see the vault", "taken out", 1), 0o644)
	mustRun(t, "run", "query", "SELECT 1")
	on(r.B, b)
	if out, errs := mustRun(t, "run", "query", "SELECT goal FROM epics"); !strings.Contains(out, "taken out") || errs != "" {
		t.Errorf("out=%q err=%q", out, errs)
	}
}

func TestAllowSecretCommand(t *testing.T) {
	r, _, _, _ := syncMachines(t)
	mustRun(t, "run", "plan", "new", "feat", "demo", "build it")
	write := []string{"run", "query", "UPDATE plan SET outcome = 'Send Authorization: required-for-oauth2-login, not -----BEGIN " + "PRIVATE KEY-----.'"}
	if code, _, errs := run(write...); code != ExitFailure || !strings.Contains(errs, "agi run plan repo allow-secret") {
		t.Fatalf("code=%d err=%q", code, errs)
	}
	file := filepath.Join(t.TempDir(), "text.md")
	planrepotest.WriteText(t, file, "Send Authorization: required-for-oauth2-login, not -----BEGIN "+"PRIVATE KEY-----.\n", 0o644)
	allow := []string{"run", "plan", "repo", "allow-secret", file}
	if code, _, errs := run(allow...); code != ExitFailure || !strings.Contains(errs, "only a person") { // tests have no terminal
		t.Errorf("code=%d err=%q", code, errs)
	}
	old := askForRemote
	t.Cleanup(func() { askForRemote = old })
	askForRemote = func() planrepo.Ask { return planrepotest.Yes }
	if out, _ := mustRun(t, allow...); !strings.HasPrefix(out, "allowed on this machine: 2.") {
		t.Errorf("out = %q", out)
	}
	if out, _ := mustRun(t, allow...); !strings.HasPrefix(out, "nothing to allow") {
		t.Errorf("out = %q", out)
	}
	mustRun(t, write...)
	if code, _, _ := run(allow[:4]...); code != ExitUsage {
		t.Errorf("without a file: code=%d", code)
	}
	if code, _, errs := run(append(allow[:4:4], filepath.Join(t.TempDir(), "none"))...); code != ExitFailure || errs == "" {
		t.Errorf("a missing file: code=%d err=%q", code, errs)
	}
	plain := t.TempDir()
	r.A.Git("init", "-q", plain)
	if code, _, errs := run(append(allow, "--project", plain)...); code != ExitUsage || !strings.Contains(errs, "not connected") {
		t.Errorf("without a plan repo: code=%d err=%q", code, errs)
	}
}

func TestPlanRepoCreateWithSecret(t *testing.T) {
	r, asks := emptyPlanRemote(t)
	secret := "gh" + "p_" + strings.Repeat("Zq9x", 9)
	before := remoteRefs(r)
	code, out, errs := run("run", "plan", "repo", "create", planrepotest.PlanRemote, "--product", "web="+secret)
	if code != ExitFailure || !strings.Contains(errs, "wrote nothing") || !strings.Contains(errs, ": plan-repo.json (line ") || strings.Contains(out+errs, secret) {
		t.Errorf("code=%d out=%q err=%q", code, out, errs)
	}
	if *asks != 0 || remoteRefs(r) != before {
		t.Error("agi asked or pushed")
	}
}
