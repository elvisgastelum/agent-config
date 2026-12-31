package prdguard_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/hooks/planningguard"
	"github.com/elvisgastelum/agent-config/internal/hooks/prdguard"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// TestMaintenanceDocumented keeps the list in docs/prd-guard.md equal to the code's.
func TestMaintenanceDocumented(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "prd-guard.md"))
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile("(?m)^- Built-in maintenance commands.*$").Find(doc)
	var got []string
	for _, m := range regexp.MustCompile("`/([^`]+)`").FindAllSubmatch(line, -1) {
		if string(m[1]) != "prd" {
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

func TestPRDActive(t *testing.T) {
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
		"none":                     {nil, false},
		"prd only":                 {[]string{user("prd")}, true},
		"prd then brief":           {[]string{user("prd"), user("brief")}, false},
		"brief then prd":           {[]string{user("brief"), user("prd")}, true},
		"assistant skill prd":      {[]string{skill("prd")}, false},
		"prd then helper skill":    {[]string{user("prd"), skill("commit")}, true},
		"brief then skill prd":     {[]string{user("brief"), skill("prd")}, false},
		"non json lines skipped":   {[]string{"not json command-name Skill", user("prd"), "{bad command-name"}, true},
		"meta skill expansion":     {[]string{user("brief"), `{"type":"user","isMeta":true,"message":{"role":"user","content":"<command-name>/prd</command-name>"}}`}, false},
		"other command only":       {[]string{user("brief")}, false},
		"prd then compact":         {[]string{user("prd"), user("compact")}, true},
		"prd then maintenance":     {[]string{user("prd"), user("cost"), user("model"), user("status"), user("help"), user("context"), user("clear")}, true},
		"compact then brief":       {[]string{user("prd"), user("compact"), user("brief")}, false},
		"brief then compact":       {[]string{user("brief"), user("compact")}, false},
		"compact only":             {[]string{user("compact")}, false},
		"compact with args":        {[]string{user("prd"), `{"type":"user","message":{"role":"user","content":"<command-name>/compact</command-name><command-args>keep prd</command-args>"}}`}, true},
		"compact summary ignored":  {[]string{user("prd"), user("compact"), `{"type":"user","isCompactSummary":true,"message":{"role":"user","content":"<command-name>/brief</command-name>"}}`}, true},
		"prd then exit and rewind": {[]string{user("prd"), user("rewind"), user("exit")}, true},
		"assistant text mentions":  {[]string{`{"type":"assistant","message":{"content":"<command-name>/prd</command-name>"}}`}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := prdguard.PRDActive(strings.NewReader(strings.Join(tc.lines, "\n"))); got != tc.want {
				t.Errorf("PRDActive = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBlockMessage(t *testing.T) {
	want := "This session is running /prd: x /prd writes only the PRDs of the plan repo, in the prd_path of a product (agent-config run products list --json). To do other work, start a fresh session (/clear or a new session)."
	if got := prdguard.BlockMessage("x"); got != want {
		t.Errorf("BlockMessage = %q", got)
	}
}

// TestCLIDetailNamesGuide: the sentence a refused agent-config call gets names guide.
func TestCLIDetailNamesGuide(t *testing.T) {
	if !strings.Contains(prdguard.CLIDetail, "guide") {
		t.Errorf("CLIDetail does not name guide: %q", prdguard.CLIDetail)
	}
}

// TestAgentConfigForms: only the read-only forms and plain help calls pass. query, plan, hook,
// statusline and delegate do not, also with a --help the command would read as a value or operand.
func TestAgentConfigForms(t *testing.T) {
	for _, args := range [][]string{
		{"run", "products", "list", "--json"}, {"run", "prd", "check", "a.md"},
		{"products", "list", "--json"}, {"prd", "check", "a.md"}, {"prd", "find", "PRD-1"},
		{"run", "find", "RAG-7K2MX"}, {"run", "find", "RAG-7K2MX", "--json"},
		{"guide"}, {"guide", "run", "query"}, {"guide", "list"}, {"guide", "planning"},
		{"--help"}, {"-h"}, {"install", "--help"},
	} {
		if !planningguard.CLIReads(args, prdguard.Item) {
			t.Errorf("%q: denied", args)
		}
	}
	for _, args := range [][]string{
		nil, {"install"}, {"query", "SELECT 1"}, {"plan", "new", "feat", "x", "r"}, {"plan", "publish"},
		{"plan", "new", "feat", "x", "--", "--help"}, {"plan", "export", "--out", "--help"},
		{"query", "SELECT 1", "--project", "--help"}, {"--help", "plan", "publish"}, {"--version", "plan", "publish"},
		{"hook", "x", "--help"}, {"delegate", "edit", "x", "--", "--help"}, {"delegate", "--help"},
		{"run", "products", "add", "x"}, {"run", "query", "SELECT 1"}, {"run", "plan", "progress"},
		{"run", "find", "RAG-7K2MX", "--project", "/x"}, {"catalog", "--json"}, {"status"}, {"run", "catalog"}, {"run", "--", "products", "list"}, {"run", "company", "show"}, {"run", "sprint", "next"},
		{"install", "--", "--help"}, {"pla?", "export", "--out", "--help"},
		{"guide", "--json"}, {"guide", "--serve"}, {"guide", "--epub"}, {"guide", "--epub=x.epub"}, {"run", "guide"},
	} {
		if planningguard.CLIReads(args, prdguard.Item) {
			t.Errorf("%q: allowed", args)
		}
	}
}

// TestPageWritingForms: only prd new and prd remove, without options, write a page.
func TestPageWritingForms(t *testing.T) {
	for _, args := range [][]string{
		{"run", "prd", "new", "web", "pay"}, {"run", "prd", "new", "web", "pay", "A title"}, {"run", "prd", "remove", "PRD-WEB-001"},
	} {
		if !planningguard.CLIWritesPages(args, prdguard.Item) {
			t.Errorf("%q: denied", args)
		}
	}
	for _, args := range [][]string{
		{"run", "prd", "new", "--x"}, {"run", "products", "add", "x"}, {"run", "plan", "new"}, {"run", "prd", "id", "web"},
	} {
		if planningguard.CLIWritesPages(args, prdguard.Item) {
			t.Errorf("%q: allowed", args)
		}
	}
}

// sandbox is a code repo connected to the plan repo, whose product app has the pages a.md and b.md.
type sandbox struct {
	r    *planrepotest.Repo
	code *planrepotest.Code
	prds string
	host prdguard.Host
}

func newSandbox(t *testing.T) sandbox {
	t.Helper()
	r := planrepotest.New(t)
	code := r.A.Connect(r)
	prds := filepath.Join(code.Clone.Root, planrepo.PRDsDir, "app")
	for _, name := range []string{"a.md", "b.md"} {
		planrepotest.WriteText(t, filepath.Join(prds, name), "x\n", 0o644)
	}
	host := prdguard.Host{Environ: paths.FromOS().Environ, Getwd: os.Getwd, DataDir: func() string { return code.DataDir }}
	return sandbox{r, code, prds, host}
}

// detail runs Rules over one tool call made in cwd and returns the detail it is denied with, "" when it passes.
func (s sandbox) detail(cwd, tool string, toolInput map[string]any) string {
	input := map[string]any{"cwd": cwd, "tool_name": tool, "tool_input": toolInput}
	g := planningguard.NewWithPolicy(s.host, prdguard.Policy())
	for _, rule := range prdguard.Rules {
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

// TestFileWrites: file tools write only a page that exists, directly in the folder of a product.
func TestFileWrites(t *testing.T) {
	s := newSandbox(t)
	root, dir := s.code.Clone.Root, s.code.Dir
	for _, name := range []string{"prds/app/x/c.md", "prds/app/.hidden.md", "prds/app/notes.txt", "prds/app/HEAD",
		"prds/other/a.md", "plans/12-2026/shop/tickets/T1.md", "sprints/roadmap.md"} {
		planrepotest.WriteText(t, filepath.Join(root, filepath.FromSlash(name)), "x\n", 0o644)
	}
	planrepotest.WriteText(t, filepath.Join(dir, "a.md"), "x\n", 0o644)
	prd := func(name string) string { return filepath.Join(s.prds, filepath.FromSlash(name)) }
	in := func(name string) string { return filepath.Join(root, filepath.FromSlash(name)) }
	for _, tool := range planningguard.FileWriteTools {
		for path, want := range map[string]string{
			prd("a.md"):                                   "",
			prd("new.md"):                                 prdguard.NewPageDetail,
			prd("x/c.md"):                                 prdguard.FileWriteDetail,
			prd(".hidden.md"):                             prdguard.FileWriteDetail,
			prd("notes.txt"):                              prdguard.FileWriteDetail,
			prd("HEAD"):                                   prdguard.FileWriteDetail,
			prd(".git/config"):                            prdguard.FileWriteDetail,
			in("prds/other/a.md"):                         prdguard.FileWriteDetail,
			in("plan-repo.json"):                          prdguard.FileWriteDetail,
			in("plans/12-2026/shop/tickets/T1.md"):        prdguard.FileWriteDetail,
			in("sprints/roadmap.md"):                      prdguard.FileWriteDetail,
			in(".git/config"):                             prdguard.FileWriteDetail,
			filepath.Join(dir, "a.md"):                    prdguard.FileWriteDetail,
			filepath.Join(dir, ".plans", "x.md"):          prdguard.FileWriteDetail,
			filepath.Join(dir, ".plans", "settings.json"): prdguard.SettingsDetail,
		} {
			if got := s.write(dir, tool, path); got != want {
				t.Errorf("%s %s: %q, want %q", tool, path, got, want)
			}
		}
	}
}

// TestLinks: a link is judged by where it leads, and both names must be .md files.
func TestLinks(t *testing.T) {
	s := newSandbox(t)
	dir := s.code.Dir
	outside := filepath.Join(dir, "outside.md")
	planrepotest.WriteText(t, outside, "x\n", 0o644)
	planrepotest.WriteText(t, filepath.Join(s.prds, "config"), "x\n", 0o644)
	for link, to := range map[string]string{
		filepath.Join(dir, "in.md"):     filepath.Join(s.prds, "a.md"),
		filepath.Join(dir, "in"):        filepath.Join(s.prds, "a.md"),
		filepath.Join(s.prds, "out.md"): outside,
		filepath.Join(s.prds, "cfg.md"): filepath.Join(s.prds, "config"),
	} {
		if err := os.Symlink(to, link); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
	}
	for path, allowed := range map[string]bool{
		filepath.Join(dir, "in.md"):     true, // leads to a page
		filepath.Join(dir, "in"):        false,
		filepath.Join(s.prds, "out.md"): false,
		filepath.Join(s.prds, "cfg.md"): false,
	} {
		if got := s.write(dir, "Write", path); (got == "") != allowed {
			t.Errorf("%s: %q, allowed want %v", path, got, allowed)
		}
	}
}

// TestShellWritesNothing: no shell command writes a page, or anything else.
func TestShellWritesNothing(t *testing.T) {
	s := newSandbox(t)
	page := filepath.ToSlash(filepath.Join(s.prds, "a.md"))
	added := filepath.ToSlash(filepath.Join(s.prds, "new.md"))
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
		"add prds/app/a.md": false, "commit -m x": false, "push": false, "push origin": false, "pull": false,
	} {
		if got := s.bash(s.code.Dir, git+command); (got == "") != allowed {
			t.Errorf("git %s: %q, allowed want %v", command, got, allowed)
		}
	}
}

// TestCommittedPlanRepo: a run works only on the plan repo that the last commit of a connected repository names.
func TestCommittedPlanRepo(t *testing.T) {
	s := newSandbox(t)
	page := filepath.Join(s.prds, "a.md")
	if got := s.write(s.r.A.Dir, "Write", page); got != prdguard.FileWriteDetail {
		t.Errorf("write from a repository that is not connected: %q", got)
	}
	if got := s.write(s.code.Dir, "Write", page); got != "" {
		t.Fatalf("write from the connected repository: %q", got)
	}
	if got := s.bash(s.code.Dir, "agi run prd new app pay"); got != "" {
		t.Fatalf("prd new in the connected repository: %q", got)
	}

	settings := filepath.Join(s.code.Dir, ".plans", "settings.json")
	committed := planrepotest.ReadText(t, settings)
	planrepotest.WriteText(t, settings, strings.Replace(committed, "team/plans", "team/other", 1), 0o644)
	other, err := planrepo.Find(s.code.DataDir, s.code.Dir)
	if err != nil {
		t.Fatal(err)
	}
	theirs := filepath.Join(other.Root, planrepo.PRDsDir, "app", "a.md")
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
	if got := s.bash(s.code.Dir, "agi run prd new app pay"); got != prdguard.SettingsDetail {
		t.Errorf("prd new with an uncommitted plan repo: %q", got)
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
	host := prdguard.Host{Environ: paths.FromOS().Environ, Getwd: func() (string, error) { return repo, nil }}
	for command, want := range commands {
		g := planningguard.NewWithPolicy(host, prdguard.Policy())
		input := map[string]any{"cwd": repo, "tool_name": "Bash", "tool_input": map[string]any{"command": command}}
		if got := planningguard.ShellWriteRule(g, input); (got == planningguard.GitPlansDetail) != want || !want && got != "" {
			t.Errorf("%s: %q", command, got)
		}
	}
	g := planningguard.NewWithPolicy(host, prdguard.Policy())
	if got := prdguard.Command(g, planningguard.Call{Word: "git", Args: []string{"status"}}); got != planningguard.GitPlansDetail {
		t.Errorf("git status in an unknown folder: %q", got)
	}
}

// TestPageWritingAfterCd: a cd does not take prd new or prd remove to the plan repo of another repository.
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
	for dir, want := range map[string]string{unconnected: prdguard.SettingsDetail, theirs: prdguard.SettingsDetail, sub: ""} {
		for _, args := range []string{"new app pay", "remove PRD-APP-001"} {
			command := "cd '" + filepath.ToSlash(dir) + "' && agi run prd " + args
			if got := s.bash(s.code.Dir, command); got != want {
				t.Errorf("%s: %q, want %q", command, got, want)
			}
		}
	}
}
