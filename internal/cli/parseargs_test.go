package cli

import (
	"encoding/json"
	"reflect"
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

func TestFigmaFlagsAreUnknown(t *testing.T) {
	home := sandbox(t)
	install := []string{"install", "design-source-of-truth", "--runtime", "claude", "--yes"}
	before := treeState(t, home)
	refused := func(want string, flag ...string) {
		t.Helper()
		_, errs, code := runCapture(slices.Concat(install, flag)...)
		if code != ExitUsage {
			t.Errorf("%v: exit code %d, want %d", flag, code, ExitUsage)
		}
		if want = "error: " + want; !strings.HasPrefix(errs, want) || !strings.Contains(errs, parseArgsHint) {
			t.Errorf("%v: stderr %q, want prefix %q and the hint", flag, errs, want)
		}
	}
	for _, f := range design.Flags() {
		old := "--figma-" + strings.TrimPrefix(f, design.FlagPrefix)
		want := "Unknown option '" + old + "': it is now '--" + f + "'."
		refused(want, old, "suggested")
		refused(want, old+"=suggested")
	}
	refused("Unknown option '--figma-bogus'. To specify", "--figma-bogus")
	if after := treeState(t, home); !reflect.DeepEqual(after, before) {
		t.Errorf("a refused flag wrote files:\n%v\nwas\n%v", after, before)
	}
	for _, args := range [][]string{{"install", "--", "--figma-other"}, {"install", "--url=--figma-other"}} {
		if _, err := checkParseArgs(args); err != nil {
			t.Errorf("%q: %v", args, err)
		}
	}
}

func TestDesignFlagApplies(t *testing.T) {
	home := sandbox(t)
	runWant(t, 0, "install", "design-source-of-truth", "--runtime", "claude", "--design-other", "suggested", "--yes")
	if got := designOther(t, home); got != "suggested" {
		t.Errorf("other = %v, want suggested", got)
	}
}

func TestFigmaFlagsAreUnknownToOwnArgsCommands(t *testing.T) {
	sandbox(t)
	for _, form := range formsWith(t, func(r registration) bool { return r.ownArgs }) {
		c := strings.Join(form, " ")
		out, errs, code := runCapture(slices.Concat(form, []string{"--figma-other", "x"})...)
		if strings.Contains(out+errs, "--design-other") {
			t.Errorf("%s: names the design flag:\n%s%s", c, out, errs)
		}
		// the command sees the args unchanged: same exit code as with an unrelated unknown flag
		_, _, ctrl := runCapture(slices.Concat(form, []string{"--zzz-other", "x"})...)
		if code != ctrl {
			t.Errorf("%s: exit code %d with --figma-other, %d with --zzz-other", c, code, ctrl)
		}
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
