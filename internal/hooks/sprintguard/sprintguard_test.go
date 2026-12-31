package sprintguard_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/hooks/planningguard"
	"github.com/elvisgastelum/agent-config/internal/hooks/sprintguard"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// TestMaintenanceDocumented keeps the list in docs/sprint-guard.md equal to the code's.
func TestMaintenanceDocumented(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "sprint-guard.md"))
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile("(?m)^- Built-in maintenance commands.*$").Find(doc)
	var got []string
	for _, m := range regexp.MustCompile("`/([^`]+)`").FindAllSubmatch(line, -1) {
		if string(m[1]) != "sprint" {
			got = append(got, string(m[1]))
		}
	}
	slices.Sort(got)
	got = slices.Compact(got)
	want := planningguard.MaintenanceCommands()
	if !slices.Equal(got, want) {
		t.Errorf("documented maintenance commands = %v, want %v", got, want)
	}
}

func TestSprintActive(t *testing.T) {
	user := func(cmd string) string {
		return `{"type":"user","message":{"role":"user","content":"<command-name>/` + cmd + `</command-name>"}}`
	}
	skill := func(name string) string {
		return `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Skill","input":{"skill":"` + name + `"}}]}}`
	}
	for name, tc := range map[string]struct {
		lines []string
		want  bool
	}{
		"none":                        {nil, false},
		"sprint only":                 {[]string{user("sprint")}, true},
		"sprint then prd":             {[]string{user("sprint"), user("prd")}, false},
		"prd then sprint":             {[]string{user("prd"), user("sprint")}, true},
		"assistant skill sprint":      {[]string{skill("sprint")}, false},
		"sprint then helper skill":    {[]string{user("sprint"), skill("commit")}, true},
		"prd then skill sprint":       {[]string{user("prd"), skill("sprint")}, false},
		"non json lines skipped":      {[]string{"not json command-name Skill", user("sprint"), "{bad command-name"}, true},
		"meta skill expansion":        {[]string{user("prd"), `{"type":"user","isMeta":true,"message":{"role":"user","content":"<command-name>/sprint</command-name>"}}`}, false},
		"other command only":          {[]string{user("prd")}, false},
		"sprint then compact":         {[]string{user("sprint"), user("compact")}, true},
		"sprint then maintenance":     {[]string{user("sprint"), user("cost"), user("model"), user("status"), user("help"), user("context"), user("clear")}, true},
		"compact then prd":            {[]string{user("sprint"), user("compact"), user("prd")}, false},
		"prd then compact":            {[]string{user("prd"), user("compact")}, false},
		"compact only":                {[]string{user("compact")}, false},
		"compact with args":           {[]string{user("sprint"), `{"type":"user","message":{"role":"user","content":"<command-name>/compact</command-name><command-args>keep sprint</command-args>"}}`}, true},
		"compact summary ignored":     {[]string{user("sprint"), user("compact"), `{"type":"user","isCompactSummary":true,"message":{"role":"user","content":"<command-name>/prd</command-name>"}}`}, true},
		"sprint then exit and rewind": {[]string{user("sprint"), user("rewind"), user("exit")}, true},
		"assistant text mentions":     {[]string{`{"type":"assistant","message":{"content":"<command-name>/sprint</command-name>"}}`}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := sprintguard.SprintActive(strings.NewReader(strings.Join(tc.lines, "\n"))); got != tc.want {
				t.Errorf("SprintActive = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBlockMessage(t *testing.T) {
	want := "This session is running /sprint: x /sprint writes only the sprint pages, the roadmap and the PRDs of the plan repo (agent-config run sprint next --json prints the folder of the pages, agent-config run products list --json the prd_path of each product). To do other work, start a fresh session (/clear or a new session)."
	if got := sprintguard.BlockMessage("x"); got != want {
		t.Errorf("BlockMessage = %q", got)
	}
}

func TestSprintFile(t *testing.T) {
	for rel, want := range map[string]bool{
		"roadmap.md":        true,
		"ROADMAP.md":        true,
		"sprint-2026-07.md": true,
		"Sprint-Pilot.md":   true,
		"sprint-.md":        false,
		"sprint.md":         false,
		"other.md":          false,
		"":                  false,
	} {
		if got := sprintguard.SprintFile(rel); got != want {
			t.Errorf("SprintFile(%q) = %v, want %v", rel, got, want)
		}
	}
}

// TestCLIDetailNamesGuide: the sentence a refused agent-config call gets names guide.
func TestCLIDetailNamesGuide(t *testing.T) {
	if !strings.Contains(sprintguard.CLIDetail, "guide") {
		t.Errorf("CLIDetail does not name guide: %q", sprintguard.CLIDetail)
	}
}

// TestAgentConfigForms: only the read-only forms and plain help calls pass. query, plan, hook,
// statusline and delegate do not, also with a --help the command would read as a value or operand.
func TestAgentConfigForms(t *testing.T) {
	for _, args := range [][]string{
		{"run", "products", "list", "--json"}, {"run", "company", "show", "--json"},
		{"run", "sprint", "next", "--json"}, {"run", "sprint", "backlog", "--json"},
		{"run", "sprint", "tally", "--json"}, {"run", "sprint", "tally", "2026-07", "--json"},
		{"run", "prd", "id", "app"}, {"run", "prd", "find", "PRD-1"}, {"run", "prd", "check", "a.md"}, {"run", "prd", "scan", "a.md"},
		{"run", "find", "RAG-7K2MX"}, {"run", "find", "RAG-7K2MX", "--json"},
		{"guide"}, {"guide", "run", "query"}, {"guide", "list"}, {"guide", "planning"},
		{"company", "show", "--json"}, {"sprint", "tally", "--json"}, {"prd", "check", "a.md"}, {"prd", "find", "PRD-1"},
		{"products", "list", "--json"}, {"sprint", "next"}, {"--help"}, {"-h"}, {"install", "--help"},
	} {
		if !planningguard.CLIReads(args, sprintguard.Item) {
			t.Errorf("%q: denied", args)
		}
	}
	for _, args := range [][]string{
		nil, {"install"}, {"query", "SELECT 1"}, {"plan", "new", "feat", "x", "r"}, {"plan", "publish"},
		{"plan", "new", "feat", "x", "--", "--help"}, {"plan", "export", "--out", "--help"},
		{"query", "SELECT 1", "--project", "--help"}, {"--help", "plan", "publish"}, {"--version", "plan", "publish"},
		{"hook", "x", "--help"}, {"delegate", "edit", "x", "--", "--help"}, {"delegate", "--help"},
		{"run", "prd", "new", "app", "pay"}, {"run", "prd", "remove", "PRD-APP-001"}, {"run", "company", "set", "--path", "x"},
		{"run", "products", "set", "x"}, {"run", "products", "add", "x"}, {"run", "query", "SELECT 1"}, {"run", "plan", "progress"},
		{"run", "find", "RAG-7K2MX", "--project", "/x"}, {"catalog", "--json"}, {"status"}, {"run", "catalog"}, {"run", "--", "products", "list"},
		{"install", "--", "--help"}, {"pla?", "export", "--out", "--help"},
		{"guide", "--json"}, {"guide", "--serve"}, {"guide", "--epub"}, {"guide", "--epub=x.epub"}, {"run", "guide"},
	} {
		if planningguard.CLIReads(args, sprintguard.Item) || planningguard.CLIWritesPages(args, sprintguard.Item) {
			t.Errorf("%q: allowed", args)
		}
	}
}

// TestPageWritingForms: only the sprint commands that write, without options, change a page.
func TestPageWritingForms(t *testing.T) {
	for _, args := range [][]string{
		{"run", "sprint", "new"}, {"run", "sprint", "new", "2026-01-05"}, {"run", "sprint", "roadmap"},
		{"run", "sprint", "take", "2026-07", "T1", "T2"}, {"run", "sprint", "drop", "T1"}, {"run", "sprint", "remove", "2026-07"},
	} {
		if !planningguard.CLIWritesPages(args, sprintguard.Item) {
			t.Errorf("%q: denied", args)
		}
	}
	for _, args := range [][]string{
		{"run", "sprint", "take", "2026-07", "T1", "--json"}, {"run", "sprint", "new", "--x"},
		{"run", "sprint", "next"}, {"run", "prd", "new", "app", "pay"},
	} {
		if planningguard.CLIWritesPages(args, sprintguard.Item) {
			t.Errorf("%q: allowed", args)
		}
	}
}

// sandbox is a code repo connected to the plan repo, with the sprint pages sprint-2026-07.md and
// roadmap.md and the PRD a.md of the product app.
type sandbox struct {
	r             *planrepotest.Repo
	code          *planrepotest.Code
	sprints, prds string
	host          sprintguard.Host
}

func newSandbox(t *testing.T) sandbox {
	t.Helper()
	r := planrepotest.New(t)
	code := r.A.Connect(r)
	sprints := filepath.Join(code.Clone.Root, planrepo.SprintsDir)
	prds := filepath.Join(code.Clone.Root, planrepo.PRDsDir, "app")
	for _, path := range []string{filepath.Join(sprints, "sprint-2026-07.md"), filepath.Join(sprints, "roadmap.md"), filepath.Join(prds, "a.md")} {
		planrepotest.WriteText(t, path, "x\n", 0o644)
	}
	host := sprintguard.Host{Environ: paths.FromOS().Environ, Getwd: os.Getwd, DataDir: func() string { return code.DataDir }}
	return sandbox{r, code, sprints, prds, host}
}

// detail runs Rules over one tool call made in cwd and returns the detail it is denied with, "" when it passes.
func (s sandbox) detail(cwd, tool string, toolInput map[string]any) string {
	input := map[string]any{"cwd": cwd, "tool_name": tool, "tool_input": toolInput}
	g := planningguard.NewWithPolicy(s.host, sprintguard.Policy())
	for _, rule := range sprintguard.Rules {
		if detail := rule(g, input); detail != "" {
			return detail
		}
	}
	return ""
}

func (s sandbox) write(cwd, tool, path string) string {
	field := "file_path"
	if tool == "NotebookEdit" {
		field = "notebook_path"
	}
	return s.detail(cwd, tool, map[string]any{field: path})
}

func (s sandbox) bash(cwd, command string) string {
	return s.detail(cwd, "Bash", map[string]any{"command": command})
}

// TestFileWrites: file tools write only a sprint page, the roadmap or a PRD that exists.
func TestFileWrites(t *testing.T) {
	s := newSandbox(t)
	root, dir := s.code.Clone.Root, s.code.Dir
	for _, name := range []string{"sprints/other.md", "sprints/sub/sprint-2026-01.md", "plans/12-2026/shop/tickets/T1.md"} {
		planrepotest.WriteText(t, filepath.Join(root, filepath.FromSlash(name)), "x\n", 0o644)
	}
	planrepotest.WriteText(t, filepath.Join(dir, "sprint-2026-07.md"), "x\n", 0o644)
	in := func(name string) string { return filepath.Join(root, filepath.FromSlash(name)) }
	for _, tool := range planningguard.FileWriteTools {
		for path, want := range map[string]string{
			in("sprints/sprint-2026-07.md"):               "",
			in("sprints/roadmap.md"):                      "",
			in("prds/app/a.md"):                           "",
			in("sprints/sprint-2026-08.md"):               sprintguard.NewPageDetail,
			in("prds/app/new.md"):                         sprintguard.NewPageDetail,
			in("sprints/other.md"):                        sprintguard.FileWriteDetail,
			in("sprints/sub/sprint-2026-01.md"):           sprintguard.FileWriteDetail,
			in(".git/config"):                             sprintguard.FileWriteDetail,
			in("plans/12-2026/shop/tickets/T1.md"):        sprintguard.FileWriteDetail,
			in("plan-repo.json"):                          sprintguard.FileWriteDetail,
			filepath.Join(dir, "sprint-2026-07.md"):       sprintguard.FileWriteDetail,
			filepath.Join(dir, ".plans", "x.md"):          sprintguard.FileWriteDetail,
			filepath.Join(dir, ".plans", "settings.json"): sprintguard.SettingsDetail,
		} {
			if got := s.write(dir, tool, path); got != want {
				t.Errorf("%s %s: %q, want %q", tool, path, got, want)
			}
		}
	}
}

// TestLinks: a link is judged by where it leads.
func TestLinks(t *testing.T) {
	s := newSandbox(t)
	dir := s.code.Dir
	outside := filepath.Join(dir, "outside.md")
	planrepotest.WriteText(t, outside, "x\n", 0o644)
	for link, to := range map[string]string{
		filepath.Join(dir, "in.md"):             filepath.Join(s.sprints, "roadmap.md"),
		filepath.Join(s.sprints, "sprint-1.md"): outside,
		filepath.Join(s.sprints, "sprint-2.md"): filepath.Join(dir, "none.md"),
	} {
		if err := os.Symlink(to, link); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
	}
	for path, allowed := range map[string]bool{
		filepath.Join(dir, "in.md"):             true, // leads to the roadmap
		filepath.Join(s.sprints, "sprint-1.md"): false,
		filepath.Join(s.sprints, "sprint-2.md"): false,
	} {
		if got := s.write(dir, "Write", path); (got == "") != allowed {
			t.Errorf("%s: %q, allowed want %v", path, got, allowed)
		}
	}
}

// TestNoBareRepository: no path a /sprint run may write is a file of a bare repository, whose
// config git would run programs from.
func TestNoBareRepository(t *testing.T) {
	s := newSandbox(t)
	for _, dir := range []string{s.sprints, s.prds} {
		for _, name := range []string{"HEAD", "config", "x/HEAD", "x/head", "x/config", "x/objects/info/alternates", "x/refs/heads/main"} {
			path := filepath.Join(dir, filepath.FromSlash(name))
			planrepotest.WriteText(t, path, "x\n", 0o644)
			if got := s.write(s.code.Dir, "Write", path); got != sprintguard.FileWriteDetail {
				t.Errorf("%s: %q", path, got)
			}
			if err := os.RemoveAll(filepath.Join(dir, "x")); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// TestShellWritesNothing: no shell command writes a page, or anything else.
func TestShellWritesNothing(t *testing.T) {
	s := newSandbox(t)
	page := filepath.ToSlash(filepath.Join(s.sprints, "roadmap.md"))
	added := filepath.ToSlash(filepath.Join(s.sprints, "sprint-new.md"))
	for _, command := range []string{
		"echo x > '" + page + "'", "echo x >> '" + page + "'", "cp '" + page + "' '" + added + "'",
		"mv '" + page + "' '" + added + "'", "rm '" + page + "'", "touch '" + added + "'", "mkdir '" + added + "'",
	} {
		if s.bash(s.code.Dir, command) == "" {
			t.Errorf("%s: allowed", command)
		}
	}
}

// TestGitOnlyReads: agi commits and pushes by itself, so git only reads in the clone.
func TestGitOnlyReads(t *testing.T) {
	s := newSandbox(t)
	git := "git -C '" + filepath.ToSlash(s.code.Clone.Root) + "' "
	for command, allowed := range map[string]bool{
		"status": true, "diff": true, "log": true,
		"add sprints/roadmap.md": false, "commit -m x": false, "push": false, "push origin": false,
		"pull": false, "fetch": false, "rebase main": false,
	} {
		if got := s.bash(s.code.Dir, git+command); (got == "") != allowed {
			t.Errorf("git %s: %q, allowed want %v", command, got, allowed)
		}
	}
}

// TestCommittedPlanRepo: a run works only on the plan repo that the last commit of a connected repository names.
func TestCommittedPlanRepo(t *testing.T) {
	s := newSandbox(t)
	page := filepath.Join(s.sprints, "roadmap.md")
	if got := s.write(s.r.A.Dir, "Write", page); got != sprintguard.FileWriteDetail {
		t.Errorf("write from a repository that is not connected: %q", got)
	}
	if got := s.write(s.code.Dir, "Write", page); got != "" {
		t.Fatalf("write from the connected repository: %q", got)
	}
	if got := s.bash(s.code.Dir, "agi run sprint new"); got != "" {
		t.Fatalf("sprint new in the connected repository: %q", got)
	}

	settings := filepath.Join(s.code.Dir, ".plans", "settings.json")
	committed := planrepotest.ReadText(t, settings)
	planrepotest.WriteText(t, settings, strings.Replace(committed, "team/plans", "team/other", 1), 0o644)
	other, err := planrepo.Find(s.code.DataDir, s.code.Dir)
	if err != nil {
		t.Fatal(err)
	}
	theirs := filepath.Join(other.Root, planrepo.SprintsDir, "roadmap.md")
	planrepotest.WriteText(t, theirs, "x\n", 0o644)
	planrepotest.WriteText(t, filepath.Join(other.Root, planrepo.SettingsFile), planrepotest.Settings, 0o644)
	if err := os.MkdirAll(filepath.Join(other.Root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{page, theirs} {
		if got := s.write(s.code.Dir, "Write", path); got == "" {
			t.Errorf("write %s with an uncommitted plan repo: allowed", path)
		}
	}
	if got := s.bash(s.code.Dir, "agi run sprint new"); got != sprintguard.SettingsDetail {
		t.Errorf("sprint new with an uncommitted plan repo: %q", got)
	}
}

// TestGitUnderPlans: no git call runs inside .plans/, where /planning may have written a repository
// whose config runs programs, or in a folder that cannot be known; it runs in a folder outside
// the current repository.
func TestGitUnderPlans(t *testing.T) {
	repo, prds := t.TempDir(), t.TempDir()
	for _, dir := range []string{filepath.Join(repo, ".plans", "x"), filepath.Join(repo, "docs"), filepath.Join(prds, "sub")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	commands := map[string]bool{
		"git -C .plans/x status": true, "git -C .plans status": true, "cd .plans/x && git log": true,
		"cd .plans && git -C x show": true, "git -C docs/../.plans/x status": true, "git -C .Plans/x status": true,
		"git -C .plans/x add a.md": true, "git -C .plans/x commit -m x": true, "git -C .plans/x push origin": true,
		"git status": false, "git -C docs log": false, "git -C .plans/.. status": false,
		"git -C '" + prds + "' status": false, "cd '" + prds + "' && git -C sub log": false,
	}
	if err := os.Symlink(filepath.Join(repo, ".plans", "x"), filepath.Join(repo, "link")); err == nil {
		commands["git -C link status"] = true
		commands["cd link && git log"] = true
	}
	host := sprintguard.Host{Environ: paths.FromOS().Environ, Getwd: func() (string, error) { return repo, nil }}
	for command, want := range commands {
		g := planningguard.NewWithPolicy(host, sprintguard.Policy())
		input := map[string]any{"cwd": repo, "tool_name": "Bash", "tool_input": map[string]any{"command": command}}
		if got := planningguard.ShellWriteRule(g, input); (got == planningguard.GitPlansDetail) != want || !want && got != "" {
			t.Errorf("%s: %q", command, got)
		}
	}
	g := planningguard.NewWithPolicy(host, sprintguard.Policy())
	if got := sprintguard.Command(g, planningguard.Call{Word: "git", Args: []string{"status"}}); got != planningguard.GitPlansDetail {
		t.Errorf("git status in an unknown folder: %q", got)
	}
}

// TestPageWritingAfterCd: a cd does not take sprint new or sprint take to the plan repo of another repository.
func TestPageWritingAfterCd(t *testing.T) {
	s := newSandbox(t)
	base := filepath.Dir(s.code.Dir)
	unconnected, theirs := filepath.Join(base, "unconnected"), filepath.Join(base, "theirs")
	s.r.A.Git("init", "-q", unconnected)
	s.r.A.Git("init", "-q", theirs)
	settings := planrepotest.ReadText(t, filepath.Join(s.code.Dir, ".plans", "settings.json"))
	planrepotest.WriteText(t, filepath.Join(theirs, ".plans", "settings.json"), strings.Replace(settings, "team/plans", "team/other", 1), 0o644)
	s.r.A.Git("-C", theirs, "add", ".")
	s.r.A.Git("-C", theirs, "commit", "-q", "-m", "connect")
	sub := filepath.Join(s.code.Dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]string{unconnected: sprintguard.SettingsDetail, theirs: sprintguard.SettingsDetail, sub: ""} {
		for _, args := range []string{"new", "take 2026-07 T1"} {
			command := "cd '" + filepath.ToSlash(dir) + "' && agi run sprint " + args
			if got := s.bash(s.code.Dir, command); got != want {
				t.Errorf("%s: %q, want %q", command, got, want)
			}
		}
	}
}
