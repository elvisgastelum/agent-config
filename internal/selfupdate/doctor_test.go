package selfupdate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/version"
)

func TestCheckChannel(t *testing.T) {
	const keepStable = "to keep the installed one, run `agent-config self-update --channel stable`"
	const noMinimum = "line without a minimum"
	for _, tc := range []struct {
		name, saved, receipt string
		want                 []string // nil means no line
	}{
		{"none saved", `{}`, `"channel":"pre"`, nil},
		{"match", `{"channel":{"name":"stable","line":"main"}}`, `"channel":"stable"`, nil},
		{"match without a line", `{"channel":{"name":"experimental"}}`, `"channel":"pre","channel_name":"experimental","line":"gueyp"`, nil},
		{"legacy pre matches development", `{"channel":{"name":"development","line":"main"}}`, `"channel":"pre"`, nil},
		{"no receipt", `{"channel":{"name":"development"}}`, "", nil},
		{"other channel", `{"channel":{"name":"development","line":"main"}}`, `"channel":"stable"`, []string{
			"the saved channel is development on the main line, but the installed one is stable on the main line",
			"to follow the saved channel, run `agent-config self-update --channel development`", keepStable}},
		{"other line", `{"channel":{"name":"experimental","line":"gueyp"}}`, `"channel":"stable"`, []string{
			"to follow the saved channel, run `agent-config self-update --channel experimental --line gueyp`", keepStable}},
		{noMinimum, `{"channel":{"name":"experimental","line":"gueyp"}}`, `"channel":"stable"`, []string{
			"no release of the gueyp line keeps the settings it does not know yet, so this version does not switch to it", keepStable}},
		{"other line, same channel", `{"channel":{"name":"stable","line":"main"}}`, `"channel":"stable","line":"gueyp"`, []string{
			"to follow the saved channel, run `agent-config self-update --channel stable --line main`", keepStable}},
		{"branch", `{"channel":{"name":"branch","branch":"feat/x"}}`, `"channel":"stable"`, []string{
			"the saved channel is a build of branch feat/x", "to build and follow the saved branch, which is unsigned, run `agent-config self-update --branch feat/x`", keepStable}},
		{"unreadable choice", `{"channel":{"name":"nightly"}}`, `"channel":"stable"`, []string{
			`cannot be used by this version and is kept as it is: channel.name: unknown channel "nightly"`,
			"to replace it, run `agent-config self-update --channel stable` or name another channel"}},
		{"unreadable choice, no receipt", `{"channel":{"name":"nightly"}}`, "", []string{
			"to replace it, remove `channel` from the global config.json"}},
		{"unreadable receipt", `{"channel":{"name":"stable"}}`, `"channel":"odd"`, []string{"the install receipt cannot be read"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == noMinimum {
				t.Cleanup(version.SetMinSwitchVersion(version.LineGueyp, ""))
			}
			cfg, err := config.Parse([]byte(tc.saved), config.DefaultOptions())
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if tc.receipt != "" {
				body := `{"schema":1,"method":"install.sh",` + tc.receipt + `}`
				if err := os.WriteFile(filepath.Join(dir, ReceiptName), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got := checkChannel(cfg, Detect(filepath.Join(dir, "agi"), paths.New(nil, paths.Posix(), nil)), true)
			if tc.want == nil {
				if len(got) != 0 {
					t.Fatalf("got %+v, want no line", got)
				}
				return
			}
			if len(got) != 1 || got[0].OK || got[0].Name != "channel" {
				t.Fatalf("got %+v, want one warning", got)
			}
			for _, w := range tc.want {
				if !strings.Contains(got[0].Detail, w) {
					t.Errorf("detail lacks %q:\n%s", w, got[0].Detail)
				}
			}
		})
	}
}

// self-update refuses a build without a release version, so doctor offers nothing that runs it.
func TestCheckChannelOnASourceBuild(t *testing.T) {
	in := Install{Method: MethodInstallSh, Executable: filepath.Join("opt", "it's", "agi"),
		Receipt: &Receipt{ChannelName: "stable", Line: "gueyp"}}
	for saved, want := range map[string]string{
		`{"channel":{"name":"development"}}`: "agent-config/gueyp/install.sh | sh -s -- --channel development --bin-dir '" +
			strings.ReplaceAll(filepath.Dir(in.Executable), "'", `'\''`) + "'`; to keep the installed one, remove `channel` from the global config.json",
		`{"channel":{"name":"nightly"}}`: "to replace it, remove `channel` from the global config.json",
	} {
		cfg, err := config.Parse([]byte(saved), config.DefaultOptions())
		if err != nil {
			t.Fatal(err)
		}
		got := checkChannel(cfg, in, false)
		if len(got) != 1 || !strings.Contains(got[0].Detail, want) || strings.Contains(got[0].Detail, "self-update") {
			t.Errorf("%s: got %+v, want %q", saved, got, want)
		}
	}
}

func TestReinstallCommandOnWindows(t *testing.T) {
	in := Install{Method: MethodInstallPs1, Executable: filepath.Join("it's", "agi.exe")}
	want := "& ([scriptblock]::Create((irm https://raw.githubusercontent.com/elvisgastelum/agent-config/gueyp/install.ps1))) -Channel experimental -BinDir 'it''s'"
	if got := reinstallCommand(in, "gueyp", "experimental"); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
