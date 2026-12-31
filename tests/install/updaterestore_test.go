package install_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/version"
	"github.com/elvisgastelum/agent-config/tools/releaseserver"
)

// realInstall is a home where the install script of this system installed a staged release.
type realInstall struct {
	t                          *testing.T
	home, bin, data, configDir string
	env                        []string
	// line is the release line of the install script; empty means the script's own.
	line string
}

// TestUpdateAndRestore updates a real agi and restores it twice: the install script installs the
// older of two staged releases, and that binary then replaces itself, on Windows while it runs.
// CI runs it on every system (.github/workflows/install.yml) with
//
//	go test -count=1 -v -run '^(TestUpdateAndRestore|TestSwitchLinesAndRestore)$' ./tests/install/
//
// and AGI_E2E_STAGED (the TestStageSignedReleases output) and AGI_E2E_COSIGN_DIR (the folder of
// the test cosign), as absolute paths. It skips unless AGI_E2E_STAGED is set. Everything happens
// in a temporary home; on Windows install.ps1 also adds the bin folder to the user PATH, which its
// -Uninstall takes out again at the end.
func TestUpdateAndRestore(t *testing.T) {
	staged := paths.FromOS().Var("AGI_E2E_STAGED")
	if staged == "" {
		t.Skip("AGI_E2E_STAGED is not set")
	}
	older, newer := tv("0.30.0"), tv("0.30.1")
	server := releaseserver.StartT(t, releaseserver.Options{
		Dir: filepath.Join(staged, newer), Dirs: []string{filepath.Join(staged, older)},
	})
	in := newRealInstall(t, staged, server.URL)

	in.script("--version", older, "--require-signature", "--bin-dir", in.bin)
	in.wantVersion("install", older)

	in.agi("install", "commit", "--runtime", "claude", "--yes")
	in.wantItems("install", true, false)
	in.wantGuide("install")
	oldConfig := in.config()

	updated := in.agiJSON("self-update", "--yes", "--json")
	if updated["updated"] != true || updated["reapplied"] != true || updated["version"] != newer {
		t.Fatalf("self-update did not update to %s and re-apply: %v", newer, updated)
	}
	in.wantVersion("self-update", newer)
	in.wantItems("self-update", true, false)
	in.wantGuide("self-update")

	// What the restore must undo: one item more, one less, and so another configuration.
	in.agi("install", "brief", "--runtime", "claude", "--yes")
	in.agi("uninstall", "commit", "--yes")
	in.wantItems("changes after the update", false, true)
	in.wantGuide("changes after the update")
	newConfig := in.config()
	if bytes.Equal(newConfig, oldConfig) {
		t.Fatal("the configuration did not change, so a restore would prove nothing")
	}

	in.restore(older)
	in.wantItems("restore", true, false)
	in.wantGuide("restore")
	in.wantConfig("restore", oldConfig)

	// A second restore undoes the first.
	in.restore(newer)
	in.wantItems("second restore", false, true)
	in.wantGuide("second restore")
	in.wantConfig("second restore", newConfig)
}

// The releases TestSwitchLinesAndRestore moves between. Both are built from this checkout; the numbers
// only have to stay above version.MinSwitchVersion of their line.
const (
	stagedMain  = "0.90.0"
	stagedGueyp = "0.90.0-gueyp.exp.1"
)

// TestSwitchLinesAndRestore moves a real gueyp-line agi to the main line and back, and restores each
// step. The release list holds both lines, and each release is signed only by its own line's
// branch, so a switch works only when the running agi checks the signer of the line it moves to. CI runs
// it beside TestUpdateAndRestore, in the same way.
func TestSwitchLinesAndRestore(t *testing.T) {
	staged := paths.FromOS().Var("AGI_E2E_STAGED")
	if staged == "" {
		t.Skip("AGI_E2E_STAGED is not set")
	}
	if defaultLine != version.LineMain {
		t.Skip("every build of this branch's code is of its own line, so it cannot stage a main release")
	}
	server := releaseserver.StartT(t, releaseserver.Options{
		Dir: filepath.Join(staged, stagedMain), Dirs: []string{filepath.Join(staged, stagedGueyp)},
	})
	in := newRealInstall(t, staged, server.URL)
	in.line = version.LineGueyp

	in.script("--version", stagedGueyp, "--require-signature", "--bin-dir", in.bin)
	in.wantRelease("install", stagedGueyp, version.LineGueyp, version.ChannelExperimental)
	in.agi("install", "prd", "--runtime", "claude", "--yes")
	in.wantInstalled("install", map[string]bool{"prd": true, "sprint": false})
	in.wantGuide("install")
	gueypConfig, gueypReceipt := in.config(), in.receipt()

	in.switchTo(version.LineMain, version.ChannelStable, stagedMain)
	in.wantInstalled("switch to main", map[string]bool{"prd": true, "sprint": false})
	in.wantGuide("switch to main")
	in.wantListed("prd", "sprint")
	in.agi("install", "sprint", "--runtime", "claude", "--yes")
	in.wantInstalled("install on main", map[string]bool{"prd": true, "sprint": true})
	in.wantGuide("install on main")
	mainConfig, mainReceipt := in.config(), in.receipt()

	in.restore(stagedGueyp)
	in.wantInstalled("restore of the gueyp build", map[string]bool{"prd": true, "sprint": false})
	in.wantGuide("restore of the gueyp build")
	in.wantConfig("restore of the gueyp build", gueypConfig)
	in.wantReceipt("restore of the gueyp build", gueypReceipt)

	in.restore(stagedMain)
	in.wantInstalled("second restore", map[string]bool{"prd": true, "sprint": true})
	in.wantGuide("second restore")
	in.wantConfig("second restore", mainConfig)

	in.switchTo(version.LineGueyp, version.ChannelExperimental, stagedGueyp)
	in.wantInstalled("switch to gueyp", map[string]bool{"prd": true, "sprint": true})
	in.wantGuide("switch to gueyp")
	in.wantListed("prd", "sprint")

	in.restore(stagedMain)
	in.wantInstalled("restore of the main build", map[string]bool{"prd": true, "sprint": true})
	in.wantGuide("restore of the main build")
	in.wantConfig("restore of the main build", mainConfig)
	in.wantReceipt("restore of the main build", mainReceipt)
}

// newRealInstall returns an empty home whose processes download from url and trust the root of the
// staged releases.
func newRealInstall(t *testing.T, staged, url string) *realInstall {
	t.Helper()
	host := paths.FromOS()
	cosign := host.Var("AGI_E2E_COSIGN_DIR")
	if cosign == "" {
		t.Fatal("AGI_E2E_COSIGN_DIR is not set")
	}
	// The long, resolved spelling, as a default install has it: agi.target names the binary, and
	// self-update rewrites that file only when both name the same path. GitHub's Windows runners
	// have a short 8.3 temporary folder.
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	in := &realInstall{
		t: t, home: home, bin: filepath.Join(home, "bin"),
		data: filepath.Join(home, "data"), configDir: filepath.Join(home, "config"),
	}
	path := ""
	for _, kv := range host.Environ() {
		name, value, _ := strings.Cut(kv, "=")
		upper := strings.ToUpper(name)
		switch {
		case upper == "PATH":
			path = value
		case strings.HasPrefix(upper, "XDG_"), strings.HasPrefix(upper, "AGI_"), strings.HasPrefix(upper, "AGENT_CONFIG_"),
			upper == "CLAUDE_CONFIG_DIR", upper == "GH_TOKEN", upper == "GITHUB_TOKEN", upper == "GOBIN", upper == "GOPATH":
		default:
			in.env = append(in.env, kv)
		}
	}
	root := filepath.Join(staged, "trusted_root.json")
	in.env = append(in.env,
		"HOME="+home, "USERPROFILE="+home,
		"XDG_DATA_HOME="+in.data, "XDG_CONFIG_HOME="+in.configDir, "XDG_STATE_HOME="+filepath.Join(home, "state"),
		"GH_CONFIG_DIR="+filepath.Join(home, "gh"),
		"PATH="+strings.Join([]string{in.bin, cosign, path}, string(os.PathListSeparator)),
		"AGI_RELEASE_BASE_URL="+url,
		"AGI_TEST_COSIGN_TRUSTED_ROOT="+root, "AGI_TEST_TRUSTED_ROOT="+root,
	)
	return in
}

// exec runs a program in the home and returns its stdout. The test ends when it fails.
func (in *realInstall) exec(name string, args ...string) []byte {
	in.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env, cmd.Dir = in.env, in.home
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	in.t.Logf("%s %s\n%s%s", filepath.Base(name), strings.Join(args, " "), stdout.String(), stderr.String())
	if err != nil {
		in.t.Fatalf("%s %s: %v", name, strings.Join(args, " "), err)
	}
	return stdout.Bytes()
}

// script runs install.sh, or on Windows install.ps1 with the same flags in its spelling.
func (in *realInstall) script(args ...string) {
	in.t.Helper()
	if runtime.GOOS != "windows" {
		script := scriptPath(in.t)
		if in.line != "" {
			script = lineScript(in.t, in.line)
		}
		in.exec("sh", append([]string{script}, args...)...)
		return
	}
	installer, err := filepath.Abs(repoPath("install.ps1"))
	if err != nil {
		in.t.Fatal(err)
	}
	if in.line != "" {
		installer = ps1LineScript(in.t, installer, in.line)
	}
	ps1 := func(args ...string) {
		in.exec("pwsh", append([]string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", installer}, args...)...)
	}
	spelling := map[string]string{"--version": "-Version", "--require-signature": "-RequireSignature", "--bin-dir": "-BinDir"}
	for i, a := range args {
		if s, ok := spelling[a]; ok {
			args[i] = s
		}
	}
	in.t.Cleanup(func() { ps1("-Uninstall", "-BinDir", in.bin) })
	ps1(args...)
}

var ps1LineAssignment = regexp.MustCompile(`(?m)^(\s*\$script:AgiLine\s*=\s*)'[a-z]+'`)

// ps1LineScript is a copy of the install.ps1 at path that installs line, as lineScript is of install.sh.
func ps1LineScript(t *testing.T, path, line string) string {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(ps1LineAssignment.FindAll(src, -1)); n != 1 {
		t.Fatalf("install.ps1 has %d AgiLine assignment lines, want 1", n)
	}
	out := filepath.Join(t.TempDir(), "install.ps1")
	writeFile(t, out, ps1LineAssignment.ReplaceAll(src, []byte("${1}'"+line+"'")), 0o644)
	return out
}

// TestPS1LineScript keeps the copy working on the systems that cannot run it.
func TestPS1LineScript(t *testing.T) {
	src, err := os.ReadFile(repoPath("install.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(ps1LineScript(t, repoPath("install.ps1"), "other"))
	if err != nil {
		t.Fatal(err)
	}
	if want := bytes.Replace(src, []byte("'"+defaultLine+"'"), []byte("'other'"), 1); !bytes.Equal(got, want) || bytes.Equal(got, src) {
		t.Error("the copy does not differ from install.ps1 in its line alone")
	}
}

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func (in *realInstall) agi(args ...string) []byte {
	in.t.Helper()
	return in.exec(filepath.Join(in.bin, exeName("agi")), args...)
}

func (in *realInstall) agiJSON(args ...string) map[string]any {
	in.t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(in.agi(args...), &doc); err != nil {
		in.t.Fatalf("agi %s: %v", strings.Join(args, " "), err)
	}
	return doc
}

// restore runs self-update --restore and expects version back, with its items re-applied.
func (in *realInstall) restore(version string) {
	in.t.Helper()
	res := in.agiJSON("self-update", "--restore", "--yes", "--json")
	if res["restored"] != true || res["reapplied"] != true || res["version"] != version {
		in.t.Fatalf("restore did not bring back %s and re-apply: %v", version, res)
	}
	in.wantVersion("restore", version)
}

// switchTo runs self-update --line and expects want, with its items re-applied.
func (in *realInstall) switchTo(line, channel, want string) {
	in.t.Helper()
	res := in.agiJSON("self-update", "--line", line, "--channel", channel, "--yes", "--json")
	if res["updated"] != true || res["reapplied"] != true || res["version"] != want {
		in.t.Fatalf("self-update did not switch to %s and re-apply: %v", want, res)
	}
	in.wantRelease("switch to "+line, want, line, channel)
}

// wantRelease is wantVersion, and checks what the receipt says of the line, channel and signature.
func (in *realInstall) wantRelease(step, want, line, channel string) {
	in.t.Helper()
	in.wantVersion(step, want)
	var rec struct {
		Line, Signature string
		Channel         string `json:"channel_name"`
	}
	if err := json.Unmarshal(in.receipt(), &rec); err != nil {
		in.t.Fatal(err)
	}
	if rec.Line != line || rec.Channel != channel || rec.Signature == "" || rec.Signature == "unsigned" {
		in.t.Fatalf("after %s: the receipt says %+v, want a signed release of %s on the %s line", step, rec, channel, line)
	}
}

// wantListed checks that agi catalog lists the items.
func (in *realInstall) wantListed(items ...string) {
	in.t.Helper()
	out := in.agi("catalog", "--json")
	for _, item := range items {
		if !regexp.MustCompile(`"id":\s*"` + item + `"`).Match(out) {
			in.t.Fatalf("agi catalog does not list %s", item)
		}
	}
}

// wantVersion checks the binary, the receipt and, on Windows, the launcher that hooks run.
func (in *realInstall) wantVersion(step, want string) {
	in.t.Helper()
	if got := strings.TrimSpace(string(in.agi("--version"))); got != want {
		in.t.Fatalf("after %s: agi --version is %q, want %q", step, got, want)
	}
	var rec struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(in.receipt(), &rec); err != nil || rec.Version != want {
		in.t.Fatalf("after %s: the receipt names %q (err %v), want %q", step, rec.Version, err, want)
	}
	if runtime.GOOS == "windows" {
		launcher := filepath.Join(in.data, "agent-config", "bin", "agi.exe")
		if got := strings.TrimSpace(string(in.exec(launcher, "--version"))); got != want {
			in.t.Fatalf("after %s: the hook launcher runs %q, want %q", step, got, want)
		}
	}
}

// wantItems checks which of the commit and brief items have their skill and guard hook in place.
func (in *realInstall) wantItems(step string, commit, brief bool) {
	in.t.Helper()
	in.wantInstalled(step, map[string]bool{"commit": commit, "brief": brief})
}

// wantInstalled checks which items have their skill and guard hook in place.
func (in *realInstall) wantInstalled(step string, items map[string]bool) {
	in.t.Helper()
	settings, err := os.ReadFile(filepath.Join(in.home, ".claude", "settings.json"))
	if err != nil {
		in.t.Fatal(err)
	}
	for item, want := range items {
		_, err := os.Stat(filepath.Join(in.home, ".claude", "skills", item, "SKILL.md"))
		if got := err == nil; got != want {
			in.t.Errorf("after %s: skill %s installed = %v, want %v", step, item, got, want)
		}
		if got := bytes.Contains(settings, []byte(item+"-guard")); got != want {
			in.t.Errorf("after %s: hook %s-guard in settings.json = %v, want %v", step, item, got, want)
		}
	}
	if in.t.Failed() {
		in.t.FailNow()
	}
}

// wantGuide checks the guide item for Claude Code: its skill is the text of agi guide, its block points to
// agi guide, and config.json has one automatic entry of it, at user scope.
func (in *realInstall) wantGuide(step string) {
	in.t.Helper()
	skill, err := os.ReadFile(filepath.Join(in.home, ".claude", "skills", "agi", "SKILL.md"))
	if err != nil {
		in.t.Fatal(err)
	}
	if want := in.agi("guide"); !bytes.Equal(skill, want) {
		in.t.Fatalf("after %s: the guide skill is not the text of agi guide", step)
	}
	instructions, err := os.ReadFile(filepath.Join(in.home, ".claude", "CLAUDE.md"))
	if err != nil {
		in.t.Fatal(err)
	}
	if !bytes.Contains(instructions, []byte("agi guide")) {
		in.t.Fatalf("after %s: ~/.claude/CLAUDE.md does not point to agi guide", step)
	}
	var doc struct {
		Catalog []struct {
			Item      string   `json:"item"`
			Project   *string  `json:"project"`
			Automatic bool     `json:"automatic"`
			Runtimes  []string `json:"runtimes"`
		} `json:"catalog"`
	}
	if err := json.Unmarshal(in.config(), &doc); err != nil {
		in.t.Fatal(err)
	}
	var guides []int
	for i, e := range doc.Catalog {
		if e.Item == "guide" {
			guides = append(guides, i)
		}
	}
	if len(guides) != 1 {
		in.t.Fatalf("after %s: config.json has %d guide entries, want 1", step, len(guides))
	}
	e := doc.Catalog[guides[0]]
	if e.Project != nil || !e.Automatic || len(e.Runtimes) != 1 || e.Runtimes[0] != "claude" {
		in.t.Fatalf("after %s: the guide entry is %+v, want automatic, user scope, runtimes [claude]", step, e)
	}
}

func (in *realInstall) receipt() []byte {
	in.t.Helper()
	data, err := os.ReadFile(filepath.Join(in.bin, "agi.receipt.json"))
	if err != nil {
		in.t.Fatal(err)
	}
	return data
}

func (in *realInstall) wantReceipt(step string, want []byte) {
	in.t.Helper()
	if got := in.receipt(); !bytes.Equal(got, want) {
		in.t.Fatalf("after %s: the receipt is\n%s\nwant\n%s", step, got, want)
	}
}

func (in *realInstall) config() []byte {
	in.t.Helper()
	data, err := os.ReadFile(filepath.Join(in.configDir, "agent-config", "config.json"))
	if err != nil {
		in.t.Fatal(err)
	}
	return data
}

func (in *realInstall) wantConfig(step string, want []byte) {
	in.t.Helper()
	if got := in.config(); !bytes.Equal(got, want) {
		in.t.Fatalf("after %s: config.json is\n%s\nwant\n%s", step, got, want)
	}
}
