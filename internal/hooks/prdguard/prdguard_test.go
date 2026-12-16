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
