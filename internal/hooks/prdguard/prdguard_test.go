package prdguard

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
			if got := PRDActive(strings.NewReader(strings.Join(tc.lines, "\n"))); got != tc.want {
				t.Errorf("PRDActive = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBlockMessage(t *testing.T) {
	want := "This session is running /prd: x /prd writes only the PRD files in a product's prd_path from products.json (agent-config products list --json). To do other work, start a fresh session (/clear or a new session)."
	if got := BlockMessage("x"); got != want {
		t.Errorf("BlockMessage = %q", got)
	}
}

// TestAgentConfigForms: only the read-only forms and plain help calls pass. query, plan, hook,
// statusline and delegate do not, also with a --help the command would read as a value or operand.
func TestAgentConfigForms(t *testing.T) {
	for _, args := range [][]string{
		{"products", "list", "--json"}, {"prd", "check", "a.md"}, {"prd", "find", "PRD-1"},
		{"--help"}, {"-h"}, {"install", "--help"},
	} {
		if !planningguard.CLIReads(args, planningguard.PRDReads) {
			t.Errorf("%q: denied", args)
		}
	}
	for _, args := range [][]string{
		nil, {"install"}, {"query", "SELECT 1"}, {"plan", "new", "feat", "x", "r"}, {"plan", "publish"},
		{"plan", "new", "feat", "x", "--", "--help"}, {"plan", "export", "--out", "--help"},
		{"query", "SELECT 1", "--project", "--help"}, {"--help", "plan", "publish"}, {"--version", "plan", "publish"},
		{"hook", "x", "--help"}, {"delegate", "edit", "x", "--", "--help"}, {"delegate", "--help"},
		{"install", "--", "--help"}, {"pla?", "export", "--out", "--help"},
	} {
		if planningguard.CLIReads(args, planningguard.PRDReads) {
			t.Errorf("%q: allowed", args)
		}
	}
}

// guardIn is a guard of a /prd run whose only PRD folder is prds, run from it.
func guardIn(prds string) *planningguard.Guard {
	d := &dirs{loaded: true, list: []planningguard.Owner{{ID: "alpha", Dir: prds}}}
	host := Host{Environ: paths.FromOS().Environ, Getwd: func() (string, error) { return prds, nil }}
	return planningguard.NewWithPolicy(host, planningguard.Policy{Allowed: d.allowed, Command: d.command})
}

// denied runs Rules over one tool call made in dir.
func denied(dir, tool string, toolInput map[string]any) bool {
	input := map[string]any{"cwd": dir, "tool_name": tool, "tool_input": toolInput}
	g := guardIn(dir)
	return slices.ContainsFunc(Rules, func(r planningguard.Rule) bool { return r(g, input) != "" })
}

// TestNoBareRepository: no tool can write a file of a bare repository, whose config git would
// run programs from; the .md files next to it still pass.
func TestNoBareRepository(t *testing.T) {
	prds := t.TempDir()
	if err := os.WriteFile(filepath.Join(prds, "a.md"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(prds, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	fileCall := func(tool, name string) map[string]any {
		field := "file_path"
		if tool == "NotebookEdit" {
			field = "notebook_path"
		}
		return map[string]any{field: filepath.Join(prds, name)}
	}
	for _, name := range []string{"HEAD", "x/HEAD", "x/head", "x/config", "x/CONFIG", "x/objects", "x/refs",
		"x/objects/info/alternates", "x/refs/heads/main", "x/commondir", "x/config.md/HEAD", "x/.md/config", "x/HEAD.md."} {
		for _, tool := range planningguard.FileWriteTools {
			if !denied(prds, tool, fileCall(tool, name)) {
				t.Errorf("%s %s: allowed", tool, name)
			}
		}
		for _, command := range []string{"echo x > ", "echo x >> ", "cp a.md ", "cp -r a.md ", "mv a.md ", "touch ", "mkdir ", "mkdir -p ", "echo x | tee "} {
			if !denied(prds, "Bash", map[string]any{"command": command + name}) {
				t.Errorf("%s%s: allowed", command, name)
			}
		}
	}
	for _, name := range []string{"a.md", "x/b.md", "new/b.md", "README.MD"} {
		for _, tool := range planningguard.FileWriteTools {
			if denied(prds, tool, fileCall(tool, name)) {
				t.Errorf("%s %s: denied", tool, name)
			}
		}
		for _, command := range []string{"echo x > ", "cp a.md ", "mv a.md ", "touch ", "rm "} {
			if denied(prds, "Bash", map[string]any{"command": command + name}) {
				t.Errorf("%s%s: denied", command, name)
			}
		}
	}
}

// TestMarkdownLinks: both the name of a symlink and the file it leads to must be .md files.
func TestMarkdownLinks(t *testing.T) {
	prds := t.TempDir()
	for _, name := range []string{"a.md", "config"} {
		if err := os.WriteFile(filepath.Join(prds, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{"HEAD": "a.md", "b.md": "config"} {
		if err := os.Symlink(to, filepath.Join(prds, link)); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
	}
	for _, command := range []string{"mv a.md HEAD", "echo x > HEAD", "echo x > b.md"} {
		if !denied(prds, "Bash", map[string]any{"command": command}) {
			t.Errorf("%s: allowed", command)
		}
	}
}
