package plansettings

import (
	"strings"
	"testing"
)

func TestModes(t *testing.T) {
	want := map[string]Tracking{"solo": "local", "shared": "git", "plan-repo": "plan-repo", "kaneo": "kaneo"}
	var names []string
	for _, m := range Modes() {
		names = append(names, m.Name)
		if m.Tracking != want[m.Name] || m.Hint == "" {
			t.Errorf("mode %+v, want the tracking %q and a hint", m, want[m.Name])
		}
		// The plan screen has the name hub already.
		if strings.Contains(m.Name+m.Hint, "hub") {
			t.Errorf("mode %+v is called hub", m)
		}
		if got, ok := ModeNamed(m.Name); !ok || got != m {
			t.Errorf("ModeNamed(%q) = %+v, %v", m.Name, got, ok)
		}
		if got, ok := ModeOf(m.Tracking); !ok || got != m {
			t.Errorf("ModeOf(%q) = %+v, %v", m.Tracking, got, ok)
		}
		// What a mode saves can be read back.
		if _, err := ParseLayer(ScopeTeam, []byte(`{"tracking": "`+string(m.Tracking)+`"}`)); err != nil {
			t.Error(err)
		}
	}
	if got := strings.Join(names, " "); got != "solo shared plan-repo kaneo" {
		t.Errorf("modes in the order %q", got)
	}
	if m, ok := ModeOf(""); !ok || m.Name != "solo" {
		t.Errorf("no tracking is %+v, %v; want solo", m, ok)
	}
	for _, unknown := range []string{"team", "Local", "hub"} {
		if _, ok := ModeOf(Tracking(unknown)); ok {
			t.Errorf("ModeOf(%q) found a mode", unknown)
		}
		if _, ok := ModeNamed(unknown); ok {
			t.Errorf("ModeNamed(%q) found a mode", unknown)
		}
	}
	Modes()[0].Name = "changed"
	if Modes()[0].Name != "solo" {
		t.Error("Modes shares its slice")
	}
}
