package prdguard

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/hooks/planningguard"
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
