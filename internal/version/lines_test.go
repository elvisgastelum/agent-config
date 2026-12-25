package version

import (
	"slices"
	"testing"
)

func TestLines(t *testing.T) {
	if got := Lines(); !slices.Equal(got, []string{LineMain, LineGueyp}) {
		t.Fatalf("Lines() = %q", got)
	}
	for _, name := range Lines() {
		if !IsLine(name) {
			t.Errorf("IsLine(%q) = false", name)
		}
	}
}

// TestLinesTable checks what keeps two lines apart: unique names and version
// markers, and no branch that signs for two lines.
func TestLinesTable(t *testing.T) {
	channels := []string{ChannelStable, ChannelDevelopment, ChannelExperimental}
	names, markers, branches := map[string]bool{}, map[string]bool{}, map[string]string{}
	for _, l := range lines {
		if l.name == "" || names[l.name] {
			t.Errorf("line name %q is empty or repeated", l.name)
		}
		names[l.name] = true
		if markers[l.marker] || l.marker == "dev" || l.marker == "exp" || isNumeric(l.marker) {
			t.Errorf("%s: marker %q is repeated or reserved", l.name, l.marker)
		}
		markers[l.marker] = true
		if l.minSwitch != "" {
			if line, _, ok := Classify(l.minSwitch); !ok || line != l.name {
				t.Errorf("%s: minimum version %q is not a release of the line", l.name, l.minSwitch)
			}
		}
		if !slices.Contains(channels, l.installChannel) {
			t.Errorf("%s: unknown install channel %q", l.name, l.installChannel)
		}
		for _, s := range l.signers {
			if other, dup := branches[s.branch]; dup || s.branch == "" {
				t.Errorf("%s: signer branch %q is empty or also signs for %s", l.name, s.branch, other)
			}
			branches[s.branch] = l.name
			for _, c := range s.channels {
				if !slices.Contains(channels, c) {
					t.Errorf("%s: %s signs unknown channel %q", l.name, s.branch, c)
				}
			}
		}
		for _, c := range channels {
			if len(ChannelSignerBranches(l.name, c)) == 0 {
				t.Errorf("%s: no signer for channel %s", l.name, c)
			}
		}
	}
}

func TestMinSwitchVersion(t *testing.T) {
	for line, want := range map[string]string{LineMain: "0.33.0", LineGueyp: "0.35.0-gueyp.exp.1", "": "", "next": ""} {
		if got := MinSwitchVersion(line); got != want {
			t.Errorf("MinSwitchVersion(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestSignerBranches(t *testing.T) {
	for line, want := range map[string][]string{
		LineMain: {"main", "next"}, LineGueyp: {"gueyp"}, "": nil, "next": nil, "MAIN": nil,
	} {
		if got := SignerBranches(line); !slices.Equal(got, want) {
			t.Errorf("SignerBranches(%q) = %q, want %q", line, got, want)
		}
		if want == nil {
			if got := ChannelSignerBranches(line, ChannelStable); got != nil {
				t.Errorf("ChannelSignerBranches(%q, stable) = %q, want none", line, got)
			}
		}
	}
	if got := ChannelSignerBranches(LineMain, ChannelStable); !slices.Equal(got, []string{"main"}) {
		t.Errorf("main stable signers = %q, want main only", got)
	}
}

// TestNewLineNeedsOnlyATableEntry adds a line to the table and nothing else.
func TestNewLineNeedsOnlyATableEntry(t *testing.T) {
	old := lines
	t.Cleanup(func() { lines = old })
	lines = append(slices.Clone(old), lineSpec{
		name:           "acme",
		marker:         "acme",
		installChannel: ChannelDevelopment,
		signers:        []lineSigner{{"acme", []string{ChannelStable, ChannelDevelopment, ChannelExperimental}}},
	})
	if !IsLine("acme") || !slices.Contains(Lines(), "acme") {
		t.Fatal("acme is not a line")
	}
	for v, want := range map[string]string{
		"1.2.3-acme.4":     ChannelStable,
		"1.2.3-acme.dev.4": ChannelDevelopment,
		"1.2.3-acme.exp.4": ChannelExperimental,
	} {
		if line, ch, ok := Classify(v); !ok || line != "acme" || ch != want {
			t.Errorf("Classify(%q) = %q, %q, %v", v, line, ch, ok)
		}
	}
	if got := SignerBranches("acme"); !slices.Equal(got, []string{"acme"}) {
		t.Errorf("SignerBranches = %q", got)
	}
	want := "curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/acme/install.sh | sh -s -- --channel development"
	if got := InstallCommandFor("acme"); got != want {
		t.Errorf("InstallCommandFor = %q, want %q", got, want)
	}
}
