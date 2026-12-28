package cli

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/items/design"
)

func TestCheckParseArgs(t *testing.T) {
	unknown := func(o string) string {
		return "Unknown option '" + o + "'. To specify a positional argument starting with a '-', place it at the end of the command after '--', as in '-- \"" + o + "\""
	}
	ambiguous := "Option '--model' argument is ambiguous.\nDid you forget to specify the option argument for '--model'?\nTo specify an option argument starting with a dash use '--model=-XYZ'."
	cases := []struct {
		args  []string
		pos   []string
		wants string
	}{
		{[]string{"--model", "-x"}, nil, ambiguous},
		{[]string{"--model", "-"}, nil, ""},
		{[]string{"--json=1"}, nil, "Option '--json' does not take an argument"},
		{[]string{"-yx"}, nil, unknown("-x")},
		{[]string{"--tier"}, nil, "Option '--tier <value>' argument missing"},
		{[]string{"-y=1"}, nil, unknown("-=")},
		{[]string{"--model", "--json"}, nil, ambiguous},
		{[]string{"-yv"}, nil, ""},
		{[]string{"--", "--bogus"}, []string{"--bogus"}, ""},
		{[]string{"--=x"}, nil, unknown("--=x")},
		{[]string{"-é"}, nil, unknown("-é")},
		{[]string{"-yé"}, nil, unknown("-é")},
		{[]string{"---x"}, nil, unknown("---x")},
		{[]string{"-"}, []string{"-"}, ""},
		{[]string{"--no-json"}, nil, unknown("--no-json")},
		{[]string{"install", "--bogus"}, nil, unknown("--bogus")},
		{[]string{"delegate", "read", "--yes", "task"}, []string{"delegate", "read", "task"}, ""},
		{[]string{"--model=-x", "install"}, []string{"install"}, ""},
	}
	for _, c := range cases {
		pos, err := checkParseArgs(c.args)
		if c.wants == "" {
			if err != nil {
				t.Errorf("%q: unexpected error %v", c.args, err)
			} else if !slices.Equal(pos, c.pos) {
				t.Errorf("%q: positionals %q, want %q", c.args, pos, c.pos)
			}
			continue
		}
		if err == nil {
			t.Errorf("%q: want error %q", c.args, c.wants)
			continue
		}
		if want := c.wants + "\n" + parseArgsHint; err.Error() != want {
			t.Errorf("%q: error %q, want %q", c.args, err.Error(), want)
		}
		if ExitCode(err) != ExitUsage {
			t.Errorf("%q: exit code %d, want %d", c.args, ExitCode(err), ExitUsage)
		}
		if !strings.HasSuffix(err.Error(), "\n"+parseArgsHint) {
			t.Errorf("%q: missing hint", c.args)
		}
	}
}

// jsonText is s as it reads inside a JSON string.
func jsonText(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}

func designOther(t *testing.T, home string) any {
	t.Helper()
	for _, e := range savedCatalog(t, home) {
		if e["item"] == "design-source-of-truth" {
			settings, _ := e["settings"].(map[string]any)
			return settings["other"]
		}
	}
	t.Fatal("design-source-of-truth not saved")
	return nil
}

func installDesign(t *testing.T, flag ...string) (home, out, errs string) {
	t.Helper()
	home = sandbox(t)
	args := append([]string{"install", "design-source-of-truth", "--runtime", "claude"}, flag...)
	out, errs = runWant(t, 0, append(args, "--yes", "--json")...)
	return home, out, errs
}

func TestDeprecatedFigmaFlagWarnsAndApplies(t *testing.T) {
	const warn = "warning: --figma-other is deprecated and will be removed in v0.36.0; use --design-other\n"
	dHome, dOut, dErrs := installDesign(t, "--design-other", "suggested")
	// stdout is JSON, where a Windows path has its backslashes doubled.
	norm := func(s, home string) string {
		return strings.NewReplacer(jsonText(home), "<HOME>", home, "<HOME>").Replace(s)
	}
	wantCatalog, _ := json.Marshal(savedCatalog(t, dHome))
	for _, flag := range [][]string{{"--figma-other", "suggested"}, {"--figma-other=suggested"}} {
		home, out, errs := installDesign(t, flag...)
		if n := strings.Count(errs, warn); n != 1 {
			t.Errorf("%v: warning count %d, want 1\n%s", flag, n, errs)
		}
		if want := norm(warn+dErrs, dHome); norm(errs, home) != want {
			t.Errorf("%v: stderr %q, want %q", flag, norm(errs, home), want)
		}
		if norm(out, home) != norm(dOut, dHome) {
			t.Errorf("%v: stdout differs from --design-other run\n%s\nvs\n%s", flag, out, dOut)
		}
		gotCatalog, _ := json.Marshal(savedCatalog(t, home))
		if string(gotCatalog) != string(wantCatalog) {
			t.Errorf("%v: catalog %s, want %s", flag, gotCatalog, wantCatalog)
		}
		if !parsePlan(t, out).Applied {
			t.Errorf("%v: not applied", flag)
		}
		if got := designOther(t, home); got != "suggested" {
			t.Errorf("%v: other = %v, want suggested", flag, got)
		}
	}
}

func TestDeprecatedFigmaFlagsWarnOncePerFlag(t *testing.T) {
	_, _, errs := installDesign(t, "--figma-other", "suggested", "--figma-frontend", "off")
	for _, f := range []string{"other", "frontend"} {
		if n := strings.Count(errs, "warning: --figma-"+f+" is deprecated"); n != 1 {
			t.Errorf("--figma-%s: warning count %d, want 1\n%s", f, n, errs)
		}
	}
}

func TestDesignFlagNoWarning(t *testing.T) {
	home, _, errs := installDesign(t, "--design-other", "suggested")
	if strings.Contains(errs, "deprecated") || strings.Contains(errs, "warning") {
		t.Errorf("unexpected warning:\n%s", errs)
	}
	if got := designOther(t, home); got != "suggested" {
		t.Errorf("other = %v, want suggested", got)
	}
}

func TestMapDeprecatedFlagsCoversEveryDesignFlag(t *testing.T) {
	for _, f := range design.Flags() {
		old := "figma-" + strings.TrimPrefix(f, design.FlagPrefix)
		for _, in := range [][]string{{"--" + old, "x"}, {"--" + old + "=x"}} {
			var errs bytes.Buffer
			got := mapDeprecatedFlags(in, &errs)
			if got[0] != strings.Replace(in[0], old, f, 1) {
				t.Errorf("%v mapped to %v", in, got)
			}
			want := "warning: --" + old + " is deprecated and will be removed in v0.36.0; use --" + f + "\n"
			if errs.String() != want {
				t.Errorf("%v: stderr %q, want %q", in, errs.String(), want)
			}
			if _, err := checkParseArgs(got); err != nil {
				t.Errorf("%v: %v", got, err)
			}
		}
	}
}

func TestMapDeprecatedFlagsLeavesOthersAlone(t *testing.T) {
	var errs bytes.Buffer
	in := []string{"install", "--figma-bogus", "--figma-other", "--", "--figma-frontend"}
	got := mapDeprecatedFlags(in, &errs)
	want := []string{"install", "--figma-bogus", "--design-other", "--", "--figma-frontend"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if strings.Count(errs.String(), "warning") != 1 {
		t.Errorf("stderr %q", errs.String())
	}
}

func TestMapDeprecatedFlagsSkipsStringOptionValue(t *testing.T) {
	var errs bytes.Buffer
	in := []string{"install", "--url", "--figma-other", "--figma-frontend"}
	got := mapDeprecatedFlags(in, &errs)
	want := []string{"install", "--url", "--figma-other", "--design-frontend"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if n := strings.Count(errs.String(), "warning"); n != 1 || strings.Contains(errs.String(), "--figma-other") {
		t.Errorf("stderr %q", errs.String())
	}
}

func TestFigmaFlagsNotRewrittenForOwnArgsCommands(t *testing.T) {
	sandbox(t)
	for _, form := range formsWith(t, func(r registration) bool { return r.ownArgs }) {
		c := strings.Join(form, " ")
		out, errs, code := runCapture(slices.Concat(form, []string{"--figma-other", "x"})...)
		if strings.Contains(errs, "deprecated") {
			t.Errorf("%s: warned:\n%s", c, errs)
		}
		if strings.Contains(out+errs, "--design-other") {
			t.Errorf("%s: args were rewritten:\n%s%s", c, out, errs)
		}
		// the command sees the args unchanged: same exit code as with an unrelated unknown flag
		_, _, ctrl := runCapture(slices.Concat(form, []string{"--zzz-other", "x"})...)
		if code != ctrl {
			t.Errorf("%s: exit code %d with --figma-other, %d with --zzz-other", c, code, ctrl)
		}
	}
	_, errs := runWant(t, 0, "--version", "--", "--figma-other")
	if strings.Contains(errs, "deprecated") {
		t.Errorf("after --: warned:\n%s", errs)
	}
}

func TestHelpHasNoFigmaFlags(t *testing.T) {
	out, errs := runWant(t, 0, "--help")
	if strings.Contains(out+errs, "--figma-") {
		t.Errorf("help lists --figma-*:\n%s", out)
	}
}

func runCapture(args ...string) (string, string, int) {
	code, out, errs := run(args...)
	return out, errs, code
}
