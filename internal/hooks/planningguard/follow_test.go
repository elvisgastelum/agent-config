package planningguard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mixedUser is a user line where the user typed /cmd.
func mixedUser(cmd string) string {
	return `{"type":"user","message":{"role":"user","content":"<command-name>/` + cmd + `</command-name>"}}`
}

// mixedSkill is an assistant line that calls the Skill tool for name.
func mixedSkill(name string) string {
	return `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Skill","input":{"skill":"` + name + `"}}]}}`
}

// mixedSummary is a compact summary line that retells /cmd.
func mixedSummary(cmd string) string {
	return `{"type":"user","isCompactSummary":true,"message":{"content":"Summary: <command-name>/` + cmd + `</command-name>"}}`
}

// mixedCases are transcripts that mix /planning with other actions: only a later /prd or
// /sprint the user typed ends planning; a prd or sprint Skill call the model makes, and every
// other command, keeps it on.
var mixedCases = map[string]struct {
	lines []string
	want  bool
}{
	"planning then prd":                  {[]string{mixedUser("planning"), mixedUser("prd")}, false},
	"prd then planning":                  {[]string{mixedUser("prd"), mixedUser("planning")}, true},
	"planning then sprint":               {[]string{mixedUser("planning"), mixedUser("sprint")}, false},
	"sprint then planning":               {[]string{mixedUser("sprint"), mixedUser("planning")}, true},
	"planning then continue":             {[]string{mixedUser("planning"), mixedUser("continue")}, true},
	"planning then brief":                {[]string{mixedUser("planning"), mixedUser("brief")}, true},
	"planning then compact":              {[]string{mixedUser("planning"), mixedUser("compact")}, true},
	"planning then helper skill":         {[]string{mixedUser("planning"), mixedSkill("commit")}, true},
	"planning then prd skill":            {[]string{mixedUser("planning"), mixedSkill("prd")}, true},
	"planning then sprint skill":         {[]string{mixedUser("planning"), mixedSkill("sprint")}, true},
	"planning skill then prd":            {[]string{mixedSkill("planning"), mixedUser("prd")}, false},
	"prd then planning skill":            {[]string{mixedUser("prd"), mixedSkill("planning")}, true},
	"planning prd continue":              {[]string{mixedUser("planning"), mixedUser("prd"), mixedUser("continue")}, false},
	"planning prd planning":              {[]string{mixedUser("planning"), mixedUser("prd"), mixedUser("planning")}, true},
	"prd alone":                          {[]string{mixedUser("prd")}, false},
	"prd-like command keeps planning":    {[]string{mixedUser("planning"), mixedUser("prd-x")}, true},
	"compact summary retelling of prd":   {[]string{mixedUser("planning"), `{"type":"user","isCompactSummary":true,"message":{"content":"<command-name>/prd</command-name>"}}`}, true},
	"meta line retelling of prd":         {[]string{mixedUser("planning"), `{"type":"user","isMeta":true,"message":{"content":"<command-name>/prd</command-name>"}}`}, true},
	"summary after prd retells planning": {[]string{mixedUser("planning"), mixedUser("prd"), mixedSummary("planning")}, false},
	"summary after sprint retells it":    {[]string{mixedUser("sprint"), mixedSummary("planning")}, false},
	"summary only starts planning":       {[]string{mixedSummary("planning")}, true},
	"summary planning then continue":     {[]string{mixedSummary("planning"), mixedUser("continue")}, true},
	"summary planning then prd":          {[]string{mixedSummary("planning"), mixedUser("prd")}, false},
	"summary never ends planning":        {[]string{`{"type":"user","isCompactSummary":true,"message":{"content":"<command-name>/planning</command-name> <command-name>/prd</command-name>"}}`}, true},
	"prd then planning in one line":      {[]string{`{"type":"user","message":{"content":"<command-name>/prd</command-name> <command-name>/planning</command-name>"}}`}, true},
	"planning then prd in one line":      {[]string{`{"type":"user","message":{"content":"<command-name>/planning</command-name> <command-name>/prd</command-name>"}}`}, true},
	"typed prd with message envelope":    {[]string{mixedUser("planning"), `{"type":"user","message":{"content":"<command-message>prd is running</command-message>\n<command-name>/prd</command-name>\n<command-args></command-args>"}}`}, false},
	"prd tag in a task notification":     {[]string{mixedUser("planning"), `{"type":"user","message":{"content":"<task-notification><result><command-name>/prd</command-name><command-name>/x</command-name></result></task-notification>"}}`}, true},
	"prd tag in bash output":             {[]string{mixedUser("planning"), `{"type":"user","message":{"content":"<bash-stdout><command-name>/sprint</command-name></bash-stdout>"}}`}, true},
	"prd tag in command args":            {[]string{mixedUser("planning"), `{"type":"user","message":{"content":"<command-name>/continue</command-name>\n<command-args><command-name>/prd</command-name></command-args>"}}`}, true},
	"skills in one line":                 {[]string{`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Skill","input":{"skill":"planning"}},{"type":"tool_use","name":"Skill","input":{"skill":"sprint"}}]}}`}, true},
	"skills reversed in one line":        {[]string{`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Skill","input":{"skill":"sprint"}},{"type":"tool_use","name":"Skill","input":{"skill":"planning"}}]}}`}, true},
}

func TestPlanningFollowsMostRecentAction(t *testing.T) {
	for name, tc := range mixedCases {
		text := strings.Join(tc.lines, "\n") + "\n"
		if got := PlanningActive(strings.NewReader(text)); got != tc.want {
			t.Errorf("%s: PlanningActive = %v, want %v", name, got, tc.want)
		}
	}
}

// TestDecideFollowsMostRecentAction runs the hook decision over transcript files: a call
// planning would deny passes once /prd or /sprint comes later, and is denied again otherwise.
func TestDecideFollowsMostRecentAction(t *testing.T) {
	dir := t.TempDir()
	for name, tc := range mixedCases {
		path := filepath.Join(dir, strings.ReplaceAll(name, " ", "_")+".jsonl")
		if err := os.WriteFile(path, []byte(strings.Join(tc.lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		input := map[string]any{"transcript_path": path}
		_, deny := New(Host{}).Decide(input, []Rule{denyAll})
		if deny != tc.want {
			t.Errorf("%s: Decide denied = %v, want %v", name, deny, tc.want)
		}
	}
}

// TestPRDGuardStillTracks: where planning hands over to /prd or /sprint, that guard is the most
// recent action, so its own rules apply; where planning comes last, neither is.
func TestPRDGuardStillTracks(t *testing.T) {
	for name, tc := range map[string]struct {
		lines []string
		want  string
	}{
		"planning then prd":    {[]string{mixedUser("planning"), mixedUser("prd")}, "prd"},
		"prd then planning":    {[]string{mixedUser("prd"), mixedUser("planning")}, ""},
		"planning then sprint": {[]string{mixedUser("planning"), mixedUser("sprint")}, "sprint"},
	} {
		text := strings.Join(tc.lines, "\n") + "\n"
		if got := MostRecentAction(strings.NewReader(text), "prd", "sprint"); got != tc.want {
			t.Errorf("%s: MostRecentAction = %q, want %q", name, got, tc.want)
		}
	}
}

// TestPRDSprintGuardsDuringPlanning pins the ACG-72 decision: during an active /planning, a prd
// or sprint Skill call the model makes is ignored by prd-guard and sprint-guard, and
// planning-guard stays on. Only a /prd or /sprint the user typed turns its guard on, and that
// ends /planning, so planning-guard turns off. prd-guard and sprint-guard each ask
// MostRecentAction about their own action alone, as the cases do here.
func TestPRDSprintGuardsDuringPlanning(t *testing.T) {
	for name, tc := range map[string]struct {
		lines    []string
		planning bool
		prd      bool
		sprint   bool
	}{
		"prd skill during planning":         {[]string{mixedUser("planning"), mixedSkill("prd")}, true, false, false},
		"sprint skill during planning":      {[]string{mixedUser("planning"), mixedSkill("sprint")}, true, false, false},
		"both skills during planning":       {[]string{mixedUser("planning"), mixedSkill("prd"), mixedSkill("sprint")}, true, false, false},
		"typed prd during planning":         {[]string{mixedUser("planning"), mixedUser("prd")}, false, true, false},
		"typed sprint during planning":      {[]string{mixedUser("planning"), mixedUser("sprint")}, false, false, true},
		"prd skill then typed sprint":       {[]string{mixedUser("planning"), mixedSkill("prd"), mixedUser("sprint")}, false, false, true},
		"typed prd then sprint skill":       {[]string{mixedUser("planning"), mixedUser("prd"), mixedSkill("sprint")}, false, true, false},
		"planning then prd tag in one line": {[]string{`{"type":"user","message":{"content":"<command-name>/planning</command-name> <command-name>/prd</command-name>"}}`}, true, false, false},
	} {
		text := strings.Join(tc.lines, "\n") + "\n"
		if got := PlanningActive(strings.NewReader(text)); got != tc.planning {
			t.Errorf("%s: PlanningActive = %v, want %v", name, got, tc.planning)
		}
		if got := MostRecentAction(strings.NewReader(text), "prd") == "prd"; got != tc.prd {
			t.Errorf("%s: prd-guard active = %v, want %v", name, got, tc.prd)
		}
		if got := MostRecentAction(strings.NewReader(text), "sprint") == "sprint"; got != tc.sprint {
			t.Errorf("%s: sprint-guard active = %v, want %v", name, got, tc.sprint)
		}
	}
}
