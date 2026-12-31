package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/version"
)

func run(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := Execute(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestHelpIsTheRootUsageEverywhere(t *testing.T) {
	want := helpText() + "\n"
	if !strings.HasPrefix(want, "agent-config "+version.Version+"\n") || !strings.Contains(want, "Exit codes: 0 ok") {
		t.Fatalf("help text:\n%s", want)
	}
	calls := [][]string{
		{"--help"}, {"-h"}, {"install", "--help"}, {"apply", "--help"}, {"i", "-h"},
		{"uninstall", "--help"}, {"catalog", "--help"}, {"status", "--help"}, {"doctor", "--help"},
		{"config", "--help"}, {"self-update", "--help"},
		{"update", "--help"}, {"u", "--help"},
	}
	for _, args := range calls {
		code, out, errs := run(args...)
		if code != ExitOK || out != want || errs != "" {
			t.Errorf("%v: code=%d stderr=%q stdout differs=%v", args, code, errs, out != want)
		}
	}
}

func TestHelpFlags(t *testing.T) {
	for _, flag := range []string{"-h", "--help"} {
		if code, _, _ := run(flag); code != ExitOK {
			t.Errorf("%s: code = %d", flag, code)
		}
	}
}

func TestNoArgsShowsHelpOnStderr(t *testing.T) {
	contentEnv(t)
	code, out, errs := run()
	if code != ExitUsage {
		t.Errorf("code = %d", code)
	}
	if out != "" {
		t.Errorf("stdout = %q, want empty", out)
	}
	if want := helpText() + "\n\nerror: no terminal for the TUI; pass a command.\n"; errs != want {
		t.Errorf("stderr = %q", errs)
	}
}

func TestVersionFlags(t *testing.T) {
	for _, flag := range []string{"-v", "--version"} {
		code, out, _ := run(flag)
		if code != ExitOK || out != version.Version+"\n" {
			t.Errorf("%s: code=%d out=%q", flag, code, out)
		}
	}
}

func TestUsageErrors(t *testing.T) {
	tests := [][]string{
		{"bogus"},
		{"--bogus"},
		{},
		{"catalog", "--bogus"},
		{"install", "--bogus"},
		{"help"},
		{"help", "bogus"},
	}
	for _, args := range tests {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			contentEnv(t)
			code, _, _ := run(args...)
			if code != ExitUsage {
				t.Errorf("code = %d", code)
			}
		})
	}
}

func TestExitCode(t *testing.T) {
	tests := []struct {
		err  error
		want int
	}{
		{nil, 0},
		{ErrCancelled, 130},
		{fmt.Errorf("wrap: %w", context.Canceled), 130},
		{&ExitError{Code: ExitPartial, Err: errors.New("x")}, 3},
		{errors.New("plain"), 1},
	}
	for _, tt := range tests {
		if got := ExitCode(tt.err); got != tt.want {
			t.Errorf("ExitCode(%v) = %d, want %d", tt.err, got, tt.want)
		}
	}
}

func TestConstants(t *testing.T) {
	got := []int{ExitOK, ExitFailure, ExitUsage, ExitPartial, ExitNested, ExitCancelled}
	want := []int{0, 1, 2, 3, 4, 130}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("constant %d = %d, want %d", i, got[i], want[i])
		}
	}
}

const usageTail = "Run agent-config --help for usage.\n"

// usageTailFor is the end of the stderr of a usage error: the help line and the guide line of
// page, or the help line alone when page is "".
func usageTailFor(page string) string {
	if page == "" {
		return usageTail
	}
	return usageTail + "Read the guide: agi guide " + page + "\n"
}

func TestUsageErrorsExpand(t *testing.T) {
	ambiguous := "error: Option '--model' argument is ambiguous.\nDid you forget to specify the option argument for '--model'?\nTo specify an option argument starting with a dash use '--model=-XYZ'.\n" + parseArgsHint + "\n" + usageTailFor("status")
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"status", "--tier", "fast"}, "error: --tier only applies to run delegate\n" + usageTailFor("status")},
		{[]string{"install", "--binary", "x"}, "error: --binary only applies to run fix-claude-code\n" + usageTailFor("install")},
		{[]string{"run", "delegate", "read", "--yes", "task"}, "error: --yes does not apply to run delegate\n" + usageTailFor("delegate")},
		{[]string{"frobnicate", "--tier", "x"}, "error: --tier only applies to run delegate\n" + usageTailFor("list")},
		{[]string{"frobnicate"}, "error: unknown command \"frobnicate\"\n" + usageTailFor("list")},
		{[]string{"help"}, "error: unknown command \"help\"\n" + usageTailFor("list")},
		{[]string{"status", "--model", "-x"}, ambiguous},
		{[]string{"catalog", "--json=1"}, "error: Option '--json' does not take an argument\n" + parseArgsHint + "\n" + usageTailFor("catalog")},
		{[]string{"run", "delegate"}, "error: run delegate expects one of read, explore, research, design, ux, edit, review\n" + usageTailFor("delegate")},
		{[]string{"run", "delegate", "read", "--tier", "x", "t"}, "error: unknown tier \"x\"\n" + usageTailFor("delegate")},
		{[]string{"run", "delegate", "read", "--verify", "ls", "t"}, "error: --verify only applies to run delegate edit\n" + usageTailFor("delegate")},
		{[]string{"run", "delegate", "edit", "--verify", " ", "t"}, "error: --verify expects one single-line command\n" + usageTailFor("delegate")},
		{[]string{"run", "fix-claude-code", "--json"}, "error: --json does not apply to run fix-claude-code\n" + usageTailFor("fix-claude-code")},
		{[]string{"run", "fix-claude-code", "--yes"}, "error: --yes does not apply to run fix-claude-code\n" + usageTailFor("fix-claude-code")},
		{[]string{"run", "fix-claude-code", "remote"}, "error: remote needs a host (an ssh alias or user@host)\n" + usageTailFor("fix-claude-code")},
		{[]string{"run", "fix-claude-code", "remote", "h", "bogus"}, "error: remote <host> takes diagnose or fix\n" + usageTailFor("fix-claude-code")},
		{[]string{"run", "fix-claude-code", "bogus"}, "error: run fix-claude-code expects diagnose, fix or remote <host>\n" + usageTailFor("fix-claude-code")},
		{[]string{"run", "fix-claude-code", "diagnose", "x"}, "error: unexpected argument \"x\"\n" + usageTailFor("fix-claude-code")},
		{[]string{"run", "fix-claude-code", "--tier", "x"}, "error: --tier only applies to run delegate\n" + usageTailFor("fix-claude-code")},
		{[]string{"run", "fix-claude-code", "--timeout", "0", "diagnose"}, "error: --timeout expects a positive number of seconds\n" + usageTailFor("fix-claude-code")},
		{[]string{"run", "fix-claude-code", "--password-stdin", "--password-file", "f"}, "error: use either --password-stdin or --password-file, not both\n" + usageTailFor("fix-claude-code")},
		{[]string{"run", "fix-claude-code"}, "error: no terminal for the picker; pass diagnose, fix or remote <host> to run fix-claude-code\n" + usageTailFor("fix-claude-code")},
		{[]string{"uninstall", "--url", "x"}, "error: --url only applies to install (or apply) <item>\n" + usageTailFor("uninstall")},
	} {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			contentEnv(t)
			saveInstalls(t, "", "model-ladder", "fix-claude-code-permissions")
			t.Setenv("AGENT_CONFIG_DELEGATED", "")
			t.Setenv("MODEL_LADDER_DELEGATED", "")
			code, out, errs := run(c.args...)
			if code != ExitUsage || out != "" || errs != c.want {
				t.Errorf("code=%d stdout=%q stderr=%q\nwant %q", code, out, errs, c.want)
			}
		})
	}
}

// The refusal also comes where the item is not installed.
func TestDelegateNested(t *testing.T) {
	for _, env := range []string{"AGENT_CONFIG_DELEGATED", "MODEL_LADDER_DELEGATED"} {
		contentEnv(t)
		t.Setenv("AGENT_CONFIG_DELEGATED", "")
		t.Setenv("MODEL_LADDER_DELEGATED", "")
		t.Setenv(env, "1")
		code, out, errs := run("run", "delegate", "read", "task")
		want := "error: agent-config run delegate cannot run inside an agent it started (no nested delegation).\n" +
			"  fix: answer with what you have, or reply STATUS: escalate so the caller climbs a rung.\n"
		if code != ExitNested || out != "" || errs != want {
			t.Errorf("%s: code=%d stdout=%q stderr=%q", env, code, out, errs)
		}
	}
}

func TestVersionBeatsHelpOnly(t *testing.T) {
	contentEnv(t)
	code, out, errs := run("install", "--help", "-v")
	if code != ExitOK || out != version.Version+"\n" || errs != "" {
		t.Errorf("--help -v: code=%d stdout=%q stderr=%q", code, out, errs)
	}
	code, out, errs = run("install", "-h", "--json")
	if code != ExitOK || out != helpText()+"\n" || errs != "" {
		t.Errorf("-h --json: code=%d stderr=%q", code, errs)
	}
	code, out, errs = run("status", "--version", "--json")
	if code != ExitOK || out != "{\n  \"version\": \""+version.Version+"\"\n}\n" || errs != "" {
		t.Errorf("status --version --json: code=%d stdout=%q stderr=%q", code, out, errs)
	}
}

func TestExtraPositionalsIgnored(t *testing.T) {
	contentEnv(t)
	if code, _, errs := run("status", "extra"); code != ExitOK {
		t.Errorf("code=%d stderr=%q", code, errs)
	}
}

// Ported from cli.test.ts: usage errors exit 2.
func TestUnknownCommandExits2(t *testing.T) {
	contentEnv(t)
	if code, _, _ := run("frobnicate"); code != ExitUsage {
		t.Errorf("code = %d", code)
	}
}

func TestCommandAfterDoubleDash(t *testing.T) {
	contentEnv(t)
	if code, _, errs := run("--", "status"); code != ExitOK {
		t.Errorf("-- status: code=%d stderr=%q", code, errs)
	}
	code, out, errs := run("--json", "--", "doctor")
	var doc map[string]any
	if code == ExitUsage || json.Unmarshal([]byte(out), &doc) != nil || doc["checks"] == nil {
		t.Errorf("--json -- doctor: code=%d stdout=%q stderr=%q", code, out, errs)
	}
	code, _, errs = run("--", "frobnicate")
	if want := "error: unknown command \"frobnicate\"\n" + usageTailFor("list"); code != ExitUsage || errs != want {
		t.Errorf("-- frobnicate: code=%d stderr=%q", code, errs)
	}
}

// Ported from cli.test.ts: help names the plan store fallback.
func TestHelpNamesPlanStoreFallback(t *testing.T) {
	code, out, _ := run("--help")
	if code != ExitOK || !strings.Contains(out, "Kaneo or .plans store tickets") {
		t.Errorf("code=%d out=%q", code, out)
	}
}

func TestHelpStandInIsAnUnknownCommand(t *testing.T) {
	contentEnv(t)
	for _, args := range [][]string{{"no-help"}, {"--", "no-help"}} {
		code, out, errs := run(args...)
		if code != ExitUsage || out != "" || errs != "error: unknown command \"no-help\"\n"+usageTailFor("list") {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", args, code, out, errs)
		}
	}
	code, _, errs := run("no-help", "--tier", "x")
	if code != ExitUsage || !strings.HasPrefix(errs, "error: --tier only applies to run delegate\n") {
		t.Errorf("no-help --tier: code=%d stderr=%q", code, errs)
	}
}

// TestUsageErrorGuideLine: a usage error ends with the guide page of the command that was typed.
func TestUsageErrorGuideLine(t *testing.T) {
	contentEnv(t)
	t.Setenv("AGENT_CONFIG_DELEGATED", "")
	t.Setenv("MODEL_LADDER_DELEGATED", "")
	saveInstalls(t, "", "model-ladder")
	for _, c := range []struct {
		args      []string
		msg, page string
	}{
		{[]string{"status", "--tier", "fast"}, "--tier only applies to run delegate", "status"},
		{[]string{"i", "--tier", "fast"}, "--tier only applies to run delegate", "install"},
		{[]string{"run", "delegate"}, "run delegate expects one of read, explore, research, design, ux, edit, review", "delegate"},
		{[]string{"run", "--json"}, "--json does not apply to run", "run"},
		{[]string{"frobnicate"}, `unknown command "frobnicate"`, "list"},
		{[]string{"run", "bogus"}, `unknown command "run bogus"`, "run"},
		{[]string{"guide", "nope"}, "", ""},
	} {
		code, out, errs := run(c.args...)
		if c.msg == "" { // the message of guide lists every page
			c.msg = `no guide page "nope"`
			if code != ExitUsage || out != "" || !strings.HasPrefix(errs, "error: "+c.msg) || !strings.HasSuffix(errs, "\n"+usageTail) {
				t.Errorf("%v: code=%d stdout=%q stderr=%q", c.args, code, out, errs)
			}
			continue
		}
		if want := "error: " + c.msg + "\n" + usageTailFor(c.page); code != ExitUsage || out != "" || errs != want {
			t.Errorf("%v: code=%d stdout=%q stderr=%q\nwant %q", c.args, code, out, errs, want)
		}
	}
	for _, c := range []struct {
		args []string
		page string
	}{
		{[]string{"plan", "new"}, "plan"},
		{[]string{"--bogus", "status"}, "list"},
		{[]string{"--", "--json", "status"}, "list"},
		{[]string{"--", "-y", "guide"}, "list"},
		{[]string{"hook"}, ""},
		{[]string{"statusline"}, ""},
	} {
		code, out, errs := run(c.args...)
		if code != ExitUsage || out != "" || !strings.HasPrefix(errs, "error: ") || !strings.HasSuffix(errs, "\n"+usageTailFor(c.page)) ||
			strings.Count(errs, "Read the guide:") != min(len(c.page), 1) {
			t.Errorf("%v: code=%d stdout=%q stderr=%q, want page %q", c.args, code, out, errs, c.page)
		}
	}
	// The forms that need not exit 2 here.
	for _, args := range [][]string{{"mcp"}, {"run", "hook"}, {"run", "statusline"}, {"run", "mcp"}, {"run", "--json", "hook"}, {"guide"}} {
		if got := guideLine(args); got != "" {
			t.Errorf("guideLine(%v) = %q, want none", args, got)
		}
	}
	if got, want := guideLine([]string{"run", "--json", "plan"}), "Read the guide: agi guide plan\n"; got != want {
		t.Errorf("guideLine = %q, want %q", got, want)
	}
}

// Every page the guide line can name exists.
func TestGuideLinePagesResolve(t *testing.T) {
	pages := []string{guideList}
	for _, c := range commands.All() {
		pages = append(pages, c.Name)
	}
	for _, page := range pages {
		if _, ok, err := resolveGuide([]string{page}); !ok || err != nil {
			t.Errorf("agi guide %s: found %v, err %v", page, ok, err)
		}
	}
}
