package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/selfupdate"
	"github.com/elvisgastelum/agent-config/internal/selfupdate/selfupdatetest"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// The test binary has no install receipt next to it, so self-update refuses, like 0.26
// refused a copy that was not the installed checkout (tests/selfupdate.test.ts).
func TestSelfUpdateWithoutReceiptRefuses(t *testing.T) {
	contentEnv(t)
	t.Setenv("GOBIN", "")
	code, out, _ := run("self-update", "--dry-run", "--json")
	if code != ExitFailure {
		t.Fatalf("code=%d out=%s", code, out)
	}
	var got struct {
		Check struct {
			Updatable bool   `json:"updatable"`
			Method    string `json:"method"`
			Reason    string `json:"reason"`
		} `json:"check"`
		Updated bool `json:"updated"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if got.Check.Updatable || got.Updated || got.Check.Method != "unknown" ||
		!strings.Contains(got.Check.Reason, "no install receipt") {
		t.Errorf("check = %+v", got)
	}
	code, out, _ = run("self-update")
	if code != ExitFailure || !strings.HasPrefix(out, "cannot update: no install receipt") {
		t.Errorf("text: code=%d out=%q", code, out)
	}
}

func TestSelfUpdateAliasesAreTheSameCommand(t *testing.T) {
	contentEnv(t)
	t.Setenv("GOBIN", "")
	_, want, _ := run("self-update", "--dry-run", "--json")
	for _, name := range []string{"update", "u"} {
		code, out, _ := run(name, "--dry-run", "--json")
		if code != ExitFailure || out != want {
			t.Errorf("%s: code=%d out=%q, want %q", name, code, out, want)
		}
	}
}

func TestSelfUpdateChannelFlags(t *testing.T) {
	contentEnv(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"self-update", "--pre", "--stable"}, "--pre and --stable cannot be used together"},
		{[]string{"install", "--pre"}, "--pre only applies to self-update"},
		{[]string{"status", "--stable"}, "--stable only applies to self-update"},
		{[]string{"fix-claude-code", "--pre"}, "--pre only applies to self-update"},
		{[]string{"delegate", "read", "--pre", "task"}, "--pre does not apply to delegate"},
		{[]string{"self-update", "--channel", "development", "--pre"}, "--channel and --pre cannot be used together"},
		{[]string{"self-update", "--stable", "--channel=stable"}, "--channel and --stable cannot be used together"},
		{[]string{"self-update", "--channel", "beta"}, `--channel: unknown channel "beta" (want stable, development or experimental)`},
		{[]string{"self-update", "--channel", "Stable"}, `--channel: unknown channel "Stable"`},
		{[]string{"install", "--channel", "stable"}, "--channel only applies to self-update"},
		{[]string{"fix-claude-code", "--channel", "stable"}, "--channel only applies to self-update"},
		{[]string{"delegate", "read", "--channel", "stable", "task"}, "--channel does not apply to delegate"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			t.Setenv("AGENT_CONFIG_DELEGATED", "")
			code, _, errs := run(tc.args...)
			if code != ExitUsage || !strings.Contains(errs, tc.want) {
				t.Errorf("code=%d stderr=%q, want %q", code, errs, tc.want)
			}
		})
	}
}

// --pre is the alias of --channel development, and --channel pre is accepted too.
func TestSelfUpdateChannelFromFlags(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, ""},
		{[]string{"--pre"}, selfupdate.ChannelDevelopment},
		{[]string{"--channel", "development"}, selfupdate.ChannelDevelopment},
		{[]string{"--channel=pre"}, selfupdate.ChannelDevelopment},
		{[]string{"--stable"}, selfupdate.ChannelStable},
		{[]string{"--channel", "stable"}, selfupdate.ChannelStable},
		{[]string{"--channel", "experimental"}, selfupdate.ChannelExperimental},
	} {
		cmd := newSelfUpdateCommand()
		if err := cmd.ParseFlags(tc.args); err != nil {
			t.Fatalf("%v: %v", tc.args, err)
		}
		got, err := selfUpdateChannel(newFlagValues(cmd))
		if err != nil || got != tc.want {
			t.Errorf("%v: got %q, %v; want %q", tc.args, got, err, tc.want)
		}
	}
}

func TestHiddenInstalledWarnings(t *testing.T) {
	withExperimentalItem(t, "cli-fake-experimental")
	cfg := config.Config{Catalog: []config.Entry{
		{Item: "cli-fake-experimental", Runtimes: []tiers.Runtime{tiers.Claude}},
		{Item: "cli-fake-experimental", Project: "/repo", Runtimes: []tiers.Runtime{tiers.Claude}},
		{Item: "no-such-item"},
	}}
	want := []string{"warning: cli-fake-experimental is experimental and stays installed, but the stable channel hides it; switch back with: agent-config self-update --channel experimental"}
	if got := hiddenInstalledWarnings(cfg, "stable"); !slices.Equal(got, want) {
		t.Errorf("stable: %q", got)
	}
	if got := hiddenInstalledWarnings(cfg, "experimental"); len(got) != 0 {
		t.Errorf("experimental: %q", got)
	}
	// No receipt (or an unknown channel) gives no channel to compare: no warning.
	for _, ch := range []string{"", "nightly"} {
		if got := hiddenInstalledWarnings(cfg, ch); len(got) != 0 {
			t.Errorf("channel %q: %q", ch, got)
		}
	}
	// "pre" is the legacy name of development, which also hides experimental items.
	if got := hiddenInstalledWarnings(cfg, "pre"); len(got) != 1 {
		t.Errorf("pre: %q", got)
	}
}

// Switching down from experimental keeps the saved items and warns about the hidden ones.
func TestSelfUpdateChannelDownWarnsAndKeepsItems(t *testing.T) {
	// selfupdatetest serves main-line releases: pin the main line (gueyp
	// builds follow and trust only the gueyp line).
	oldLine := version.Line
	version.Line = version.LineMain
	t.Cleanup(func() { version.Line = oldLine })
	home := sandbox(t)
	withExperimentalItem(t, "cli-fake-experimental")
	cfgPath := filepath.Join(home, ".config/agent-config/config.json")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	saved := `{"version":1,"catalog":[{"item":"cli-fake-experimental","runtimes":["claude"]}]}` + "\n"
	if err := os.WriteFile(cfgPath, []byte(saved), 0o644); err != nil {
		t.Fatal(err)
	}
	in := selfupdatetest.NewInstall(t, "1.0.0", "pre")
	url := selfupdatetest.Serve(t, selfupdatetest.WriteRelease(t, "1.0.0", "", false), "")
	var out, errb bytes.Buffer
	r := &runner{in: bufio.NewReader(strings.NewReader("")), out: &out, err: &errb}
	cmd := newSelfUpdateCommand()
	if err := cmd.Flags().Parse([]string{"--channel", "stable", "--yes"}); err != nil {
		t.Fatal(err)
	}
	o := in.Options(url, "1.0.0")
	o.Channel = "stable"
	if err := r.selfUpdate(context.Background(), newFlagValues(cmd), o); err != nil {
		t.Fatalf("%v\nstdout: %s\nstderr: %s", err, out.String(), errb.String())
	}
	want := "warning: cli-fake-experimental is experimental and stays installed, but the stable channel hides it; switch back with: agent-config self-update --channel experimental\n"
	if !strings.Contains(errb.String(), want) {
		t.Errorf("stderr = %q", errb.String())
	}
	if got := readFile(t, cfgPath); got != saved {
		t.Errorf("config changed: %q", got)
	}
}
