package prdguard

import (
	"strings"
	"testing"
)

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
		"none":                    {nil, false},
		"prd only":                {[]string{user("prd")}, true},
		"prd then brief":          {[]string{user("prd"), user("brief")}, false},
		"brief then prd":          {[]string{user("brief"), user("prd")}, true},
		"assistant skill prd":     {[]string{skill("prd")}, true},
		"prd then helper skill":   {[]string{user("prd"), skill("commit")}, true},
		"brief then skill prd":    {[]string{user("brief"), skill("prd")}, true},
		"non json lines skipped":  {[]string{"not json command-name Skill", user("prd"), "{bad command-name"}, true},
		"meta skill expansion":    {[]string{user("brief"), `{"type":"user","isMeta":true,"message":{"role":"user","content":"<command-name>/prd</command-name>"}}`}, false},
		"other command only":      {[]string{user("brief")}, false},
		"assistant text mentions": {[]string{`{"type":"assistant","message":{"content":"<command-name>/prd</command-name>"}}`}, false},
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
