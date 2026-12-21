package planningguard

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMostRecentAction(t *testing.T) {
	user := func(cmd string) string {
		return `{"type":"user","message":{"role":"user","content":"<command-name>/` + cmd + `</command-name>"}}`
	}
	skill := func(name string) string {
		return `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Skill","input":{"skill":"` + name + `"}}]}}`
	}
	both := []string{"prd", "sprint"}
	for name, tc := range map[string]struct {
		lines   []string
		actions []string
		want    string
	}{
		"empty transcript":           {nil, both, ""},
		"no actions tracked":         {[]string{user("prd")}, nil, ""},
		"tracked command":            {[]string{user("prd")}, both, "prd"},
		"untracked command":          {[]string{user("brief")}, both, ""},
		"later tracked wins":         {[]string{user("prd"), user("sprint")}, both, "sprint"},
		"earlier tracked loses":      {[]string{user("sprint"), user("prd")}, both, "prd"},
		"untracked command ends it":  {[]string{user("prd"), user("brief")}, both, ""},
		"tracked after untracked":    {[]string{user("brief"), user("sprint")}, both, "sprint"},
		"only the tracked set":       {[]string{user("prd"), user("sprint")}, []string{"prd"}, ""},
		"model skill turns none on":  {[]string{skill("prd")}, both, ""},
		"skill of tracked action":    {[]string{user("brief"), skill("sprint")}, both, ""},
		"skill switches nothing":     {[]string{user("prd"), skill("sprint")}, both, "prd"},
		"helper skill changes none":  {[]string{user("prd"), skill("commit")}, both, "prd"},
		"untracked skill ignored":    {[]string{user("brief"), skill("prd")}, []string{"sprint"}, ""},
		"maintenance keeps action":   {[]string{user("sprint"), user("compact"), user("cost"), user("clear")}, both, "sprint"},
		"maintenance only":           {[]string{user("compact")}, both, ""},
		"untracked after compact":    {[]string{user("prd"), user("compact"), user("brief")}, both, ""},
		"first of several in a line": {[]string{`{"type":"user","message":{"role":"user","content":"<command-name>/prd</command-name> <command-name>/sprint</command-name>"}}`}, both, "prd"},
		"typed with message first":   {[]string{`{"type":"user","message":{"role":"user","content":"<command-message>sprint is running…</command-message>\n<command-name>/sprint</command-name>"}}`}, both, "sprint"},
		"tag in task notification":   {[]string{user("brief"), `{"type":"user","message":{"role":"user","content":"<task-notification><summary><command-name>/prd</command-name></summary></task-notification>"}}`}, both, ""},
		"notification cannot end":    {[]string{user("prd"), `{"type":"user","message":{"role":"user","content":"<task-notification><command-name>/brief</command-name></task-notification>"}}`}, both, "prd"},
		"tag in bash output":         {[]string{user("brief"), `{"type":"user","message":{"role":"user","content":"<bash-stdout><command-name>/sprint</command-name></bash-stdout>"}}`}, both, ""},
		"bash output cannot end":     {[]string{user("sprint"), `{"type":"user","message":{"role":"user","content":"<bash-stdout><command-name>/brief</command-name></bash-stdout>"}}`}, both, "sprint"},
		"tag in command arguments":   {[]string{`{"type":"user","message":{"role":"user","content":"<command-name>/brief</command-name><command-args><command-name>/prd</command-name></command-args>"}}`}, both, ""},
		"arguments cannot end":       {[]string{`{"type":"user","message":{"role":"user","content":"<command-name>/prd</command-name><command-args><command-name>/brief</command-name></command-args>"}}`}, both, "prd"},
		"maintenance args ignored":   {[]string{user("prd"), `{"type":"user","message":{"role":"user","content":"<command-name>/compact</command-name><command-args><command-name>/brief</command-name></command-args>"}}`}, both, "prd"},
		"tag after leading text":     {[]string{`{"type":"user","message":{"role":"user","content":"see <command-name>/prd</command-name>"}}`}, both, ""},
		"compact with args":          {[]string{user("prd"), `{"type":"user","message":{"role":"user","content":"<command-name>/compact</command-name><command-args>keep</command-args>"}}`}, both, "prd"},
		"meta line ignored":          {[]string{user("brief"), `{"type":"user","isMeta":true,"message":{"role":"user","content":"<command-name>/prd</command-name>"}}`}, both, ""},
		"compact summary ignored":    {[]string{user("prd"), `{"type":"user","isCompactSummary":true,"message":{"role":"user","content":"<command-name>/brief</command-name>"}}`}, both, "prd"},
		"assistant text not command": {[]string{`{"type":"assistant","message":{"content":"<command-name>/prd</command-name>"}}`}, both, ""},
		"user array content ignored": {[]string{`{"type":"user","message":{"content":[{"type":"text","text":"<command-name>/prd</command-name>"}]}}`}, both, ""},
		"non tool_use skill ignored": {[]string{`{"type":"assistant","message":{"content":[{"type":"text","name":"Skill","input":{"skill":"prd"}}]}}`}, both, ""},
		"non string skill ignored":   {[]string{`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Skill","input":{"skill":["prd"]}}]}}`}, both, ""},
		"non json lines skipped":     {[]string{"not json command-name Skill", user("prd"), "{bad command-name"}, both, "prd"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := MostRecentAction(strings.NewReader(strings.Join(tc.lines, "\n")), tc.actions...); got != tc.want {
				t.Errorf("MostRecentAction = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMostRecentActionAt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "t.jsonl")
	line := `{"type":"user","message":{"role":"user","content":"<command-name>/sprint</command-name>"}}`
	if err := os.WriteFile(path, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		path any
		want string
	}{
		"file":         {path, "sprint"},
		"missing file": {filepath.Join(dir, "missing.jsonl"), ""},
		"directory":    {dir, ""},
		"not a string": {42, ""},
		"empty path":   {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := MostRecentActionAt(tc.path, "prd", "sprint"); got != tc.want {
				t.Errorf("MostRecentActionAt = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMaintenanceCommands(t *testing.T) {
	got := MaintenanceCommands()
	if !slices.IsSorted(got) || len(got) != len(maintenance) || !slices.Contains(got, "compact") {
		t.Fatalf("MaintenanceCommands = %v", got)
	}
	got[0] = "prd"
	if maintenance["prd"] {
		t.Error("changing the returned list changed the maintenance commands")
	}
}
