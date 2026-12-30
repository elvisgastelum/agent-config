package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// emptyPlanRemote gives two machines, an empty remote and a person who agrees. asks counts the questions.
func emptyPlanRemote(t *testing.T) (r *planrepotest.Repo, asks *int) {
	t.Helper()
	for _, name := range []string{"CLAUDECODE", "CLAUDE_CODE_SESSION_ID", "CODEX_THREAD_ID", "T3CODE_THREAD_ID", "OPENCODE", "PI_CODING_AGENT"} {
		t.Setenv(name, "")
	}
	r = planrepotest.New(t)
	r.Empty()
	for _, c := range []*planrepotest.Clone{r.B, r.A} {
		c.Use()
		saveInstalls(t, "", "planning")
	}
	asks = new(int)
	personAsked(t, func(q string) (bool, error) {
		*asks++
		return planrepotest.Yes(q)
	})
	return r, asks
}

// personAsked makes ask the person at the terminal; nil is nobody.
func personAsked(t *testing.T, ask planrepo.Ask) {
	t.Helper()
	old := askForRemote
	askForRemote = func() planrepo.Ask { return ask }
	t.Cleanup(func() { askForRemote = old })
}

func createPlanRepo(t *testing.T) (out, errs string) {
	t.Helper()
	return mustRun(t, "run", "plan", "repo", "create", planrepotest.PlanRemote, "--product", "web=Web", "--product", "api")
}

func connectArgs(product string) []string {
	return []string{"run", "plan", "repo", "connect", planrepotest.PlanRemote, "--product", product}
}

// remoteRefs are the refs of the bare remote, "" while it is empty.
func remoteRefs(r *planrepotest.Repo) string {
	return r.A.Git("--git-dir="+r.Remote, "for-each-ref")
}

const settingsPath = ".plans/settings.json"

// settingsText returns the committed settings of the current folder, "" when there are none.
func settingsText(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.FromSlash(settingsPath))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(data)
}

func writeHere(t *testing.T, name, text string) {
	t.Helper()
	path := filepath.FromSlash(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func noPlanClone(t *testing.T) {
	t.Helper()
	clone, err := planrepo.At(paths.FromOS().DataDir(), planrepotest.PlanRemote)
	if err != nil {
		t.Fatal(err)
	}
	var none *planrepo.NoCloneError
	if err := clone.Check(); !errors.As(err, &none) {
		t.Errorf("a clone was made: %v", err)
	}
}

// TestPlanRepoCreateAndConnect: the whole way, from an empty remote to a plan read on another machine.
func TestPlanRepoCreateAndConnect(t *testing.T) {
	r, asks := emptyPlanRemote(t)
	createPlanRepo(t)
	var web, api, settings string
	for _, product := range []string{"web", "api"} {
		dir := r.A.CodeRepo(product)
		mustRun(t, connectArgs(product)...)
		r.A.Git("-C", dir, "add", ".plans")
		r.A.Git("-C", dir, "commit", "-q", "-m", "connect")
		if product == "web" {
			web, settings = dir, settingsText(t)
		} else {
			api = dir
		}
	}
	t.Chdir(web)
	mustRun(t, "run", "plan", "new", "feat", "demo", "build it")
	mustRun(t, "run", "query", "UPDATE plan SET title = 'From web'")
	t.Chdir(api)
	if out, _ := mustRun(t, "run", "query", "--plan", "demo", "SELECT title FROM plan"); !strings.Contains(out, "From web") {
		t.Errorf("api: %s", out)
	}
	if *asks != 1 {
		t.Errorf("machine A was asked %d times", *asks)
	}

	*asks = 0
	r.B.CodeRepo("web")
	writeHere(t, settingsPath, settings)
	code, _, errs := run("run", "query", "--plan", "demo", "SELECT title FROM plan")
	if code == ExitOK || !strings.Contains(errs, planrepo.ConnectCommand) || *asks != 0 {
		t.Fatalf("without a clone: code=%d err=%q asks=%d", code, errs, *asks)
	}
	mustRun(t, "run", "plan", "repo", "connect")
	if got := settingsText(t); got != settings {
		t.Errorf("the settings changed: %q, want %q", got, settings)
	}
	if out, _ := mustRun(t, "run", "query", "--plan", "demo", "SELECT title FROM plan"); !strings.Contains(out, "From web") {
		t.Errorf("machine B: %s", out)
	}
	if *asks != 1 {
		t.Errorf("machine B was asked %d times", *asks)
	}
}

// TestPlanRepoTwice: create and connect again change nothing, and neither moves a repository elsewhere.
func TestPlanRepoTwice(t *testing.T) {
	r, asks := emptyPlanRemote(t)
	createPlanRepo(t)
	was := remoteRefs(r)
	if out, _ := createPlanRepo(t); !strings.Contains(out, "is a plan repo already") || remoteRefs(r) != was {
		t.Errorf("created again: %q", out)
	}

	r.A.CodeRepo("web")
	mustRun(t, connectArgs("web")...)
	text := settingsText(t)
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.FromSlash(settingsPath), old, old); err != nil {
		t.Fatal(err)
	}
	unchanged := func() {
		t.Helper()
		st, err := os.Stat(filepath.FromSlash(settingsPath))
		if err != nil || !st.ModTime().Equal(old) || settingsText(t) != text {
			t.Errorf("the settings were written: %v", err)
		}
	}
	asked := *asks
	for _, remote := range []string{planrepotest.PlanRemote, strings.TrimSuffix(planrepotest.PlanRemote, ".git")} {
		mustRun(t, "run", "plan", "repo", "connect", remote, "--product", "web")
		unchanged()
	}
	for _, args := range [][]string{
		connectArgs("api"),
		{"run", "plan", "repo", "connect", "https://git.example.com/team/other.git", "--product", "web"},
	} {
		if code, _, errs := run(args...); code != 1 || !strings.Contains(errs, "connected to the plan repo") {
			t.Errorf("%v: code=%d err=%q", args, code, errs)
		}
		unchanged()
	}
	if *asks != asked {
		t.Errorf("asked %d times more", *asks-asked)
	}
}

// TestPlanRepoNotEmpty: a remote that holds something else is left alone.
func TestPlanRepoNotEmpty(t *testing.T) {
	r, _ := emptyPlanRemote(t)
	other := filepath.Join(filepath.Dir(r.A.Home), "readme")
	r.A.Git("init", "-q", "-b", "main", other)
	if err := os.WriteFile(filepath.Join(other, "README.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.A.Git("-C", other, "add", ".")
	r.A.Git("-C", other, "commit", "-q", "-m", "readme")
	r.A.Git("-C", other, "push", "-q", r.URL(), "main")
	was := remoteRefs(r)
	code, _, errs := run("run", "plan", "repo", "create", planrepotest.PlanRemote, "--product", "web")
	if code != 1 || !strings.Contains(errs, "git.example.com/team/plans is not empty") || remoteRefs(r) != was {
		t.Errorf("code=%d err=%q", code, errs)
	}
}

// TestPlanRepoConnectKeepsSettings: the other keys stay, and a file that cannot be read is not touched.
func TestPlanRepoConnectKeepsSettings(t *testing.T) {
	r, _ := emptyPlanRemote(t)
	createPlanRepo(t)
	r.A.CodeRepo("web")
	const invalid = `{"tracking": "svn"}`
	writeHere(t, settingsPath, invalid)
	if code, _, errs := run(connectArgs("web")...); code != 1 || !strings.Contains(errs, "tracking") || settingsText(t) != invalid {
		t.Errorf("invalid: code=%d err=%q file=%q", code, errs, settingsText(t))
	}
	writeHere(t, settingsPath, `{"tracking": "kaneo", "kaneo": {"url": "https://k.example", "project": "RIG"}}`)
	mustRun(t, connectArgs("web")...)
	got := settingsText(t)
	for _, part := range []string{`"tracking": "kaneo"`, `"url": "https://k.example"`, `"project": "RIG"`, `"remote": "` + planrepotest.PlanRemote + `"`, `"product": "web"`} {
		if !strings.Contains(got, part) {
			t.Errorf("%s is missing in %s", part, got)
		}
	}
}

// TestPlanRepoWithoutAPerson: the error names the very command, and nothing is written or cloned.
func TestPlanRepoWithoutAPerson(t *testing.T) {
	r, _ := emptyPlanRemote(t)
	personAsked(t, nil)
	r.A.CodeRepo("web")
	for _, c := range []struct {
		args []string
		want string
	}{
		{
			[]string{"run", "plan", "repo", "create", planrepotest.PlanRemote, "--product", "web=Web shop"},
			"`agi run plan repo create " + planrepotest.PlanRemote + " --product 'web=Web shop'`",
		},
		{connectArgs("web"), "`agi run plan repo connect " + planrepotest.PlanRemote + " --product web`"},
	} {
		code, _, errs := run(c.args...)
		if code != 1 || !strings.Contains(errs, c.want) {
			t.Errorf("%v: code=%d err=%q", c.args, code, errs)
		}
		if got := settingsText(t); got != "" {
			t.Errorf("%v wrote %q", c.args, got)
		}
		noPlanClone(t)
	}
	if refs := remoteRefs(r); refs != "" {
		t.Errorf("pushed: %s", refs)
	}
}

// TestPlanRepoRefused: what connect and create refuse.
func TestPlanRepoRefused(t *testing.T) {
	r, asks := emptyPlanRemote(t)
	r.A.CodeRepo("web")
	refused := func(want int, part string, args ...string) {
		t.Helper()
		code, out, errs := run(args...)
		if code != want || !strings.Contains(errs, part) {
			t.Errorf("%v: code=%d err=%q", args, code, errs)
		}
		if strings.Contains(out+errs, "secret") {
			t.Errorf("%v shows the password: %q %q", args, out, errs)
		}
	}
	refused(ExitUsage, "agi run plan repo connect <remote> --product <id>", "run", "plan", "repo", "connect")
	const password = "https://u:secret@git.example.com/x.git"
	refused(ExitUsage, "credentials", "run", "plan", "repo", "connect", password)
	refused(ExitUsage, "credentials", "run", "plan", "repo", "create", password, "--product", "web")
	create := []string{"run", "plan", "repo", "create", planrepotest.PlanRemote}
	refused(ExitUsage, "--product", create...)
	refused(ExitUsage, "a b", append(create, "--product", "a b")...)
	refused(ExitUsage, "svn", append(create, "--product", "web", "--host", "git.example.com=svn")...)
	if *asks != 0 || remoteRefs(r) != "" {
		t.Errorf("asks=%d refs=%q", *asks, remoteRefs(r))
	}
	noPlanClone(t)

	createPlanRepo(t)
	web := r.A.CodeRepo("api")
	refused(1, "web, api", connectArgs("nope")...)
	if got := settingsText(t); got != "" {
		t.Errorf("unknown product wrote %q", got)
	}
	t.Chdir(r.A.Home)
	refused(1, "git repository", connectArgs("web")...)
	clone, err := planrepo.At(paths.FromOS().DataDir(), planrepotest.PlanRemote)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(clone.Root)
	refused(1, "clone of a plan repo", connectArgs("web")...)
	t.Chdir(web)
	writeHere(t, planrepo.SettingsFile, planrepotest.Settings)
	refused(1, "is a plan repo itself", connectArgs("web")...)
	if got := settingsText(t); got != "" {
		t.Errorf("a plan repo was connected: %q", got)
	}
}

// TestPlanRepoConnectNeverCommits: the person commits the settings file, and hears when git would not.
func TestPlanRepoConnectNeverCommits(t *testing.T) {
	r, _ := emptyPlanRemote(t)
	createPlanRepo(t)
	dir := r.A.CodeRepo("web")
	r.A.Git("-C", dir, "commit", "-q", "--allow-empty", "-m", "start")
	head := r.A.Git("-C", dir, "rev-parse", "HEAD")
	out, errs := mustRun(t, connectArgs("web")...)
	if !strings.Contains(out, "Commit "+settingsPath) || !strings.Contains(out, "v0.36.0") || strings.Contains(errs, "git ignores") {
		t.Errorf("out=%q err=%q", out, errs)
	}
	if now := r.A.Git("-C", dir, "rev-parse", "HEAD"); now != head {
		t.Errorf("HEAD moved to %s", now)
	}
	r.A.Git("-C", dir, "add", ".plans")
	r.A.Git("-C", dir, "commit", "-q", "-m", "connect")
	if out, _ := mustRun(t, connectArgs("web")...); strings.Contains(out, "Commit ") || strings.Contains(out, "v0.36.0") {
		t.Errorf("committed: %q", out)
	}

	r.A.CodeRepo("api")
	writeHere(t, ".gitignore", ".plans/\n")
	out, errs = mustRun(t, connectArgs("api")...)
	if !strings.Contains(errs, "git ignores "+settingsPath) || !strings.Contains(out, "Commit "+settingsPath) {
		t.Errorf("ignored: out=%q err=%q", out, errs)
	}
}

// TestPlanRepoHosts: the kinds of git servers that create records, and what it says about one it does not know.
func TestPlanRepoHosts(t *testing.T) {
	r, _ := emptyPlanRemote(t)
	file := func() string {
		return r.A.Git("--git-dir="+r.Remote, "show", "main:"+planrepo.SettingsFile)
	}
	const unknown = "which kind of git server git.example.com is"
	_, errs := mustRun(t, "run", "plan", "repo", "create", planrepotest.PlanRemote, "--product", "web", "--host", "git.example.com=gitea")
	if got := file(); !strings.Contains(got, `"git.example.com": "gitea"`) || strings.Contains(errs, unknown) {
		t.Errorf("file=%s err=%q", got, errs)
	}
	r.Empty()
	r.B.Use()
	if _, errs := createPlanRepo(t); !strings.Contains(errs, "warning:") || !strings.Contains(errs, unknown) {
		t.Errorf("err = %q", errs)
	}
	data, err := newPlanRepoSettings("gitlab.com/team/plans", []string{"a"}, nil)
	if err != nil || !strings.Contains(string(data), `"gitlab.com": "gitlab"`) {
		t.Errorf("%s, %v", data, err)
	}
}

// TestPlanRepoCreateWhilePlanning: a planning session pushes nothing.
func TestPlanRepoCreateWhilePlanning(t *testing.T) {
	r, asks := emptyPlanRemote(t)
	transcript := filepath.Join(r.A.Home, ".claude", "projects", "-code", "S1.jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"user","message":{"role":"user","content":"<command-name>/planning</command-name>"}}` + "\n"
	if err := os.WriteFile(transcript, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "S1")
	code, _, errs := run("run", "plan", "repo", "create", planrepotest.PlanRemote, "--product", "web")
	if code != 1 || !strings.Contains(errs, "planning is on") || *asks != 0 || remoteRefs(r) != "" {
		t.Errorf("code=%d err=%q asks=%d refs=%q", code, errs, *asks, remoteRefs(r))
	}
	noPlanClone(t)
}
