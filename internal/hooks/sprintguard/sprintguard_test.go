package sprintguard

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/hooks/planningguard"
	"github.com/elvisgastelum/agent-config/internal/paths"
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
			if got := SprintActive(strings.NewReader(strings.Join(tc.lines, "\n"))); got != tc.want {
				t.Errorf("SprintActive = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBlockMessage(t *testing.T) {
	want := "This session is running /sprint: x /sprint writes only the sprint page and roadmap in company.path (agent-config run company show --json) and the PRD frontmatter in a product's prd_path (agent-config run products list --json). To do other work, start a fresh session (/clear or a new session)."
	if got := BlockMessage("x"); got != want {
		t.Errorf("BlockMessage = %q", got)
	}
}

func TestCompanyFile(t *testing.T) {
	for rel, want := range map[string]bool{
		"roadmap.md":            true,
		"ROADMAP.md":            true,
		"sprint-2026-07.md":     true,
		"Sprint-Pilot.md":       true,
		"sprint-.md":            false,
		"sprint.md":             false,
		"notes.md":              false,
		"sub/sprint-2026-07.md": false,
		"sprint-2026-07.txt":    false,
	} {
		t.Run(rel, func(t *testing.T) {
			if got := companyFile(rel); got != want {
				t.Errorf("companyFile(%q) = %v, want %v", rel, got, want)
			}
		})
	}
}

// TestCLIDetailNamesGuide: the sentence a refused agent-config call gets names guide.
func TestCLIDetailNamesGuide(t *testing.T) {
	if !strings.Contains(CLIDetail, "guide") {
		t.Errorf("CLIDetail does not name guide: %q", CLIDetail)
	}
}

// TestAgentConfigForms: only the read-only forms and plain help calls pass. query, plan, hook,
// statusline and delegate do not, also with a --help the command would read as a value or operand.
func TestAgentConfigForms(t *testing.T) {
	for _, args := range [][]string{
		{"run", "products", "list", "--json"}, {"run", "company", "show", "--json"}, {"run", "sprint", "next"},
		{"products", "list", "--json"}, {"prd", "check", "a.md"}, {"prd", "find", "PRD-1"},
		{"company", "show", "--json"}, {"sprint", "next"}, {"sprint", "tally", "--json"},
		{"guide"}, {"guide", "run", "query"},
		{"--help"}, {"-h"}, {"install", "--help"},
	} {
		if !planningguard.CLIReads(args, item) {
			t.Errorf("%q: denied", args)
		}
	}
	for _, args := range [][]string{
		nil, {"install"}, {"query", "SELECT 1"}, {"plan", "new", "feat", "x", "r"}, {"plan", "publish"},
		{"plan", "new", "feat", "x", "--", "--help"}, {"plan", "export", "--out", "--help"},
		{"query", "SELECT 1", "--project", "--help"}, {"--help", "plan", "publish"}, {"--version", "plan", "publish"},
		{"hook", "x", "--help"}, {"delegate", "edit", "x", "--", "--help"}, {"delegate", "--help"},
		{"run", "products", "add", "x"}, {"run", "query", "SELECT 1"}, {"run", "plan", "progress"},
		{"catalog", "--json"}, {"status"}, {"run", "catalog"}, {"run", "--", "products", "list"},
		{"install", "--", "--help"}, {"pla?", "export", "--out", "--help"},
		{"guide", "--json"}, {"run", "guide"},
	} {
		if planningguard.CLIReads(args, item) {
			t.Errorf("%q: allowed", args)
		}
	}
}

// TestNoBareRepository: no path a /sprint run may write is a file of a bare repository, whose
// config git would run programs from.
func TestNoBareRepository(t *testing.T) {
	dir := t.TempDir()
	g := planningguard.New(Host{Environ: paths.FromOS().Environ, Getwd: func() (string, error) { return dir, nil }})
	for _, company := range []bool{true, false} {
		d := &dirs{loaded: true, list: []planningguard.Owner{{ID: "a", Dir: dir, Company: company}}}
		for _, name := range []string{"HEAD", "config", "x/HEAD", "x/head", "x/config", "x/objects/info/alternates", "x/refs/heads/main"} {
			if d.allowed(g, name, dir) {
				t.Errorf("company %v: %s: allowed", company, name)
			}
		}
		if !d.allowed(g, "sprint-1.md", dir) {
			t.Errorf("company %v: sprint-1.md: denied", company)
		}
	}
}

// TestGitUnderPlans: no git call runs inside .plans/, where /planning may have written a repository
// whose config runs programs, or in a folder that cannot be known; it runs in a PRD checkout outside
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
	d := &dirs{loaded: true, list: []planningguard.Owner{{ID: "alpha", Dir: prds}}}
	host := Host{Environ: paths.FromOS().Environ, Getwd: func() (string, error) { return repo, nil }}
	for command, want := range commands {
		g := planningguard.NewWithPolicy(host, planningguard.Policy{Allowed: d.allowed, Command: d.command})
		input := map[string]any{"cwd": repo, "tool_name": "Bash", "tool_input": map[string]any{"command": command}}
		if got := planningguard.ShellWriteRule(g, input); (got == planningguard.GitPlansDetail) != want || !want && got != "" {
			t.Errorf("%s: %q", command, got)
		}
	}
	g := planningguard.NewWithPolicy(host, planningguard.Policy{Allowed: d.allowed, Command: d.command})
	if got := d.git(g, []string{"status"}, ""); got != planningguard.GitPlansDetail {
		t.Errorf("git status in an unknown folder: %q", got)
	}
}
