package sprintguard

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/hooks/planningguard"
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
	want := "This session is running /sprint: x /sprint writes only the sprint page and roadmap in company.path (agent-config company show --json) and the PRD frontmatter in a product's prd_path (agent-config products list --json). To do other work, start a fresh session (/clear or a new session)."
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

func TestGitWritesOrRuns(t *testing.T) {
	for name, tc := range map[string]struct {
		sub  string
		rest []string
		want bool
	}{
		"output":             {"log", []string{"--output=x"}, true},
		"output separate":    {"diff", []string{"--output", "x"}, true},
		"output abbrev":      {"show", []string{"--outp=x"}, true},
		"grep -O":            {"grep", []string{"-Oless", "x"}, true},
		"grep cluster":       {"grep", []string{"-nOless", "x"}, true},
		"grep open files":    {"grep", []string{"--open-files-in-pager=less", "x"}, true},
		"grep plain":         {"grep", []string{"-n", "--only-matching", "x"}, false},
		"log oneline":        {"log", []string{"--oneline"}, false},
		"non grep uppercase": {"log", []string{"-O"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := gitWritesOrRuns(tc.sub, tc.rest); got != tc.want {
				t.Errorf("gitWritesOrRuns = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPushAllowed(t *testing.T) {
	for name, tc := range map[string]struct {
		rest []string
		want bool
	}{
		"no operand":     {nil, false},
		"only option":    {[]string{"-u"}, false},
		"origin":         {[]string{"origin"}, true},
		"origin branch":  {[]string{"-u", "origin", "main"}, true},
		"other remote":   {[]string{"upstream"}, false},
		"force refspec":  {[]string{"origin", "+main"}, false},
		"delete refspec": {[]string{"origin", ":main"}, false},
		"force option":   {[]string{"--force", "origin"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := pushAllowed(tc.rest); got != tc.want {
				t.Errorf("pushAllowed = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestAgentConfigForms: only the read-only forms and plain help calls pass. query, plan, hook,
// statusline and delegate do not, also with a --help the command would read as a value or operand.
func TestAgentConfigForms(t *testing.T) {
	for _, args := range [][]string{
		{"products", "list", "--json"}, {"prd", "check", "a.md"}, {"prd", "find", "PRD-1"},
		{"company", "show", "--json"}, {"sprint", "next"}, {"sprint", "tally", "--json"},
		{"--help"}, {"-h"}, {"install", "--help"},
	} {
		if got := agentConfig(args); got != "" {
			t.Errorf("%q: denied: %s", args, got)
		}
	}
	for _, args := range [][]string{
		nil, {"install"}, {"query", "SELECT 1"}, {"plan", "new", "feat", "x", "r"}, {"plan", "publish"},
		{"plan", "new", "feat", "x", "--", "--help"}, {"plan", "export", "--out", "--help"},
		{"query", "SELECT 1", "--project", "--help"}, {"--help", "plan", "publish"}, {"--version", "plan", "publish"},
		{"hook", "x", "--help"}, {"delegate", "edit", "x", "--", "--help"}, {"delegate", "--help"},
		{"install", "--", "--help"}, {"\x00var", "export", "--out", "--help"}, {"pla?", "export", "--out", "--help"},
	} {
		if got := agentConfig(args); got != CLIDetail {
			t.Errorf("%q: got %q, want CLIDetail", args, got)
		}
	}
}
