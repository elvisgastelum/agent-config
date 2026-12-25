package install_test

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/selfupdate"
	"github.com/elvisgastelum/agent-config/tools/releaseserver"
)

type receipt struct {
	Schema      int    `json:"schema"`
	Method      string `json:"method"`
	Channel     string `json:"channel"`
	ChannelName string `json:"channel_name"`
	Line        string `json:"line"`
	Version     string `json:"version"`
	Repo        string `json:"repo"`
	Asset       string `json:"asset"`
	SHA256      string `json:"sha256"`
	Signature   string `json:"signature"`
}

func (r *rig) receipt() receipt {
	r.t.Helper()
	data, err := os.ReadFile(filepath.Join(r.binDir(), "agi.receipt.json"))
	if err != nil {
		r.t.Fatalf("read receipt: %v", err)
	}
	var rc receipt
	if err := json.Unmarshal(data, &rc); err != nil {
		r.t.Fatalf("receipt is not JSON: %v\n%s", err, data)
	}
	return rc
}

func parseJSON(t *testing.T, stdout string) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(stdout))
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("stdout is not a JSON object: %v\n%s", err, stdout)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		t.Fatalf("stdout has more than one JSON value:\n%s", stdout)
	}
	return doc
}

func TestStableHappyPath(t *testing.T) {
	t.Parallel()
	d := buildDist(t, tv("0.30.0"))
	r := newRig(t, serve(t, d, true).URL)

	res := r.run()
	r.assertOK(res)
	if res.stdout != "" {
		t.Errorf("stdout = %q, want empty", res.stdout)
	}
	if got := r.agiVersion(); got != tv("0.30.0") {
		t.Errorf("agi --version = %q", got)
	}
	r.assertAliases()
	rc := r.receipt()
	if rc.Schema != 1 || rc.Method != "install.sh" || rc.Channel != "stable" || rc.Version != tv("0.30.0") ||
		rc.Repo != repoStable || rc.Signature != "none" {
		t.Errorf("receipt = %+v", rc)
	}
	if rc.SHA256 != d.sha[rc.Asset] || rc.SHA256 == "" {
		t.Errorf("receipt sha256 %q, want %q", rc.SHA256, d.sha[rc.Asset])
	}
	for _, want := range []string{"only the SHA-256 checksum was verified", "is not on your PATH"} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, res.stderr)
		}
	}
}

func TestNoStableRelease(t *testing.T) {
	t.Parallel()
	r := newRig(t, serveListing(t, "v"+tv("0.30.0-dev.1")))
	r.assertFailed(r.run(), "no stable agi release exists yet in "+repoStable+"; run with --channel development to install the newest development release")
	r.assertNothingInstalled()
}

func TestNoReleaseForChannel(t *testing.T) {
	t.Parallel()
	listings := map[string][]string{
		"main":  {"v0.50.0-alpha.1", "v0.40.0-gueyp.1", "v0.40.0-gueyp.dev.1"},
		"gueyp": {"v0.50.0-alpha.1", "v0.40.0", "v0.40.0-dev.1", "v0.40.0-exp.1"},
	}
	for _, line := range []string{"main", "gueyp"} {
		for _, ch := range []string{"development", "experimental"} {
			t.Run(line+" "+ch, func(t *testing.T) {
				t.Parallel()
				r := newRigLine(t, serveListing(t, listings[line]...), line)
				r.assertFailed(r.run("--channel", ch), "no "+ch+" agi release for the "+line+" line exists yet in "+repoStable)
				r.assertNothingInstalled()
			})
		}
	}
}

func TestPreJSON(t *testing.T) {
	t.Parallel()
	d := buildDist(t, tv("0.30.0-dev.1"))
	r := newRig(t, serveRepos(t, map[string][]repoRelease{repoStable: {{d, false}}}, nil))

	res := r.run("--pre", "--json")
	r.assertOK(res)
	doc := parseJSON(t, res.stdout)
	for k, want := range map[string]any{
		"ok": true, "action": "install", "channel": "pre", "channel_name": "development", "line": defaultLine,
		"version": tv("0.30.0-dev.1"), "repo": repoStable, "signature": "none",
	} {
		if doc[k] != want {
			t.Errorf("%s = %v, want %v", k, doc[k], want)
		}
	}
	if aliases, _ := doc["aliases"].([]any); len(aliases) != 2 {
		t.Errorf("aliases = %v, want 2 paths", doc["aliases"])
	}
	if got := r.agiVersion(); got != tv("0.30.0-dev.1") {
		t.Errorf("agi --version = %q", got)
	}
}

// mainFixtureTags is a mixed release list: TypeScript, stable, dev, exp, gueyp
// and tags no channel of the main line accepts.
var mainFixtureTags = []string{
	"v0.29.0", "v0.30.0", "v0.31.0", "v0.31.1-dev.1", "v0.32.0-dev.2", "v0.32.0-dev.10",
	"v0.31.5-exp.1", "v0.33.0-exp.3", "v0.40.0-gueyp.1", "v0.40.0-gueyp.dev.1",
	"v0.40.0-gueyp.exp.1", "v0.50.0-alpha.1", "v0.50.0-rc.1", "v0.34.0-dev",
}

// gueypFixtureTags is the gueyp-line counterpart: TypeScript, gueyp stable,
// development and experimental, and tags no channel of the gueyp line accepts
// (main forms included).
var gueypFixtureTags = []string{
	"v0.29.0", "v0.30.0-gueyp.1", "v0.31.0-gueyp.1", "v0.31.1-gueyp.dev.1", "v0.32.0-gueyp.dev.2",
	"v0.32.0-gueyp.dev.10", "v0.31.5-gueyp.exp.1", "v0.33.0-gueyp.exp.3", "v0.40.0", "v0.40.0-dev.1",
	"v0.40.0-exp.1", "v0.50.0-alpha.1", "v0.50.0-rc.1", "v0.34.0-gueyp.dev",
}

type selectionCase struct {
	name string
	tags []string
	args []string
	want string // version, or "" for a failure
}

// TestChannelSelection picks the tag of every channel from a fixture listing,
// through --dry-run --json, on each release line.
func TestChannelSelection(t *testing.T) {
	t.Parallel()
	mainOnly := []string{"v0.40.0-gueyp.1", "v0.40.0-gueyp.dev.1", "v0.40.0-gueyp.exp.1", "v0.50.0-alpha.1", "v0.50.0-rc.1"}
	gueypOnly := []string{"v0.40.0", "v0.40.0-dev.1", "v0.40.0-exp.1", "v0.50.0-alpha.1", "v0.50.0-rc.1"}
	tables := map[string][]selectionCase{
		"main": {
			{"stable default", mainFixtureTags, nil, "0.31.0"},
			{"stable flag", mainFixtureTags, []string{"--channel", "stable"}, "0.31.0"},
			{"development", mainFixtureTags, []string{"--channel", "development"}, "0.32.0-dev.10"},
			{"development equals form", mainFixtureTags, []string{"--channel=development"}, "0.32.0-dev.10"},
			{"pre", mainFixtureTags, []string{"--pre"}, "0.32.0-dev.10"},
			{"experimental", mainFixtureTags, []string{"--channel", "experimental"}, "0.33.0-exp.3"},
			{"development takes a newer stable", []string{"v0.32.0", "v0.32.0-dev.5"}, []string{"--pre"}, "0.32.0"},
			{"experimental takes a newer stable", []string{"v0.32.0", "v0.32.0-exp.5"}, []string{"--channel", "experimental"}, "0.32.0"},
			{"dev and exp never mix", []string{"v0.30.0", "v0.34.0-exp.1"}, []string{"--pre"}, "0.30.0"},
			{"gueyp-only stable", mainOnly, nil, ""},
			{"gueyp-only development", mainOnly, []string{"--pre"}, ""},
			{"gueyp-only experimental", mainOnly, []string{"--channel", "experimental"}, ""},
			{"snapshot versions are never picked", []string{"v0.30.0-0.snapshot+abc", "v0.30.0+snapshot.abc"}, []string{"--pre"}, ""},
		},
		"gueyp": {
			{"stable default", gueypFixtureTags, nil, "0.31.0-gueyp.1"},
			{"stable flag", gueypFixtureTags, []string{"--channel", "stable"}, "0.31.0-gueyp.1"},
			{"development", gueypFixtureTags, []string{"--channel", "development"}, "0.32.0-gueyp.dev.10"},
			{"development equals form", gueypFixtureTags, []string{"--channel=development"}, "0.32.0-gueyp.dev.10"},
			{"pre", gueypFixtureTags, []string{"--pre"}, "0.32.0-gueyp.dev.10"},
			{"experimental", gueypFixtureTags, []string{"--channel", "experimental"}, "0.33.0-gueyp.exp.3"},
			// -gueyp.M outranks -gueyp.dev.N and -gueyp.exp.N of the same version, unlike plain semver, in any listing order.
			{"development takes the stable of the same version", []string{"v0.32.0-gueyp.1", "v0.32.0-gueyp.dev.5"}, []string{"--pre"}, "0.32.0-gueyp.1"},
			{"development takes the stable of the same version listed last", []string{"v0.32.0-gueyp.dev.5", "v0.32.0-gueyp.1"}, []string{"--pre"}, "0.32.0-gueyp.1"},
			{"experimental takes the stable of the same version", []string{"v0.32.0-gueyp.1", "v0.32.0-gueyp.exp.5"}, []string{"--channel", "experimental"}, "0.32.0-gueyp.1"},
			{"experimental takes the stable of the same version listed last", []string{"v0.32.0-gueyp.exp.5", "v0.32.0-gueyp.1"}, []string{"--channel", "experimental"}, "0.32.0-gueyp.1"},
			{"development takes a newer dev", []string{"v0.32.0-gueyp.2", "v0.32.1-gueyp.dev.1"}, []string{"--pre"}, "0.32.1-gueyp.dev.1"},
			{"development takes the highest stable of the same version", []string{"v0.32.0-gueyp.2", "v0.32.0-gueyp.dev.5", "v0.32.0-gueyp.10"}, []string{"--pre"}, "0.32.0-gueyp.10"},
			{"development takes a newer stable", []string{"v0.33.0-gueyp.1", "v0.32.0-gueyp.dev.5"}, []string{"--pre"}, "0.33.0-gueyp.1"},
			{"experimental takes a newer stable", []string{"v0.33.0-gueyp.1", "v0.32.0-gueyp.exp.5"}, []string{"--channel", "experimental"}, "0.33.0-gueyp.1"},
			{"stable ignores a newer dev", []string{"v0.30.0-gueyp.1", "v0.34.0-gueyp.dev.1"}, nil, "0.30.0-gueyp.1"},
			{"dev never takes an exp", []string{"v0.30.0-gueyp.1", "v0.34.0-gueyp.exp.1"}, []string{"--pre"}, "0.30.0-gueyp.1"},
			{"exp never takes a dev", []string{"v0.30.0-gueyp.1", "v0.34.0-gueyp.dev.1"}, []string{"--channel", "experimental"}, "0.30.0-gueyp.1"},
			{"main-only stable", gueypOnly, nil, ""},
			{"main-only development", gueypOnly, []string{"--pre"}, ""},
			{"main-only experimental", gueypOnly, []string{"--channel", "experimental"}, ""},
			{"snapshot versions are never picked", []string{"v0.30.0-gueyp.1-0.snapshot+abc", "v0.30.0-gueyp.1+snapshot.abc", "v0.30.0-0.snapshot+abc"}, []string{"--pre"}, ""},
		},
	}
	for _, line := range []string{"main", "gueyp"} {
		for _, tc := range tables[line] {
			t.Run(line+" "+tc.name, func(t *testing.T) {
				t.Parallel()
				r := newRigLine(t, serveListing(t, tc.tags...), line)
				res := r.run(append([]string{"--dry-run", "--json"}, tc.args...)...)
				if tc.want == "" {
					r.assertFailed(res, "agi release")
					return
				}
				r.assertOK(res)
				doc := parseJSON(t, res.stdout)
				if doc["version"] != tc.want || doc["repo"] != repoStable || doc["line"] != line {
					t.Errorf("doc = %v, want version %s", doc, tc.want)
				}
			})
		}
	}
}

// TestPreMatchesDevelopment installs through --pre and --channel development
// and compares the receipts.
func TestPreMatchesDevelopment(t *testing.T) {
	t.Parallel()
	d := buildDist(t, tv("0.30.0-dev.1"))
	url := serveRepos(t, map[string][]repoRelease{repoStable: {{d, false}}}, nil)
	var raws []string
	for _, args := range [][]string{{"--pre"}, {"--channel", "development"}} {
		r := newRig(t, url)
		r.assertOK(r.run(args...))
		rc := r.receipt()
		if rc.Channel != "pre" || rc.ChannelName != "development" || rc.Line != defaultLine {
			t.Errorf("%v: receipt = %+v", args, rc)
		}
		raws = append(raws, installedAt.ReplaceAllString(r.rawReceipt(), ""))
	}
	if raws[0] != raws[1] {
		t.Errorf("receipts differ:\n%s\n%s", raws[0], raws[1])
	}
}

var installedAt = regexp.MustCompile(`"installed_at": "[^"]*"`)

func (r *rig) rawReceipt() string {
	r.t.Helper()
	data, err := os.ReadFile(filepath.Join(r.binDir(), "agi.receipt.json"))
	if err != nil {
		r.t.Fatalf("read receipt: %v", err)
	}
	return string(data)
}

func TestChannelUsageErrors(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"pre and channel", []string{"--pre", "--channel", "development"}, "give only one of --channel and --pre"},
		{"channel and pre", []string{"--channel", "stable", "--pre"}, "give only one of --channel and --pre"},
		{"two channels", []string{"--channel", "stable", "--channel=experimental"}, "give only one of --channel and --pre"},
		{"two pre", []string{"--pre", "--pre"}, "give only one of --channel and --pre"},
		{"unknown", []string{"--channel", "nightly"}, "unknown channel: nightly (want stable, development or experimental)"},
		{"case sensitive", []string{"--channel=Stable"}, "unknown channel: Stable (want stable, development or experimental)"},
		{"legacy name is not a channel", []string{"--channel", "pre"}, "unknown channel: pre (want stable, development or experimental)"},
		{"missing value", []string{"--channel"}, "--channel needs a value"},
		{"empty value", []string{"--channel="}, "--channel needs a value"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, serveListing(t, "v0.30.0"))
			r.assertFailed(r.run(tc.args...), tc.want)
			r.assertNothingInstalled()
		})
	}
}

func TestReceiptLayout(t *testing.T) {
	t.Parallel()
	r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
	r.assertOK(r.run())
	ver := regexp.QuoteMeta(tv("0.30.0"))
	want := regexp.MustCompile(`^\{\n` +
		`  "schema": 1,\n` +
		`  "method": "install\.sh",\n` +
		`  "channel": "stable",\n` +
		`  "channel_name": "stable",\n` +
		`  "line": "` + defaultLine + `",\n` +
		`  "version": "` + ver + `",\n` +
		`  "repo": "elvisgastelum/agent-config",\n` +
		`  "asset": "agent-config_` + ver + `_[a-z]+_[a-z0-9]+\.tar\.gz",\n` +
		`  "sha256": "[0-9a-f]{64}",\n` +
		`  "signature": "none",\n` +
		`  "installed_at": "\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ"\n` +
		`\}\n$`)
	if raw := r.rawReceipt(); !want.MatchString(raw) {
		t.Errorf("receipt layout differs:\n%s", raw)
	}
}

// TestReceiptParity reads the written receipt with the Go binary's reader.
func TestReceiptParity(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, version string
		args          []string
		channel, line string
	}{
		{"stable", tv("0.30.0"), nil, "stable", defaultLine},
		{"development", tv("0.30.0-dev.1"), []string{"--pre"}, "development", defaultLine},
		{"experimental", tv("0.30.0-exp.1"), []string{"--channel", "experimental"}, "experimental", defaultLine},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := buildDist(t, tc.version)
			r := newRig(t, serveRepos(t, map[string][]repoRelease{repoStable: {{d, tc.channel == "stable"}}}, nil))
			r.assertOK(r.run(tc.args...))
			got, err := selfupdate.ReadReceipt(filepath.Join(r.binDir(), "agi.receipt.json"))
			if err != nil {
				t.Fatalf("ReadReceipt: %v", err)
			}
			if got.ChannelName != tc.channel || got.Line != tc.line || got.Version != tc.version || got.Repo != repoStable {
				t.Errorf("receipt = %+v", got)
			}
		})
	}
}

func TestTypeScriptTagsIgnored(t *testing.T) {
	t.Parallel()
	url := serveRepos(t, map[string][]repoRelease{repoStable: nil}, map[string]string{
		"/repos/" + repoStable + "/releases": `[{"tag_name":"v0.26.3","prerelease":false,"body":"x, \"tag_name\": \"v9.9.9\", y"}]`,
	})
	r := newRig(t, url)
	r.assertFailed(r.run(), "--channel development")
	r.assertNothingInstalled()
}

func TestChecksumFailures(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, want string
		mutate     func([]sumEntry) []sumEntry
	}{
		{"mismatch", "checksum mismatch", func(s []sumEntry) []sumEntry {
			for i := range s {
				s[i].hash = strings.Repeat("0", 64)
			}
			return s
		}},
		{"asset missing", "nothing was installed", func([]sumEntry) []sumEntry { return nil }},
		{"duplicate entry", "no single valid entry", func(s []sumEntry) []sumEntry { return append(s, s...) }},
		{"crlf line endings", "no single valid entry", func(s []sumEntry) []sumEntry {
			for i := range s {
				s[i].name += "\r"
			}
			return s
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, serve(t, buildDist(t, tv("0.30.0"), tc.mutate), true).URL)
			r.assertFailed(r.run(), tc.want)
			r.assertNothingInstalled()
		})
	}
}

// The signing identity patterns install.sh's line_identity_regex prints.
const (
	identityRegexMain  = `^https://github\.com/elvisgastelum/agent-config/\.github/workflows/release\.yml@refs/heads/main$`
	identityRegexNext  = `^https://github\.com/elvisgastelum/agent-config/\.github/workflows/release\.yml@refs/heads/(main|next)$`
	identityRegexGueyp = `^https://github\.com/elvisgastelum/agent-config/\.github/workflows/release\.yml@refs/heads/gueyp$`
)

// numberedPre is a release the next branch signs: -dev.N or -exp.N.
var numberedPre = regexp.MustCompile(`^\d+\.\d+\.\d+-(dev|exp)\.\d+$`)

// identityRegexFor is the signing identity pattern of a version on a line.
func identityRegexFor(line, version string) string {
	switch {
	case line == "gueyp":
		return identityRegexGueyp
	case numberedPre.MatchString(version):
		return identityRegexNext
	}
	return identityRegexMain
}

// identityNameFor is the signer the verification log lines name.
func identityNameFor(line, version string) string {
	switch {
	case line == "gueyp":
		return "release.yml@refs/heads/gueyp"
	case numberedPre.MatchString(version):
		return "release.yml@refs/heads/main or next"
	}
	return "release.yml@refs/heads/main"
}

func TestSignatures(t *testing.T) {
	t.Parallel()
	t.Run("cosign fails", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
		r.addCosign(1)
		r.assertFailed(r.run(), "signature verification")
		r.assertNothingInstalled()
	})
	t.Run("cosign passes", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
		r.addCosign(0)
		res := r.run()
		r.assertOK(res)
		if sig := r.receipt().Signature; sig != "cosign" {
			t.Errorf("receipt signature = %q", sig)
		}
		if want := "verifying the signature of checksums.txt with cosign (identity " + identityNameFor(defaultLine, tv("0.30.0")) + ")"; !strings.Contains(res.stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, res.stderr)
		}
		log := r.cosignLog()
		for _, want := range []string{
			"--certificate-identity-regexp " + identityRegexFor(defaultLine, tv("0.30.0")),
			"--certificate-oidc-issuer https://token.actions.githubusercontent.com",
			"--bundle",
		} {
			if !strings.Contains(log, want) {
				t.Errorf("cosign log lacks %q:\n%s", want, log)
			}
		}
	})
	t.Run("require signature without tools", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
		res := r.run("--require-signature")
		r.assertFailed(res, "--require-signature")
		r.assertNothingInstalled()
	})
}

func TestUnsupportedPlatform(t *testing.T) {
	t.Parallel()
	cases := []struct{ os, arch, want string }{
		{"FreeBSD", "x86_64", "unsupported OS"},
		{"Linux", "riscv64", "unsupported architecture"},
	}
	for _, tc := range cases {
		t.Run(tc.os+"/"+tc.arch, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
			res := r.runEnv([]string{"FAKE_OS=" + tc.os, "FAKE_ARCH=" + tc.arch})
			r.assertFailed(res, tc.want)
			r.assertNothingInstalled()
		})
	}
	t.Run("Darwin/arm64 installs", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
		r.assertOK(r.runEnv([]string{"FAKE_OS=Darwin", "FAKE_ARCH=arm64"}))
		if got := r.receipt().Asset; got != "agent-config_"+tv("0.30.0")+"_darwin_arm64.tar.gz" {
			t.Errorf("asset = %q", got)
		}
	})
}

func TestReplaceExisting(t *testing.T) {
	t.Parallel()
	r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
	r.assertOK(r.run())
	if got := r.agiVersion(); got != tv("0.30.0") {
		t.Fatalf("first install: %q", got)
	}

	r.url = serve(t, buildDist(t, tv("0.30.1")), true).URL
	for i := 0; i < 2; i++ {
		r.assertOK(r.run())
		if got := r.agiVersion(); got != tv("0.30.1") {
			t.Errorf("run %d: agi --version = %q", i, got)
		}
		if v := r.receipt().Version; v != tv("0.30.1") {
			t.Errorf("run %d: receipt version = %q", i, v)
		}
		r.assertAliases()
	}
}

func TestDryRun(t *testing.T) {
	t.Parallel()
	r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
	res := r.run("--dry-run", "--json")
	r.assertOK(res)
	doc := parseJSON(t, res.stdout)
	if doc["dry_run"] != true || doc["version"] != tv("0.30.0") {
		t.Errorf("doc = %v", doc)
	}
	if _, err := os.Stat(r.binDir()); !os.IsNotExist(err) {
		t.Errorf("bin dir exists after dry run (err %v)", err)
	}
}

type pinCase struct {
	version, channel, name string
	args                   []string
}

func TestPins(t *testing.T) {
	t.Parallel()
	t.Run("AGI_VERSION pre-release", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, serve(t, buildDist(t, tv("0.30.0-dev.1")), false).URL)
		r.assertOK(r.runEnv([]string{"AGI_VERSION=" + tv("0.30.0-dev.1")}))
		if rc := r.receipt(); rc.Repo != repoStable || rc.Channel != "pre" || rc.ChannelName != "development" {
			t.Errorf("receipt = %+v", rc)
		}
	})
	pins := map[string][]pinCase{
		"main": {
			{"0.32.0-exp.1", "pre", "experimental", nil},
			{"0.32.0-dev.1", "pre", "development", nil},
			{"0.32.0-alpha.1", "pre", "development", nil},
			{"0.32.0-exp.beta", "pre", "development", nil},
			{"0.32.0-rc.1-exp.2", "pre", "development", nil},
			{"0.32.0", "stable", "stable", nil},
			{"0.32.0+snapshot.abc", "stable", "stable", nil},
			{"0.32.0-exp.1", "pre", "development", []string{"--pre"}},
			{"0.32.0", "pre", "experimental", []string{"--channel", "experimental"}},
		},
		"gueyp": {
			{"0.32.0-gueyp.1", "stable", "stable", nil},
			{"0.32.0-gueyp.dev.1", "pre", "development", nil},
			{"0.32.0-gueyp.exp.1", "pre", "experimental", nil},
			{"0.32.0-gueyp.exp.1", "pre", "development", []string{"--pre"}},
			{"0.32.0-gueyp.1", "pre", "experimental", []string{"--channel", "experimental"}},
			// A main-form pre-release is no gueyp tag: the shape rule decides.
			{"0.32.0-exp.1", "pre", "experimental", nil},
			{"0.32.0-dev.1", "pre", "development", nil},
			{"0.32.0", "stable", "stable", nil},
		},
	}
	for _, line := range []string{"main", "gueyp"} {
		for _, p := range pins[line] {
			t.Run(line+" pin "+p.version+" "+strings.Join(p.args, " "), func(t *testing.T) {
				t.Parallel()
				// The pin never lists releases: the server holds only the tag.
				r := newRigLine(t, serveRepos(t, map[string][]repoRelease{repoStable: {{buildDist(t, p.version), false}}}, map[string]string{
					"/repos/" + repoStable + "/releases": "[]",
				}), line)
				r.assertOK(r.run(append([]string{"--version", p.version}, p.args...)...))
				rc := r.receipt()
				if rc.Version != p.version || rc.Repo != repoStable || rc.Channel != p.channel || rc.ChannelName != p.name || rc.Line != line {
					t.Errorf("receipt = %+v", rc)
				}
			})
		}
	}
	t.Run("pin whose signature fails is not installed", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, serve(t, buildDist(t, tv("0.40.0-dev.1")), false).URL)
		r.addCosign(1)
		r.assertFailed(r.run("--version", tv("0.40.0-dev.1")), "signature verification")
		r.assertNothingInstalled()
	})
	t.Run("--version stable", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
		r.assertOK(r.run("--version", tv("0.30.0")))
		if rc := r.receipt(); rc.Repo != repoStable || rc.Version != tv("0.30.0") {
			t.Errorf("receipt = %+v", rc)
		}
	})
	for _, v := range []string{"0.26.0", "x;y"} {
		t.Run("rejects "+v, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
			res := r.run("--version", v)
			if res.code == 0 {
				t.Errorf("exit 0, want failure")
			}
			r.assertNothingInstalled()
		})
	}
}

// TestSignerIdentityByLine pins the security property of a release line: it
// accepts only the signing identities of its own branches, and next only for
// -dev.N and -exp.N, through cosign and through gh.
func TestSignerIdentityByLine(t *testing.T) {
	t.Parallel()
	type tc struct {
		name, version, signer string
		ok                    bool
	}
	tables := map[string][]tc{
		"main": {
			{"main-signed", "0.30.0", "main", true},
			{"next-signed dev", "0.30.0-dev.1", "next", true},
			{"next-signed exp", "0.30.0-exp.1", "next", true},
			{"main-signed dev", "0.30.0-dev.1", "main", true},
			// next never signs a stable release, nor any form but -dev.N and -exp.N.
			{"next-signed stable", "0.30.0", "next", false},
			{"next-signed rc", "0.30.0-rc.1", "next", false},
			{"next-signed stable with build metadata", "0.30.0+dev.1", "next", false},
			{"gueyp-signed", "0.30.0", "gueyp", false},
			{"gueyp-signed pre-release", "0.30.0-dev.1", "gueyp", false},
		},
		"gueyp": {
			{"gueyp-signed", "0.30.0-gueyp.1", "gueyp", true},
			{"gueyp-signed dev", "0.30.0-gueyp.dev.1", "gueyp", true},
			{"main-signed gueyp tag", "0.30.0-gueyp.1", "main", false},
			{"next-signed gueyp tag", "0.30.0-gueyp.1", "next", false},
			{"main-signed gueyp dev tag", "0.30.0-gueyp.dev.1", "main", false},
			{"main-signed main-form pin", "0.30.0", "main", false},
			{"next-signed main-form pin", "0.30.0-dev.1", "next", false},
		},
	}
	for _, line := range []string{"main", "gueyp"} {
		for _, tool := range []string{"cosign", "gh"} {
			for _, c := range tables[line] {
				t.Run(line+" "+tool+" "+c.name, func(t *testing.T) {
					t.Parallel()
					d := buildDistSigned(t, c.version, c.signer)
					r := newRigLine(t, serve(t, d, false).URL, line)
					var wantFlag string
					if tool == "cosign" {
						r.addCosign(0)
						wantFlag = "--certificate-identity-regexp "
					} else {
						r.addGh(0, 0)
						wantFlag = "--cert-identity-regex "
					}
					res := r.run("--version", c.version)
					log := r.readLog(r.cosign)
					if tool == "gh" {
						log = r.readLog(r.ghLog)
					}
					if want := wantFlag + identityRegexFor(line, c.version); !strings.Contains(log, want) {
						t.Errorf("%s log lacks %q:\n%s", tool, want, log)
					}
					if c.ok {
						r.assertOK(res)
						if sig := r.receipt().Signature; sig != tool {
							t.Errorf("receipt signature = %q, want %s", sig, tool)
						}
						return
					}
					want := "signature verification of checksums.txt failed"
					if tool == "gh" {
						want = "attestation verification"
					}
					r.assertFailed(res, want)
					r.assertNothingInstalled()
				})
			}
		}
	}
}

func TestUninstall(t *testing.T) {
	t.Parallel()
	t.Run("after install", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
		r.assertOK(r.run())
		res := r.run("--uninstall", "--json")
		r.assertOK(res)
		if doc := parseJSON(t, res.stdout); doc["action"] != "uninstall" || doc["ok"] != true {
			t.Errorf("doc = %v", doc)
		}
		r.assertNothingInstalled()
	})
	t.Run("without receipt", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
		if err := os.MkdirAll(r.binDir(), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(r.binDir(), "agi"), []byte("not ours"), 0o755)
		res := r.run("--uninstall")
		r.assertFailed(res, "no install.sh receipt")
		if !r.installed("agi") {
			t.Errorf("agi was removed")
		}
	})
}

func TestForeignAliasKept(t *testing.T) {
	t.Parallel()
	r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
	if err := os.MkdirAll(r.binDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(r.binDir(), "agent-config")
	writeFile(t, foreign, []byte("ts wrapper"), 0o755)

	res := r.run()
	r.assertOK(res)
	if data, _ := os.ReadFile(foreign); string(data) != "ts wrapper" {
		t.Errorf("foreign alias changed: %q", data)
	}
	if !strings.Contains(res.stderr, "left it in place") {
		t.Errorf("stderr lacks warning:\n%s", res.stderr)
	}
	if target, err := os.Readlink(filepath.Join(r.binDir(), "model-ladder")); err != nil || target != "agi" {
		t.Errorf("model-ladder target %q (err %v)", target, err)
	}
}

func TestBaseURLGuard(t *testing.T) {
	t.Parallel()
	r := newRig(t, "http://example.com:80")
	if res := r.run(); res.code == 0 {
		t.Errorf("exit 0, want failure; stderr:\n%s", res.stderr)
	}
	r.assertNothingInstalled()
}

func TestSemverCmp(t *testing.T) {
	t.Parallel()
	requireTools(t)
	src, err := os.ReadFile(scriptPath(t))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(src), "\n"), "\n")
	if last := lines[len(lines)-1]; last != `main "$@"` {
		t.Fatalf("last line of install.sh = %q, want main \"$@\"", last)
	}
	lib := filepath.Join(t.TempDir(), "lib.sh")
	writeFile(t, lib, []byte(strings.Join(lines[:len(lines)-1], "\n")+"\n"), 0o644)

	cases := []struct{ a, b, want string }{
		{"0.30.0", "0.30.0-alpha.1", "1"},
		{"0.30.0-alpha.2", "0.30.0-alpha.10", "-1"},
		{"0.30.0-beta.1", "0.30.0-alpha.9", "1"},
		{"0.30.0-alpha", "0.30.0-alpha.1", "-1"},
		{"0.30.0-1", "0.30.0-alpha", "-1"},
		{"0.30.0-1e3", "0.30.0-2e0", "-1"},
		{"0.30.0-alpha.1", "0.30.0-0", "1"},
		{"0.30.0+x", "0.30.0", "0"},
		{"0.10.0", "0.9.0", "1"},
		{"1.0.0", "0.99.99", "1"},
	}
	for _, tc := range cases {
		t.Run(tc.a+" vs "+tc.b, func(t *testing.T) {
			t.Parallel()
			out, err := exec.Command("sh", "-c", `. "$1"; semver_cmp "$2" "$3"`, "sh", lib, tc.a, tc.b).Output()
			if err != nil {
				t.Fatalf("semver_cmp: %v", err)
			}
			if got := strings.TrimSpace(string(out)); got != tc.want {
				t.Errorf("semver_cmp %s %s = %s, want %s", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

// installLib writes install.sh minus its last line (the main call) to a temp
// file that a test can source to call one function.
func installLib(t *testing.T) string {
	t.Helper()
	src, err := os.ReadFile(scriptPath(t))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(src), "\n"), "\n")
	if last := lines[len(lines)-1]; last != `main "$@"` {
		t.Fatalf("last line of install.sh = %q, want main \"$@\"", last)
	}
	lib := filepath.Join(t.TempDir(), "lib.sh")
	writeFile(t, lib, []byte(strings.Join(lines[:len(lines)-1], "\n")+"\n"), 0o644)
	return lib
}

func TestLineKind(t *testing.T) {
	t.Parallel()
	requireTools(t)
	lib := installLib(t)

	cases := []struct{ line, version, want string }{
		{"main", "0.30.0", "stable"},
		{"main", "0.30.0-dev.1", "development"},
		{"main", "0.30.0-exp.12", "experimental"},
		{"main", "0.30.0-gueyp.1", ""},
		{"main", "0.30.0-gueyp.dev.1", ""},
		{"main", "0.30.0-gueyp.exp.1", ""},
		{"main", "0.30.0-dev", ""},
		{"main", "0.30.0-dev.01", ""},
		{"main", "0.30.0+abc", ""},
		{"main", "0.30.0-alpha.1", ""},
		{"gueyp", "0.30.0-gueyp.1", "stable"},
		{"gueyp", "0.30.0-gueyp.dev.3", "development"},
		{"gueyp", "0.30.0-gueyp.exp.12", "experimental"},
		{"gueyp", "0.30.0", ""},
		{"gueyp", "0.30.0-dev.1", ""},
		{"gueyp", "0.30.0-exp.1", ""},
		{"gueyp", "0.30.0-gueyp", ""},
		{"gueyp", "0.30.0-gueyp.dev", ""},
		{"gueyp", "0.30.0-gueyp.01", ""},
		{"gueyp", "0.30.0-gueyp.dev.01", ""},
		{"gueyp", "0.30.0-gueyp.exp.01", ""},
		{"gueyp", "0.30.0-gueyp.1+abc", ""},
		{"other", "0.30.0", ""},
		{"Main", "0.30.0", ""},
		{"", "0.30.0", ""},
	}
	for _, tc := range cases {
		t.Run(tc.line+" "+tc.version, func(t *testing.T) {
			t.Parallel()
			out, err := exec.Command("sh", "-c", `. "$1"; line_kind "$2" "$3"`, "sh", lib, tc.line, tc.version).Output()
			if err != nil {
				t.Fatalf("line_kind: %v", err)
			}
			if got := string(out); got != tc.want {
				t.Errorf("line_kind %q %q = %q, want %q", tc.line, tc.version, got, tc.want)
			}
		})
	}
}

func TestLineIdentityRegex(t *testing.T) {
	t.Parallel()
	requireTools(t)
	lib := installLib(t)

	const prefix = "https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/"
	identities := []string{"main", "next", "gueyp"}
	for _, tc := range []struct {
		line, version string
		matching      []string
	}{
		{"main", "0.31.0", []string{"main"}},
		{"main", "0.31.0-dev.1", []string{"main", "next"}},
		{"main", "0.31.0-exp.12", []string{"main", "next"}},
		{"main", "0.31.0-rc.1", []string{"main"}},
		{"main", "0.31.0-dev", []string{"main"}},
		{"main", "0.31.0-dev.01", []string{"main"}},
		{"main", "0.31.0+dev.1", []string{"main"}},
		{"main", "0.31.0-gueyp.dev.1", []string{"main"}},
		{"main", "", []string{"main"}},
		{"gueyp", "0.31.0-gueyp.1", []string{"gueyp"}},
		{"gueyp", "0.31.0-dev.1", []string{"gueyp"}},
	} {
		line, matching := tc.line, tc.matching
		t.Run(line+" "+tc.version, func(t *testing.T) {
			t.Parallel()
			out, err := exec.Command("sh", "-c", `. "$1"; line_identity_regex "$2" "$3"`, "sh", lib, line, tc.version).Output()
			if err != nil {
				t.Fatalf("line_identity_regex %s: %v", line, err)
			}
			re := string(out)
			for _, id := range identities {
				err := exec.Command("sh", "-c", `printf '%s\n' "$1" | grep -Eq "$2"`, "sh", prefix+id, re).Run()
				if got, wantMatch := err == nil, slices.Contains(matching, id); got != wantMatch {
					t.Errorf("regex of %s matches %s = %v, want %v", line, id, got, wantMatch)
				}
			}
			for _, id := range []string{"main/x", "gueyp-x", "xmain", "maint"} {
				if exec.Command("sh", "-c", `printf '%s\n' "$1" | grep -Eq "$2"`, "sh", prefix+id, re).Run() == nil {
					t.Errorf("regex of %s matches %s, want anchored", line, id)
				}
			}
		})
	}

	t.Run("unknown line", func(t *testing.T) {
		t.Parallel()
		cmd := exec.Command("sh", "-c", `. "$1"; line_identity_regex "$2" "$3"`, "sh", lib, "other", "0.31.0")
		out, err := cmd.Output()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Fatalf("line_identity_regex other: err = %v, want exit 1", err)
		}
		if len(out) != 0 {
			t.Errorf("line_identity_regex other printed %q, want nothing", out)
		}
	})
}

func TestShellcheck(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("no shell on windows")
	}
	path, err := exec.LookPath("shellcheck")
	if err != nil {
		t.Skip("shellcheck not found on PATH")
	}
	out, err := exec.Command(path, "-s", "sh", scriptPath(t)).CombinedOutput()
	if err != nil {
		t.Errorf("shellcheck: %v\n%s", err, out)
	}
}

func TestChecksumBinaryMarker(t *testing.T) {
	t.Parallel()
	r := newRig(t, serve(t, buildDist(t, tv("0.30.0"), func(s []sumEntry) []sumEntry {
		for i := range s {
			s[i].hash = strings.ToUpper(s[i].hash)
			s[i].name = "*" + s[i].name
		}
		return s
	}), true).URL)
	r.assertOK(r.run())
	if rc := r.receipt(); rc.SHA256 != strings.ToLower(rc.SHA256) || rc.SHA256 == "" {
		t.Errorf("receipt sha256 = %q", rc.SHA256)
	}
}

func TestOldCosignFallsBack(t *testing.T) {
	t.Parallel()
	r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
	r.addCosignVersion("v2.4.1", 0)
	res := r.run()
	r.assertOK(res)
	if !strings.Contains(res.stderr, "not v3 or later") {
		t.Errorf("stderr lacks cosign warning:\n%s", res.stderr)
	}
	if sig := r.receipt().Signature; sig != "none" {
		t.Errorf("receipt signature = %q, want none", sig)
	}
	if log := r.readLog(r.cosign); log != "" {
		t.Errorf("verify-blob was called:\n%s", log)
	}
}

func TestGhAttestation(t *testing.T) {
	t.Parallel()
	t.Run("signed in passes", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
		r.addGh(0, 0)
		res := r.run()
		r.assertOK(res)
		if sig := r.receipt().Signature; sig != "gh" {
			t.Errorf("receipt signature = %q", sig)
		}
		if want := "with gh (identity " + identityNameFor(defaultLine, tv("0.30.0")) + ")"; !strings.Contains(res.stderr, "verifying the build attestation of ") || !strings.Contains(res.stderr, want) {
			t.Errorf("stderr lacks the gh verification line ending %q:\n%s", want, res.stderr)
		}
		log := r.readLog(r.ghLog)
		for _, want := range []string{
			"attestation verify",
			"--bundle",
			"--repo elvisgastelum/agent-config",
			"--cert-identity-regex " + identityRegexFor(defaultLine, tv("0.30.0")),
			"--cert-oidc-issuer https://token.actions.githubusercontent.com",
		} {
			if !strings.Contains(log, want) {
				t.Errorf("gh log lacks %q:\n%s", want, log)
			}
		}
	})
	t.Run("signed in fails", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
		r.addGh(0, 1)
		r.assertFailed(r.run(), "attestation verification")
		r.assertNothingInstalled()
	})
	t.Run("not signed in", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
		r.addGh(1, 0)
		res := r.run()
		r.assertOK(res)
		if !strings.Contains(res.stderr, "not signed in") {
			t.Errorf("stderr lacks warning:\n%s", res.stderr)
		}
		if sig := r.receipt().Signature; sig != "none" {
			t.Errorf("receipt signature = %q", sig)
		}
		if log := r.readLog(r.ghLog); log != "" {
			t.Errorf("attestation verify was called:\n%s", log)
		}
	})
	t.Run("not signed in with require-signature", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
		r.addGh(1, 0)
		r.assertFailed(r.run("--require-signature"), "--require-signature")
		r.assertNothingInstalled()
	})
}

func TestWgetFetcher(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("wget"); err != nil {
		t.Skip("wget not found on PATH")
	}
	r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
	r.noCurl = true
	res := r.run()
	r.assertOK(res)
	if !strings.Contains(res.stderr, "wget cannot refuse a redirect") {
		t.Errorf("stderr lacks wget warning:\n%s", res.stderr)
	}
	if got := r.agiVersion(); got != tv("0.30.0") {
		t.Errorf("agi --version = %q", got)
	}
}

// proxyRig is a rig with AGI_RELEASE_BASE_URL unset whose curl reaches srv.
func proxyRig(t *testing.T, srv *releaseserver.Server) *rig {
	t.Helper()
	r := newRig(t, srv.URL)
	r.noBase = true
	r.addCurlProxy(srv.URL)
	return r
}

func isListing(path string) bool {
	return strings.Contains(path, "/repos/") && strings.HasSuffix(path, "/releases")
}

// assertAuth checks that every release listing request carries wantListing and
// every other request carries wantOther, and that both kinds were seen.
func assertAuth(t *testing.T, srv *releaseserver.Server, wantListing, wantOther string) {
	t.Helper()
	listings, others := 0, 0
	for _, req := range srv.Requests() {
		if isListing(req.Path) {
			listings++
			if req.Authorization != wantListing {
				t.Errorf("listing %s Authorization = %q, want %q", req.Path, req.Authorization, wantListing)
			}
			continue
		}
		others++
		if req.Authorization != wantOther {
			t.Errorf("request %s Authorization = %q, want %q", req.Path, req.Authorization, wantOther)
		}
	}
	if listings == 0 || others == 0 {
		t.Errorf("saw %d listing and %d other requests, want at least one of each: %+v", listings, others, srv.Requests())
	}
}

func assertNoToken(t *testing.T, res result, token string) {
	t.Helper()
	if strings.Contains(res.stdout+res.stderr, token) {
		t.Errorf("output contains the token:\n%s\n%s", res.stdout, res.stderr)
	}
}

func TestTokenSentOnlyToAPIListing(t *testing.T) {
	t.Parallel()
	srv := serve(t, buildDist(t, tv("0.30.0")), true)
	r := proxyRig(t, srv)
	res := r.runEnv([]string{"GH_TOKEN=ghp_testtoken123"})
	r.assertOK(res)
	assertAuth(t, srv, "Bearer ghp_testtoken123", "")
	assertNoToken(t, res, "ghp_testtoken123")
}

func TestGithubTokenFallback(t *testing.T) {
	t.Parallel()
	srv := serve(t, buildDist(t, tv("0.30.0")), true)
	r := proxyRig(t, srv)
	res := r.runEnv([]string{"GITHUB_TOKEN=ghp_fallback456"})
	r.assertOK(res)
	assertAuth(t, srv, "Bearer ghp_fallback456", "")
	assertNoToken(t, res, "ghp_fallback456")
}

func TestGhTokenWinsOverGithubToken(t *testing.T) {
	t.Parallel()
	srv := serve(t, buildDist(t, tv("0.30.0")), true)
	r := proxyRig(t, srv)
	res := r.runEnv([]string{"GH_TOKEN=ghp_first", "GITHUB_TOKEN=ghp_second"})
	r.assertOK(res)
	assertAuth(t, srv, "Bearer ghp_first", "")
	assertNoToken(t, res, "ghp_first")
	assertNoToken(t, res, "ghp_second")
}

func TestTokenWithBadCharactersIgnored(t *testing.T) {
	t.Parallel()
	srv := serve(t, buildDist(t, tv("0.30.0")), true)
	r := proxyRig(t, srv)
	res := r.runEnv([]string{"GH_TOKEN=ghp_bad\ntoken"})
	r.assertOK(res)
	if !strings.Contains(res.stderr, "GH_TOKEN/GITHUB_TOKEN has unexpected characters") {
		t.Errorf("stderr missing bad-character warning:\n%s", res.stderr)
	}
	assertAuth(t, srv, "", "")
	assertNoToken(t, res, "ghp_bad")
}

func TestNoTokenNoAuthorization(t *testing.T) {
	t.Parallel()
	srv := serve(t, buildDist(t, tv("0.30.0")), true)
	r := proxyRig(t, srv)
	r.assertOK(r.run())
	assertAuth(t, srv, "", "")
}

func TestTokenNotSentToReleaseBase(t *testing.T) {
	t.Parallel()
	srv := serve(t, buildDist(t, tv("0.30.0")), true)
	r := newRig(t, srv.URL)
	res := r.runEnv([]string{"GH_TOKEN=ghp_testtoken123"})
	r.assertOK(res)
	for _, req := range srv.Requests() {
		if req.Authorization != "" {
			t.Errorf("request %s carried Authorization %q", req.Path, req.Authorization)
		}
	}
	if len(srv.Requests()) == 0 {
		t.Error("server saw no requests")
	}
	assertNoToken(t, res, "ghp_testtoken123")
}

func TestRejectedTokenFallsBackAnonymously(t *testing.T) {
	t.Parallel()
	srv := releaseserver.StartT(t, releaseserver.Options{Dir: buildDist(t, tv("0.30.0")).dir, Stable: true, RejectAuth: true})
	r := proxyRig(t, srv)
	res := r.runEnv([]string{"GH_TOKEN=ghp_testtoken123"})
	r.assertOK(res)
	if !strings.Contains(res.stderr, "GitHub rejected GH_TOKEN/GITHUB_TOKEN") {
		t.Errorf("stderr lacks the rejected-token warning:\n%s", res.stderr)
	}
	assertNoToken(t, res, "ghp_testtoken123")
	withAuth, without := 0, 0
	for _, req := range srv.Requests() {
		if !isListing(req.Path) {
			continue
		}
		if req.Authorization != "" {
			withAuth++
		} else {
			without++
		}
	}
	if withAuth == 0 || without == 0 {
		t.Errorf("listing requested %d times with and %d without Authorization: %+v", withAuth, without, srv.Requests())
	}
}

func TestTokenNotInXtrace(t *testing.T) {
	t.Parallel()
	srv := serve(t, buildDist(t, tv("0.30.0")), true)
	r := proxyRig(t, srv)
	r.xtrace = true
	res := r.runEnv([]string{"GH_TOKEN=ghp_testtoken123"})
	r.assertOK(res)
	assertNoToken(t, res, "ghp_testtoken123")
	if !strings.Contains(res.stderr, "+ ") {
		t.Errorf("stderr has no xtrace output:\n%s", res.stderr)
	}
}

func TestAgiSymlink(t *testing.T) {
	t.Parallel()
	t.Run("symlink is replaced", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
		if err := os.MkdirAll(r.binDir(), 0o755); err != nil {
			t.Fatal(err)
		}
		const wrapper = "#!/bin/sh\necho typescript\n"
		target := filepath.Join(t.TempDir(), "ts-agi")
		writeFile(t, target, []byte(wrapper), 0o755)
		agi := filepath.Join(r.binDir(), "agi")
		if err := os.Symlink(target, agi); err != nil {
			t.Fatal(err)
		}

		res := r.run()
		r.assertOK(res)
		if info, err := os.Lstat(agi); err != nil || !info.Mode().IsRegular() {
			t.Errorf("agi is not a regular file (err %v)", err)
		}
		if got := r.agiVersion(); got != tv("0.30.0") {
			t.Errorf("agi --version = %q", got)
		}
		if data, _ := os.ReadFile(target); string(data) != wrapper {
			t.Errorf("symlink target changed: %q", data)
		}
		if !strings.Contains(res.stderr, "replacing the symlink") {
			t.Errorf("stderr lacks warning:\n%s", res.stderr)
		}
	})
	t.Run("directory is refused", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
		agi := filepath.Join(r.binDir(), "agi")
		if err := os.MkdirAll(agi, 0o755); err != nil {
			t.Fatal(err)
		}
		res := r.run()
		if res.code == 0 {
			t.Errorf("exit 0, want failure; stderr:\n%s", res.stderr)
		}
		if info, err := os.Lstat(agi); err != nil || !info.IsDir() {
			t.Errorf("agi directory changed (err %v)", err)
		}
		if r.installed("agi.receipt.json") {
			t.Errorf("receipt was written")
		}
	})
}

func TestBinDirGlobRejected(t *testing.T) {
	t.Parallel()
	r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
	res := r.run("--bin-dir", filepath.Join(r.home, "b*n"))
	r.assertFailed(res, "must not contain")
	r.assertNothingInstalled()
}

// availableShells maps a shell name to its argv prefix; absent shells are nil.
func availableShells() map[string][]string {
	shells := map[string][]string{"sh": nil, "dash": nil, "busybox sh": nil}
	if p, err := exec.LookPath("sh"); err == nil {
		shells["sh"] = []string{p}
	}
	if p, err := exec.LookPath("dash"); err == nil {
		shells["dash"] = []string{p}
	}
	bb := paths.FromOS().Var("AGI_TEST_BUSYBOX")
	if bb == "" {
		bb, _ = exec.LookPath("busybox")
	}
	if bb != "" {
		if _, err := os.Stat(bb); err == nil {
			shells["busybox sh"] = []string{bb, "sh"}
		}
	}
	return shells
}

func TestShellMatrix(t *testing.T) {
	t.Parallel()
	shells := availableShells()
	for _, name := range []string{"sh", "dash", "busybox sh"} {
		argv := shells[name]
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if argv == nil {
				t.Skipf("%s not available", name)
			}
			t.Run("stable happy path", func(t *testing.T) {
				t.Parallel()
				r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
				r.shell = argv
				r.assertOK(r.run())
				if got := r.agiVersion(); got != tv("0.30.0") {
					t.Errorf("agi --version = %q", got)
				}
				r.assertAliases()
				if rc := r.receipt(); rc.Version != tv("0.30.0") || rc.Signature != "none" {
					t.Errorf("receipt = %+v", rc)
				}
			})
			t.Run("pre json", func(t *testing.T) {
				t.Parallel()
				r := newRig(t, serveRepos(t, map[string][]repoRelease{repoStable: {{buildDist(t, tv("0.30.0-dev.1")), false}}}, nil))
				r.shell = argv
				res := r.run("--pre", "--json")
				r.assertOK(res)
				doc := parseJSON(t, res.stdout)
				if doc["ok"] != true || doc["version"] != tv("0.30.0-dev.1") || doc["repo"] != repoStable {
					t.Errorf("doc = %v", doc)
				}
			})
			t.Run("checksum mismatch", func(t *testing.T) {
				t.Parallel()
				r := newRig(t, serve(t, buildDist(t, tv("0.30.0"), func(s []sumEntry) []sumEntry {
					for i := range s {
						s[i].hash = strings.Repeat("0", 64)
					}
					return s
				}), true).URL)
				r.shell = argv
				r.assertFailed(r.run(), "checksum mismatch")
				r.assertNothingInstalled()
			})
			t.Run("dry run", func(t *testing.T) {
				t.Parallel()
				r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
				r.shell = argv
				res := r.run("--dry-run", "--json")
				r.assertOK(res)
				if doc := parseJSON(t, res.stdout); doc["dry_run"] != true {
					t.Errorf("doc = %v", doc)
				}
				if _, err := os.Stat(r.binDir()); !os.IsNotExist(err) {
					t.Errorf("bin dir exists after dry run (err %v)", err)
				}
			})
			t.Run("uninstall", func(t *testing.T) {
				t.Parallel()
				r := newRig(t, serve(t, buildDist(t, tv("0.30.0")), true).URL)
				r.shell = argv
				r.assertOK(r.run())
				r.assertOK(r.run("--uninstall"))
				r.assertNothingInstalled()
			})
		})
	}
}

// TestDefaultLineIsGueyp pins the release line both installers of the gueyp
// branch ship: gueyp. The main line is installed by the installers of the main
// branch, or by a copy whose line assignment was changed on purpose
// (lineScript). install.ps1 is checked as text, because unit.ps1 needs
// PowerShell.
func TestDefaultLineIsGueyp(t *testing.T) {
	for file, assignment := range map[string]string{
		"install.sh":  `(?m)^\s*AGI_LINE=(.*?)\r?$`,
		"install.ps1": `(?m)^\s*\$script:AgiLine\s*=\s*(.*?)\r?$`,
	} {
		src, err := os.ReadFile(repoPath(file))
		if err != nil {
			t.Fatal(err)
		}
		found := regexp.MustCompile(assignment).FindAllSubmatch(src, -1)
		if len(found) != 1 {
			t.Errorf("%s assigns its release line %d times, want once", file, len(found))
			continue
		}
		if got := strings.Trim(string(found[0][1]), `"'`); got != "gueyp" {
			t.Errorf("%s installs the %q line by default, want gueyp", file, got)
		}
	}
}
