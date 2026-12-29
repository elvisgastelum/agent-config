package commandtext

import (
	"slices"
	"strings"
	"testing"
)

// checkCommands returns one problem for each bad command in text, a text of the owners.
func checkCommands(text string, owners []string) []string {
	var out []string
	for _, m := range Scan(text) {
		if _, p := m.Problem(owners); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func TestCheckCommands(t *testing.T) {
	planningOwner := []string{"planning"}
	for _, c := range []struct {
		text string
		want []string // the kind of each problem
	}{
		{"`agi run plan new feature x \"r\"` and `agi run query --plan <id> \"SELECT 1\"`", nil},
		{"`agi run`, `agi run <command>`, `agi`, `agi --help`, `agi run plan`, `agi run plan ...`", nil},
		{"`agi catalog --json`, `agi --json status`, `/usr/local/bin/agi run plan progress`, `agi.exe doctor`", nil},
		{"agi adds the tables, and the agent-config picker does agi's work", nil},
		{"Read `plan`, `sprint`, `company.remote` and `run make`; run the agi catalog", nil},
		{"agi run plan, then go on", nil},
		{"git clone x/agent-config && cd agent-config && make", nil},

		{"`agi nosuch`", []string{UnknownCommand}},
		{"`agent-config run nosuch`", []string{UnknownCommand}},
		{"`agi run catalog`", []string{UnknownCommand}},
		{"`agi run plan nosuch`", []string{UnknownCommand}},
		{"`agi run plan repo nosuch`", []string{UnknownCommand}},
		{"`agi run plan new|nosuch`", []string{UnknownCommand}},
		{`| agi run plan new\|nosuch |`, []string{UnknownCommand}},
		{"`agi run <plan|nosuch>`", []string{UnknownCommand}},
		{"`agi --json --project <main checkout root> run nosuch`", []string{UnknownCommand}},
		{"`agi run sprint next`", []string{ForeignCommand}},
		{"`agi plan new x`", []string{OldName}},
		{"`agent-config plan progress`", []string{OldName}},
		{"`model-ladder query \"x\"`", []string{OldName}},
		{"run agi plan new first", []string{OldName}},
		{`"/home/x/agi" plan progress`, []string{OldName}},
		{"```sh\ncd x && agi plan progress | head\n```", []string{OldName}},
		{"```\nplan import --plan x\n```", []string{OldName}},
		{"`query --plan x`, `hook planning-guard`", []string{OldName, OldName}},
		{"`delegate read`", []string{OldName, ForeignCommand}},
		{"`run sprint next`", []string{ForeignCommand}},
		{"`agi run plan new; agi plan new`", []string{OldName}},
	} {
		var got []string
		for _, p := range checkCommands(c.text, planningOwner) {
			kind, _, _ := strings.Cut(p, ":")
			got = append(got, kind)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("checkCommands(%q) = %v, want %v", c.text, checkCommands(c.text, planningOwner), c.want)
		}
	}
}

func TestScanPaths(t *testing.T) {
	for _, c := range []struct {
		text string
		want []string // the kind of each mention, then its paths
	}{
		{"`agi catalog --json`", []string{": catalog"}},
		{"`agi run plan`", []string{": run plan"}},
		{"`agi run plan <id>`", []string{": run plan"}},
		{"`agi run plan move x`", []string{": run plan move"}},
		{"`agi run plan <move|compact>`", []string{": run plan move, run plan compact"}},
		{"`agi run plan repo connect`", []string{": run plan repo connect"}},
		{"`agi run plan repo create`", []string{": run plan repo create"}},
		{"`agi run plan repo nosuch`", []string{": run plan repo", UnknownCommand + ": "}},
		{"`agi run plan new|nosuch`", []string{": run plan new", UnknownCommand + ": "}},
		{"`agi plan new`", []string{OldName + ": ", ": run plan new"}},
		{"`agi run nosuch`", []string{UnknownCommand + ": "}},
	} {
		var got []string
		for _, m := range Scan(c.text) {
			got = append(got, m.Kind+": "+strings.Join(m.Paths, ", "))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("Scan(%q) = %q, want %q", c.text, got, c.want)
		}
	}
}
