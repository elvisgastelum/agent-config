package selfupdate

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/sigstore/sigstore-go/pkg/testing/ca"

	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/startup"
	"github.com/elvisgastelum/agent-config/internal/verify"
	"github.com/elvisgastelum/agent-config/internal/version"
)

func spec(ver string) *relSpec { return &relSpec{version: ver} }

func TestStableHappyPath(t *testing.T) {
	skipWindows(t)
	url := newWorld(t, spec("0.31.0"), nil)
	in := newInstall(t, "0.30.0", ChannelStable)
	var steps []Step
	o := in.options(url)
	o.Progress = func(p Progress) { steps = append(steps, p.Step) }

	c := CheckForUpdate(context.Background(), o)
	if !c.Updatable || !c.Available || c.Latest != "0.31.0" || c.Repo != StableRepo {
		t.Fatalf("check = %+v", c)
	}
	if !strings.Contains(c.Warning, EnvBaseURL) {
		t.Fatalf("warning = %q", c.Warning)
	}
	if want := "update available: v0.30.0 -> v0.31.0 (stable, elvisgastelum/agent-config)"; c.Summary() != want {
		t.Fatalf("summary = %q", c.Summary())
	}
	res := Run(context.Background(), c, o)
	if res.Err != nil || !res.Updated || res.Warning != "" {
		t.Fatalf("run = %+v", res)
	}
	out, err := exec.Command(in.exe, "--version").Output()
	if err != nil || strings.TrimSpace(string(out)) != "0.31.0" {
		t.Fatalf("new agi prints %q, %v", out, err)
	}
	if got := readFile(t, res.Backup); got != oldBinary || !strings.HasPrefix(res.Backup, RestoreDir(*o.Env)) {
		t.Fatalf("backup %s = %q", res.Backup, got)
	}
	// The restore point is the only copy that stays.
	if _, err := os.Lstat(in.exe + ".old"); !os.IsNotExist(err) {
		t.Fatalf("agi.old exists: %v", err)
	}
	r, err := ReadReceipt(in.receipt)
	if err != nil {
		t.Fatal(err)
	}
	wantAsset := assetName("0.31.0", runtime.GOOS, runtime.GOARCH)
	if r.Version != "0.31.0" || r.Channel != ChannelStable || r.Repo != StableRepo || r.Asset != wantAsset ||
		r.Signature != "sigstore" || r.Method != "install.sh" || r.Schema != 1 {
		t.Fatalf("receipt = %+v", r)
	}
	assertNoTempDir(t, in.dir)
	wantSteps := []Step{StepDownload, StepVerify, StepExtract, StepSmokeTest, StepRestorePoint, StepSwap, StepReceipt}
	if !reflect.DeepEqual(steps, wantSteps) {
		t.Fatalf("steps = %v", steps)
	}
}

func TestStableReceiptSHAIsArchiveSHA(t *testing.T) {
	skipWindows(t)
	r := writeRelease(t, relSpec{version: "0.31.0"}, StableRepo)
	url := serveReleases(t, &r, nil)
	in := newInstall(t, "0.30.0", ChannelStable)
	o := in.options(url)
	c := CheckForUpdate(context.Background(), o)
	res := Run(context.Background(), c, o)
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	rec, err := ReadReceipt(in.receipt)
	if err != nil {
		t.Fatal(err)
	}
	if rec.SHA256 != r.archiveSHA {
		t.Fatalf("receipt sha = %s, archive sha = %s", rec.SHA256, r.archiveSHA)
	}
}

// archivedRepo is the archived pre-cutover repository. Self-update never
// lists it; old receipts may still name it.
const archivedRepo = "elvisgastelum/agent-config-binary"

func TestPreChannel(t *testing.T) {
	skipWindows(t)
	url := newWorld(t, spec("0.30.0"), spec("0.31.0-dev.1"))
	in := newInstall(t, "0.30.0", ChannelStable)
	o := in.options(url)
	o.Channel = ChannelPre
	c := CheckForUpdate(context.Background(), o)
	if !c.Updatable || !c.ChannelChanged || !c.Available || c.Latest != "0.31.0-dev.1" || c.Repo != Repo {
		t.Fatalf("check = %+v", c)
	}
	res := Run(context.Background(), c, o)
	if res.Err != nil || !res.Updated {
		t.Fatalf("run = %+v", res)
	}
	r, err := ReadReceipt(in.receipt)
	if err != nil {
		t.Fatal(err)
	}
	if r.Channel != ChannelPre || r.ChannelName != ChannelDevelopment || r.Line != version.LineMain ||
		r.Repo != Repo || r.Version != "0.31.0-dev.1" {
		t.Fatalf("receipt = %+v", r)
	}
	out, _ := exec.Command(in.exe, "--version").Output()
	if strings.TrimSpace(string(out)) != "0.31.0-dev.1" {
		t.Fatalf("agi prints %q", out)
	}
}

func TestPreChannelPrefersNewerStable(t *testing.T) {
	url := newWorld(t, spec("0.31.0"), spec("0.31.0-dev.1"))
	in := newInstall(t, "0.30.0", ChannelStable)
	o := in.options(url)
	o.Channel = ChannelPre
	c := CheckForUpdate(context.Background(), o)
	if !c.Updatable || c.Latest != "0.31.0" || c.Repo != StableRepo {
		t.Fatalf("check = %+v", c)
	}
}

func TestStableNeverTakesPrerelease(t *testing.T) {
	url := newWorld(t, spec("0.30.0"), spec("0.31.0-dev.1"))
	in := newInstall(t, "0.30.0", ChannelStable)
	c := CheckForUpdate(context.Background(), in.options(url))
	if !c.Updatable || c.Available || c.Latest != "0.30.0" {
		t.Fatalf("check = %+v", c)
	}
	if want := "up to date: v0.30.0 (stable)"; c.Summary() != want {
		t.Fatalf("summary = %q", c.Summary())
	}
}

func TestNoStableRelease(t *testing.T) {
	url := newWorld(t, nil, spec("0.31.0-dev.1"))
	in := newInstall(t, "0.30.0", ChannelStable)
	before := snapshot(t, in.dir)
	c := CheckForUpdate(context.Background(), in.options(url))
	if c.Updatable || !strings.Contains(c.Reason, "no stable agi release exists yet") || !strings.Contains(c.Reason, "--pre") {
		t.Fatalf("check = %+v", c)
	}
	sameSnapshot(t, before, snapshot(t, in.dir))
}

func TestUpToDate(t *testing.T) {
	skipWindows(t)
	url := newWorld(t, spec("0.30.0"), nil)
	in := newInstall(t, "0.30.0", ChannelStable)
	before := snapshot(t, in.dir)
	o := in.options(url)
	c := CheckForUpdate(context.Background(), o)
	if c.Available || c.NeedsRun() || !c.Updatable {
		t.Fatalf("check = %+v", c)
	}
	res := Run(context.Background(), c, o)
	if res.Err != nil || res.Updated {
		t.Fatalf("run = %+v", res)
	}
	sameSnapshot(t, before, snapshot(t, in.dir))
}

func TestChannelSwitchOnly(t *testing.T) {
	url := newWorld(t, spec("0.30.0"), nil)
	in := newInstall(t, "0.30.0", ChannelPre)
	o := in.options(url)
	o.Channel = ChannelStable
	c := CheckForUpdate(context.Background(), o)
	if !c.NeedsRun() || c.Available || !c.ChannelChanged {
		t.Fatalf("check = %+v", c)
	}
	res := Run(context.Background(), c, o)
	if res.Err != nil || res.Updated {
		t.Fatalf("run = %+v", res)
	}
	r, err := ReadReceipt(in.receipt)
	if err != nil {
		t.Fatal(err)
	}
	want := in.rec
	want.Channel, want.ChannelName, want.Line = ChannelStable, ChannelStable, version.LineMain
	if r != want {
		t.Fatalf("receipt = %+v, want %+v", r, want)
	}
	if got := readFile(t, in.exe); got != oldBinary {
		t.Fatalf("agi = %q", got)
	}
	if _, err := os.Lstat(in.exe + ".old"); !os.IsNotExist(err) {
		t.Fatalf("agi.old exists: %v", err)
	}
	assertNoTempDir(t, in.dir)
}

func TestDowngrade(t *testing.T) {
	skipWindows(t)
	url := newWorld(t, spec("0.34.0"), nil)
	in := newInstall(t, "0.35.0", ChannelStable)
	o := in.options(url)
	c := CheckForUpdate(context.Background(), o)
	if !c.Downgrade || c.Available || !strings.Contains(c.Summary(), "--force") {
		t.Fatalf("check = %+v, summary %q", c, c.Summary())
	}
	o.Force = true
	c = CheckForUpdate(context.Background(), o)
	if !c.Downgrade || !c.Available {
		t.Fatalf("forced check = %+v", c)
	}
	res := Run(context.Background(), c, o)
	if res.Err != nil || !res.Updated || res.Version != "0.34.0" {
		t.Fatalf("run = %+v", res)
	}
	r, _ := ReadReceipt(in.receipt)
	if r.Version != "0.34.0" {
		t.Fatalf("receipt = %+v", r)
	}
}

func TestTamperedReleaseIsRejected(t *testing.T) {
	skipWindows(t)
	for name, tp := range map[string]tamper{
		"archive": tamperArchive, "checksums": tamperChecksums, "bundle": tamperBundle, "identity": tamperIdentity,
	} {
		t.Run(name, func(t *testing.T) {
			url := newWorld(t, &relSpec{version: "0.31.0", tamper: tp}, nil)
			in := newInstall(t, "0.30.0", ChannelStable)
			before := snapshot(t, in.dir)
			o := in.options(url)
			c := CheckForUpdate(context.Background(), o)
			res := Run(context.Background(), c, o)
			if res.Err == nil || res.Updated || !strings.Contains(res.Message, "previous version is still installed") {
				t.Fatalf("run = %+v", res)
			}
			sameSnapshot(t, before, snapshot(t, in.dir))
			if got := readFile(t, in.exe); got != oldBinary {
				t.Fatalf("agi = %q", got)
			}
			if _, err := os.Lstat(in.exe + ".old"); !os.IsNotExist(err) {
				t.Fatalf("agi.old exists: %v", err)
			}
			assertNoTempDir(t, in.dir)
		})
	}
}

func TestRealVerifierFailsClosed(t *testing.T) {
	skipWindows(t)
	vs, err := ca.NewVirtualSigstore()
	if err != nil {
		t.Fatal(err)
	}
	url := newWorld(t, spec("0.31.0"), nil)
	in := newInstall(t, "0.30.0", ChannelStable)
	before := snapshot(t, in.dir)
	o := in.options(url)
	o.verifyChecksums = nil
	o.TrustedMaterial = vs
	c := CheckForUpdate(context.Background(), o)
	res := Run(context.Background(), c, o)
	if res.Err == nil || res.Updated {
		t.Fatalf("run = %+v", res)
	}
	sentinels := []error{
		verify.ErrInvalidBundle, verify.ErrMissingBundle, verify.ErrSignature, verify.ErrIdentityNotAllowed,
		verify.ErrMalformedChecksums,
	}
	found := false
	for _, s := range sentinels {
		if errors.Is(res.Err, s) {
			found = true
		}
	}
	if !found {
		t.Fatalf("error is not a verify sentinel: %v", res.Err)
	}
	sameSnapshot(t, before, snapshot(t, in.dir))
}

func TestSmokeTestFailure(t *testing.T) {
	skipWindows(t)
	url := newWorld(t, &relSpec{version: "0.31.0", script: "#!/bin/sh\necho 9.9.9\n"}, nil)
	in := newInstall(t, "0.30.0", ChannelStable)
	before := snapshot(t, in.dir)
	o := in.options(url)
	res := Run(context.Background(), CheckForUpdate(context.Background(), o), o)
	if res.Err == nil || res.Updated {
		t.Fatalf("run = %+v", res)
	}
	sameSnapshot(t, before, snapshot(t, in.dir))
}

func TestRollbackAfterSwap(t *testing.T) {
	skipWindows(t)
	script := "#!/bin/sh\ncase \"$0\" in *.agi-update-*) echo 0.31.0;; *) exit 1;; esac\n"
	url := newWorld(t, &relSpec{version: "0.31.0", script: script}, nil)
	in := newInstall(t, "0.30.0", ChannelStable)
	before := snapshot(t, in.dir)
	o := in.options(url)
	res := Run(context.Background(), CheckForUpdate(context.Background(), o), o)
	if res.Err == nil || res.Updated || res.Inconsistent {
		t.Fatalf("run = %+v", res)
	}
	if got := readFile(t, in.exe); got != oldBinary {
		t.Fatalf("agi = %q", got)
	}
	sameSnapshot(t, before, snapshot(t, in.dir))
}

func TestMethodFromPath(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	tests := []struct {
		exe  string
		env  map[string]string
		want Method
	}{
		{"/opt/homebrew/Cellar/agent-config/0.31.0/bin/agi", nil, MethodHomebrew},
		{"/home/linuxbrew/.linuxbrew/bin/agi", nil, MethodHomebrew},
		{"/opt/homebrew/bin/agi", nil, MethodHomebrew},
		{`C:/Users/x/scoop/apps/agent-config/current/agi.exe`, nil, MethodScoop},
		{"/home/u/gobin/agi", map[string]string{"GOBIN": "/home/u/gobin"}, MethodGoInstall},
		{"/home/u/gp/bin/agi", map[string]string{"GOPATH": "/home/u/gp"}, MethodGoInstall},
		{"/usr/local/bin/agi", map[string]string{"GOBIN": "/home/u/gobin", "GOPATH": "/home/u/gp"}, MethodUnknown},
	}
	for _, tc := range tests {
		if got := methodFromPath(filepath.FromSlash(tc.exe), env(tc.env)); got != tc.want {
			t.Errorf("methodFromPath(%q) = %s, want %s", tc.exe, got, tc.want)
		}
	}
}

func TestPackageManagedInstall(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Cellar", "agent-config", "1", "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "agi")
	if err := os.WriteFile(exe, []byte(oldBinary), 0o755); err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(filepath.Dir(filepath.Dir(dir)))
	before := snapshot(t, root)
	c := CheckForUpdate(context.Background(), Options{Executable: exe, Current: "0.30.0", BaseURL: "http://127.0.0.1:1"})
	if !c.PackageManaged() || c.Updatable || !strings.Contains(c.Summary(), "brew upgrade --cask elvisgastelum/tap/agent-config") {
		t.Fatalf("check = %+v, summary %q", c, c.Summary())
	}
	res := Run(context.Background(), c, Options{Executable: exe})
	if res.Err == nil || res.Updated {
		t.Fatalf("run = %+v", res)
	}
	sameSnapshot(t, before, snapshot(t, root))
}

func TestUnknownInstall(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "agi")
	if err := os.WriteFile(exe, []byte(oldBinary), 0o755); err != nil {
		t.Fatal(err)
	}
	c := CheckForUpdate(context.Background(), Options{Executable: exe, Current: "0.30.0"})
	if c.Updatable || !strings.Contains(c.Reason, "no install receipt") {
		t.Fatalf("check = %+v", c)
	}
}

func TestDetectIgnoresForeignReceipts(t *testing.T) {
	for name, r := range map[string]Receipt{
		"homebrew method": {Schema: 1, Method: "homebrew", Channel: ChannelStable},
		"schema 2":        {Schema: 2, Method: "install.sh", Channel: ChannelStable},
	} {
		t.Run(name, func(t *testing.T) {
			in := newInstall(t, "0.30.0", ChannelStable)
			if err := os.WriteFile(in.receipt, r.marshal(), 0o644); err != nil {
				t.Fatal(err)
			}
			got := Detect(in.exe, paths.FromOS())
			if got.Method != MethodUnknown || got.Receipt != nil || got.SelfManaged() {
				t.Fatalf("detect = %+v", got)
			}
		})
	}
}

func TestNewSource(t *testing.T) {
	for _, base := range []string{"http://example.com:80", "ftp://x", "http://127.0.0.1", "https://exa mple.com"} {
		if _, err := newSource(base, nil); err == nil {
			t.Errorf("newSource(%q) succeeded", base)
		}
	}
	for _, base := range []string{"https://example.com", "http://127.0.0.1:1234", "http://localhost:80/", ""} {
		if _, err := newSource(base, nil); err != nil {
			t.Errorf("newSource(%q): %v", base, err)
		}
	}
}

func assertNoTempDir(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".agi-update-") || strings.Contains(e.Name(), ".update-") {
			t.Fatalf("leftover %s", e.Name())
		}
	}
}

// A backup left by an earlier update survives a failed update.
func TestRollbackKeepsEarlierBackup(t *testing.T) {
	skipWindows(t)
	script := "#!/bin/sh\ncase \"$0\" in *.agi-update-*) echo 0.31.0;; *) exit 1;; esac\n"
	url := newWorld(t, &relSpec{version: "0.31.0", script: script}, nil)
	in := newInstall(t, "0.30.0", ChannelStable)
	if err := os.WriteFile(in.exe+".old", []byte("earlier-backup\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, in.dir)
	o := in.options(url)
	res := Run(context.Background(), CheckForUpdate(context.Background(), o), o)
	if res.Err == nil || res.Updated || res.Inconsistent {
		t.Fatalf("run = %+v", res)
	}
	sameSnapshot(t, before, snapshot(t, in.dir))
}

// Run checks a hand-built Check: the asset must be the release's own archive name.
func TestRunRejectsForeignAsset(t *testing.T) {
	skipWindows(t)
	url := newWorld(t, &relSpec{version: "0.31.0"}, nil)
	in := newInstall(t, "0.30.0", ChannelStable)
	before := snapshot(t, in.dir)
	o := in.options(url)
	c := CheckForUpdate(context.Background(), o)
	for _, mutate := range []func(*Check){
		func(c *Check) { c.Asset = "../escape.tar.gz" },
		func(c *Check) { c.Latest = "0.31.0/../x" },
	} {
		bad := c
		mutate(&bad)
		if res := Run(context.Background(), bad, o); res.Err == nil || res.Updated {
			t.Fatalf("run = %+v", res)
		}
	}
	sameSnapshot(t, before, snapshot(t, in.dir))
}

// A receipt that exists but cannot be used is named in the reason.
func TestBadReceiptReason(t *testing.T) {
	in := newInstall(t, "0.30.0", ChannelStable)
	if err := os.WriteFile(filepath.Join(in.dir, ReceiptName), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := CheckForUpdate(context.Background(), in.options("https://example.invalid"))
	if c.Updatable || !strings.Contains(c.Reason, "install receipt cannot be used") {
		t.Fatalf("check = %+v", c)
	}
}

// Switching to a channel whose newest release is older keeps the binary and names --force.
func TestChannelSwitchToOlderChannel(t *testing.T) {
	url := newWorld(t, spec("0.30.0"), spec("0.31.0-dev.1"))
	in := newInstall(t, "0.31.0-dev.1", ChannelPre)
	o := in.options(url)
	o.Channel = ChannelStable
	c := CheckForUpdate(context.Background(), o)
	if !c.NeedsRun() || c.Available || !c.Downgrade {
		t.Fatalf("check = %+v", c)
	}
	res := Run(context.Background(), c, o)
	if res.Err != nil || res.Updated || !strings.Contains(res.Message, "--force") {
		t.Fatalf("run = %+v", res)
	}
	if got := readFile(t, in.exe); got != oldBinary {
		t.Fatalf("agi = %q", got)
	}
}

func TestIdentitiesFor(t *testing.T) {
	M, G := version.LineMain, version.LineGueyp
	both := []string{verify.IdentityStable, verify.IdentityNext}
	for _, tc := range []struct {
		line, ver string
		want      []string // nil means refused
	}{
		{M, "0.31.0", []string{verify.IdentityStable}},
		{M, "0.31.0-dev.1", both},
		{M, "0.31.0-exp.1", both},
		{G, "0.31.0-gueyp.1", []string{verify.IdentityGueyp}},
		{G, "0.31.0-gueyp.dev.1", []string{verify.IdentityGueyp}},
		{G, "0.31.0-gueyp.exp.1", []string{verify.IdentityGueyp}},
		{M, "0.31.0-gueyp.1", nil},
		{M, "0.31.0-gueyp.exp.1", nil},
		{G, "0.31.0", nil},
		{G, "0.31.0-exp.1", nil},
		{M, "0.31.0-rc.1", nil},
		{M, "", nil},
		{"next", "0.31.0", nil},
	} {
		got, err := identitiesFor(Repo, tc.line, tc.ver)
		if !slices.Equal(got, tc.want) || (err != nil) != (tc.want == nil) {
			t.Errorf("identitiesFor(%s, %s, %q) = %q, %v, want %q", Repo, tc.line, tc.ver, got, err, tc.want)
		}
	}
	for _, repo := range []string{archivedRepo, "someone/else"} {
		if _, err := identitiesFor(repo, M, "0.31.0"); err == nil {
			t.Errorf("identitiesFor accepted %s", repo)
		}
	}
}

func TestNoWarningWithoutOverride(t *testing.T) {
	env := paths.New(map[string]string{}, paths.Posix(), nil)
	in := newInstall(t, "0.30.0", ChannelStable)
	o := Options{Executable: in.exe, Current: "0.30.0", Env: &env,
		HTTPClient: &http.Client{Transport: failTransport{}}}
	if c := CheckForUpdate(context.Background(), o); c.Warning != "" {
		t.Fatalf("warning = %q", c.Warning)
	}
}

type failTransport struct{}

func (failTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("offline")
}

// seedManifest saves a Go-era manifest (one record stamped ver) in the fake state folder.
func seedManifest(t *testing.T, env paths.Paths, ver string) {
	t.Helper()
	m := &manifest.Manifest{Records: []*manifest.Record{
		{Kind: manifest.KindFile, Runtime: "claude", Component: "c", Path: "/p", Label: "l", Version: &ver},
	}}
	if err := manifest.Save(env.StatePaths().Manifest, m); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateWarnsWhenMarkerCannotBeWritten(t *testing.T) {
	skipWindows(t)
	url := newWorld(t, spec("0.31.0"), nil)
	in := newInstall(t, "0.30.0", ChannelStable)
	o := in.options(url)
	seedInstalled(t, *o.Env, "0.30.0")
	if err := os.Mkdir(startup.MarkerPath(*o.Env), 0o755); err != nil {
		t.Fatal(err)
	}
	res := Run(context.Background(), CheckForUpdate(context.Background(), o), o)
	if res.Err != nil || !res.Updated {
		t.Fatalf("run = %+v", res)
	}
	if !strings.Contains(res.Warning, "could not record the re-apply of the installed items") {
		t.Fatalf("warning = %q", res.Warning)
	}
	out, err := exec.Command(in.exe, "--version").Output()
	if err != nil || strings.TrimSpace(string(out)) != "0.31.0" {
		t.Fatalf("new agi prints %q, %v", out, err)
	}
	r, err := ReadReceipt(in.receipt)
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != "0.31.0" {
		t.Fatalf("receipt = %+v", r)
	}
}

// The child of the re-apply gets startup.EnvRefresh beside the environment it would have anyway.
func TestReapplyMarksTheChild(t *testing.T) {
	skipWindows(t)
	exe := filepath.Join(t.TempDir(), "agi")
	script := "#!/bin/sh\necho \"note $* $" + startup.EnvRefresh + " $KEPT\"\n"
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KEPT", "process")
	env := paths.New(map[string]string{"KEPT": "captured"}, paths.Posix(), nil)
	for want, o := range map[string]Options{"captured": {Env: &env}, "process": {}} {
		notes, err := o.runReapply(context.Background(), exe)
		if err != nil || !slices.Equal(notes, []string{"install --yes 1 " + want}) {
			t.Errorf("notes = %q, %v", notes, err)
		}
	}
}

// A manifest without configured items, or none at all, leaves nothing to re-apply.
func TestUpdateWithoutItemsWritesNoMarker(t *testing.T) {
	skipWindows(t)
	for name, manifest := range map[string]bool{"no manifest": false, "no items": true} {
		t.Run(name, func(t *testing.T) {
			url := newWorld(t, spec("0.31.0"), nil)
			in := newInstall(t, "0.30.0", ChannelStable)
			o := in.options(url)
			if manifest {
				seedManifest(t, *o.Env, "0.30.0")
			}
			res := Run(context.Background(), CheckForUpdate(context.Background(), o), o)
			if res.Err != nil || !res.Updated || res.Reapplied || res.Warning != "" {
				t.Fatalf("run = %+v", res)
			}
			if _, err := os.Stat(startup.MarkerPath(*o.Env)); !os.IsNotExist(err) {
				t.Fatalf("marker written: %v", err)
			}
		})
	}
}

// oldStyleInstall is a pre-channel install as install.sh wrote it before the
// cutover: receipt repo archivedRepo, signature sigstore.
func oldStyleInstall(t *testing.T) installed {
	t.Helper()
	in := newInstall(t, "0.31.0-alpha.1", ChannelPre)
	in.rec.Repo, in.rec.Signature = archivedRepo, SignatureSigstore
	if err := os.WriteFile(in.receipt, in.rec.marshal(), 0o644); err != nil {
		t.Fatal(err)
	}
	return in
}

// updatePre runs a pre-channel check and update and returns the check and the
// rewritten receipt.
func updatePre(t *testing.T, in installed, url string) (Check, Receipt) {
	t.Helper()
	o := in.options(url)
	o.Channel = ChannelPre
	c := CheckForUpdate(context.Background(), o)
	res := Run(context.Background(), c, o)
	if res.Err != nil || !res.Updated {
		t.Fatalf("check = %+v, run = %+v", c, res)
	}
	r, err := ReadReceipt(in.receipt)
	if err != nil {
		t.Fatal(err)
	}
	return c, r
}

func TestPreChannelFollowsRepo(t *testing.T) {
	skipWindows(t)
	pairs := append(world(t, Repo, "0.31.0", "0.32.0-dev.1"), world(t, archivedRepo, "0.31.0-alpha.9")...)
	url := serveWorld(t, pairs...)
	in := newInstall(t, "0.30.0", ChannelStable)
	c, r := updatePre(t, in, url)
	if c.Latest != "0.32.0-dev.1" || c.Repo != Repo {
		t.Fatalf("check = %+v", c)
	}
	if r.Repo != Repo || r.Channel != ChannelPre || r.Version != "0.32.0-dev.1" {
		t.Fatalf("receipt = %+v", r)
	}
	out, _ := exec.Command(in.exe, "--version").Output()
	if strings.TrimSpace(string(out)) != "0.32.0-dev.1" {
		t.Fatalf("agi prints %q", out)
	}
}

func TestStableIgnoresPrereleaseAndLegacy(t *testing.T) {
	pairs := append(world(t, Repo, "0.31.0", "0.32.0-dev.1"), world(t, archivedRepo, "0.33.0-alpha.1")...)
	url := serveWorld(t, pairs...)
	in := newInstall(t, "0.30.0", ChannelStable)
	c := CheckForUpdate(context.Background(), in.options(url))
	if !c.Updatable || !c.Available || c.Latest != "0.31.0" || c.Repo != Repo {
		t.Fatalf("check = %+v", c)
	}
}

func TestOldStyleReceiptMovesToRepo(t *testing.T) {
	skipWindows(t)
	url := serveWorld(t, world(t, Repo, "0.31.0-dev.2")...)
	in := oldStyleInstall(t)
	c, r := updatePre(t, in, url)
	if c.Latest != "0.31.0-dev.2" || c.Repo != Repo {
		t.Fatalf("check = %+v", c)
	}
	if r.Repo != Repo || r.Channel != ChannelPre || r.Version != "0.31.0-dev.2" {
		t.Fatalf("receipt = %+v", r)
	}
}

// TestPreChannelWithOnlyArchivedReleases: the archived repository's releases
// never count, so a pre channel with none on Repo finds no release.
func TestPreChannelWithOnlyArchivedReleases(t *testing.T) {
	url := serveWorld(t, world(t, archivedRepo, "0.31.0-dev.2")...)
	in := oldStyleInstall(t)
	o := in.options(url)
	o.Channel = ChannelPre
	c := CheckForUpdate(context.Background(), o)
	if c.Updatable || c.Available || c.Repo != "" || !strings.Contains(c.Reason, "no development agi release for the main line exists yet in "+Repo) {
		t.Fatalf("check = %+v", c)
	}
}

// Development ignores the archived repo and tags that are not -dev.N (alpha, rc).
func TestDevelopmentIgnoresArchivedRepoAndOtherPrereleases(t *testing.T) {
	pairs := append(world(t, Repo, "0.30.0", "0.31.0-dev.1", "0.32.0-rc.1", "0.32.0-alpha.1"), world(t, archivedRepo, "0.33.0-alpha.1", "0.33.0-dev.5")...)
	url := serveWorld(t, pairs...)
	in := oldStyleInstall(t)
	o := in.options(url)
	o.Channel = ChannelPre
	c := CheckForUpdate(context.Background(), o)
	if !c.Updatable || c.Latest != "0.31.0-dev.1" || c.Repo != Repo {
		t.Fatalf("check = %+v", c)
	}
}

func TestUntaggedDevelopmentBuildCannotSelfUpdate(t *testing.T) {
	url := newWorld(t, spec("0.31.0"), nil)
	in := newInstall(t, "0.30.0-dev", ChannelStable)
	for line, cmd := range map[string]string{
		version.LineMain:  "curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh",
		version.LineGueyp: "curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/gueyp/install.sh | sh -s -- --channel experimental",
	} {
		o := in.options(url)
		o.line = line
		c := CheckForUpdate(context.Background(), o)
		if c.Updatable || !strings.Contains(c.Reason, "development build") || !strings.HasSuffix(c.Reason, "; install a release with: "+cmd) {
			t.Fatalf("%s: check = %+v", line, c)
		}
	}
}

func TestGueypLineFollowsGueypTags(t *testing.T) {
	url := serveWorld(t, world(t, Repo, "0.30.0", "0.31.0", "0.31.0-gueyp.1", "0.32.0-gueyp.dev.1")...)
	in := newInstall(t, "0.30.0-gueyp.1", ChannelStable)
	o := in.options(url)
	o.line = version.LineGueyp
	c := CheckForUpdate(context.Background(), o)
	if !c.Updatable || c.Latest != "0.31.0-gueyp.1" || c.Repo != Repo {
		t.Fatalf("check = %+v", c)
	}
}

// A beta build on the development channel is offered the stable of its own
// X.Y.Z and any -dev tag newer than it.
func TestPreChannelOffersStableOrDevOverBeta(t *testing.T) {
	for _, tag := range []string{"0.30.0", "0.30.0-dev.1"} {
		url := serveWorld(t, world(t, Repo, tag)...)
		in := newInstall(t, "0.30.0-beta.2", ChannelPre)
		c := CheckForUpdate(context.Background(), in.options(url))
		if !c.Updatable || !c.Available || c.Downgrade || c.Latest != tag {
			t.Fatalf("tag %s: check = %+v", tag, c)
		}
	}
}

// On the gueyp line the stable tag is a semver pre-release that sorts below
// -gueyp.dev.N, yet it is newer than a development build of the same X.Y.Z.
func TestGueypStableOfferedToDevelopmentFollower(t *testing.T) {
	url := serveWorld(t, world(t, Repo, "0.31.0-gueyp.dev.3", "0.31.0-gueyp.1")...)
	in := newInstall(t, "0.31.0-gueyp.dev.3", ChannelPre)
	o := in.options(url)
	o.line = version.LineGueyp
	c := CheckForUpdate(context.Background(), o)
	if !c.Updatable || !c.Available || c.Downgrade || c.Latest != "0.31.0-gueyp.1" {
		t.Fatalf("check = %+v", c)
	}
}

func TestRepoReleaseSignedByOtherLineIdentityIsRejected(t *testing.T) {
	skipWindows(t)
	rel := writeRelease(t, relSpec{version: "0.31.0-dev.2", tamper: tamperIdentity}, Repo)
	url := serveWorld(t, served{Repo, rel})
	in := oldStyleInstall(t)
	before := snapshot(t, in.dir)
	o := in.options(url)
	o.Channel = ChannelPre
	c := CheckForUpdate(context.Background(), o)
	if c.Repo != Repo || c.Latest != "0.31.0-dev.2" {
		t.Fatalf("check = %+v", c)
	}
	res := Run(context.Background(), c, o)
	if res.Err == nil || res.Updated {
		t.Fatalf("run = %+v", res)
	}
	sameSnapshot(t, before, snapshot(t, in.dir))
	if got := readFile(t, in.exe); got != oldBinary {
		t.Fatalf("agi = %q", got)
	}
}

// A -dev release signed from refs/heads/next verifies on the main line.
func TestRepoReleaseSignedByNextIdentityVerifies(t *testing.T) {
	skipWindows(t)
	rel := writeRelease(t, relSpec{version: "0.31.0-dev.2", signer: verify.IdentityNext}, Repo)
	url := serveWorld(t, served{Repo, rel})
	in := oldStyleInstall(t)
	o := in.options(url)
	o.Channel = ChannelPre
	o.line = version.LineMain
	c := CheckForUpdate(context.Background(), o)
	res := Run(context.Background(), c, o)
	if res.Err != nil || !res.Updated {
		t.Fatalf("run = %+v", res)
	}
}

// On the main line a release signed with the gueyp identity is rejected.
func TestMainLineRejectsGueypIdentity(t *testing.T) {
	skipWindows(t)
	rel := writeRelease(t, relSpec{version: "0.31.0-dev.2", signer: verify.IdentityGueyp}, Repo)
	url := serveWorld(t, served{Repo, rel})
	in := oldStyleInstall(t)
	o := in.options(url)
	o.Channel = ChannelPre
	o.line = version.LineMain
	c := CheckForUpdate(context.Background(), o)
	if res := Run(context.Background(), c, o); res.Err == nil || res.Updated {
		t.Fatalf("run = %+v", res)
	}
}

// A stable release signed from refs/heads/next is rejected on the main line:
// only the main branch signs stable releases.
func TestStableReleaseSignedByNextIdentityIsRejected(t *testing.T) {
	skipWindows(t)
	for _, channel := range []string{ChannelStable, ChannelDevelopment, ChannelExperimental} {
		url := newWorld(t, &relSpec{version: "0.31.0", signer: verify.IdentityNext}, nil)
		in := newInstall(t, "0.30.0", ChannelStable)
		before := snapshot(t, in.dir)
		o := in.options(url)
		o.Channel = channel
		c := CheckForUpdate(context.Background(), o)
		if !c.Available || c.Latest != "0.31.0" {
			t.Fatalf("%s: check = %+v", channel, c)
		}
		res := Run(context.Background(), c, o)
		if res.Err == nil || res.Updated || !strings.Contains(res.Err.Error(), "verification failed") {
			t.Fatalf("%s: run = %+v", channel, res)
		}
		sameSnapshot(t, before, snapshot(t, in.dir))
	}
}

// An update stays on the line of the running build, whatever newer release
// the other line has and whatever line the receipt names.
func TestUpdateStaysInsideTheBuildLine(t *testing.T) {
	skipWindows(t)
	M, G := version.LineMain, version.LineGueyp
	for _, tc := range []struct{ line, channel, current, want string }{
		{M, ChannelStable, "0.30.0", "0.31.0"},
		{M, ChannelDevelopment, "0.30.0", "0.32.0-dev.1"},
		{M, ChannelExperimental, "0.30.0", "0.32.0-exp.1"},
		{G, ChannelStable, "0.30.0-gueyp.1", "0.41.0-gueyp.1"},
		{G, ChannelDevelopment, "0.30.0-gueyp.1", "0.42.0-gueyp.dev.1"},
		{G, ChannelExperimental, "0.30.0-gueyp.1", "0.42.0-gueyp.exp.1"},
	} {
		for _, receiptLine := range []string{M, G} {
			t.Run(tc.line+"/"+tc.channel+"/receipt "+receiptLine, func(t *testing.T) {
				var pairs []served
				for _, v := range []string{"0.31.0", "0.32.0-dev.1", "0.32.0-exp.1"} {
					pairs = append(pairs, served{Repo, writeRelease(t, relSpec{version: v}, Repo)})
				}
				for _, v := range []string{"0.41.0-gueyp.1", "0.42.0-gueyp.dev.1", "0.42.0-gueyp.exp.1"} {
					pairs = append(pairs, served{Repo, writeRelease(t, relSpec{version: v, signer: verify.IdentityGueyp}, Repo)})
				}
				in := newInstall(t, tc.current, ChannelStable)
				rec := in.rec
				rec.follow(receiptLine, tc.channel)
				if err := writeReceipt(in.receipt, rec); err != nil {
					t.Fatal(err)
				}
				o := in.options(serveWorld(t, pairs...))
				if tc.line == G {
					o.line = G // the main line is the default of this build
				}
				c := CheckForUpdate(context.Background(), o)
				if !c.Available || c.Latest != tc.want {
					t.Fatalf("check = %+v, want %s", c, tc.want)
				}
				if res := Run(context.Background(), c, o); res.Err != nil || !res.Updated || res.Version != tc.want {
					t.Fatalf("run = %+v", res)
				}
				r, err := ReadReceipt(in.receipt)
				if err != nil || r.Line != tc.line || r.ChannelName != tc.channel || r.Version != tc.want {
					t.Fatalf("receipt = %+v, %v", r, err)
				}
			})
		}
	}
}

// An install agi cannot place gets the install one-liner of the binary's release line.
func TestUnknownInstallUpgradeCommandPerLine(t *testing.T) {
	old := version.Line
	t.Cleanup(func() { version.Line = old })
	for line, want := range map[string]string{
		version.LineMain:  "curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh",
		version.LineGueyp: "curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/gueyp/install.sh | sh -s -- --channel experimental",
	} {
		version.Line = line
		if got := (Install{Method: MethodUnknown}).UpgradeCommand(); got != want {
			t.Errorf("%s: UpgradeCommand() = %q, want %q", line, got, want)
		}
	}
}
