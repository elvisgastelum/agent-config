package selfupdate

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/selfupdate/sourcetest"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// branchInstall is a stable install of v0.34.0, and options for it that can run git and go. It works on
// Windows too.
func branchInstall(t *testing.T) (installed, Options) {
	t.Helper()
	dir := t.TempDir()
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	home := filepath.Join(dir, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	in := installed{dir: dir, exe: filepath.Join(dir, binaryName(runtime.GOOS)), receipt: filepath.Join(dir, ReceiptName)}
	in.rec = Receipt{
		Schema: 1, Method: "install.sh", Channel: ChannelStable, ChannelName: ChannelStable, Line: version.LineMain,
		Version: "0.34.0", Repo: Repo, Asset: assetName("0.34.0", runtime.GOOS, runtime.GOARCH),
		SHA256: strings.Repeat("ab", 32), Signature: SignatureSigstore, InstalledAt: "2026-01-01T00:00:00Z",
	}
	if err := os.WriteFile(in.exe, []byte(oldBinary), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(in.receipt, in.rec.marshal(), 0o644); err != nil {
		t.Fatal(err)
	}
	env := paths.New(sourcetest.Env(t, home), paths.Current(), nil)
	goBin := sourcetest.GoBinary(t)
	o := WithChecksumVerifier(Options{Executable: in.exe, Current: "0.34.0", Env: &env}, fakeVerify)
	o.lookPath = func(name string) (string, error) {
		if name == "go" {
			return goBin, nil
		}
		return exec.LookPath(name)
	}
	return in, o
}

// run checks and runs o and returns the options of the installed version.
func (i installed) run(t *testing.T, o Options) (Check, Options) {
	t.Helper()
	c := CheckForUpdate(context.Background(), o)
	if !c.Updatable || !c.Available {
		t.Fatalf("check = %+v", c)
	}
	res := Run(context.Background(), c, o)
	if res.Err != nil || !res.Updated || res.Version != c.Latest || res.Channel != c.Channel || res.Warning != "" {
		t.Fatalf("run = %+v", res)
	}
	if c.Build != nil && !strings.Contains(res.Message, "unsigned build of branch "+c.Build.Branch+" at commit "+c.Build.ShortCommit()) {
		t.Errorf("message = %q", res.Message)
	}
	o.Current, o.Branch, o.Checkout, o.Channel = res.Version, "", "", ""
	return c, o
}

// installSnapshot is snapshot without the home folder, where git and go keep files of their own.
func installSnapshot(t *testing.T, in installed) map[string]string {
	t.Helper()
	out := snapshot(t, in.dir)
	maps.DeleteFunc(out, func(name, _ string) bool { return strings.HasPrefix(filepath.ToSlash(name), "home/") })
	return out
}

func (i installed) readReceipt(t *testing.T) Receipt {
	t.Helper()
	r, err := ReadReceipt(i.receipt)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestBranchBuildFromACheckout(t *testing.T) {
	repo := sourcetest.New(t)
	head := repo.Head(t)
	// Only what is committed is built, and no hook of the checkout runs.
	repo.Write(t, "cmd/agi/main.go", "does not compile")
	repo.Write(t, "cmd/agi/new.go", "neither does this")
	for _, hook := range []string{"post-checkout", "post-index-change", "reference-transaction"} {
		repo.Write(t, ".git/hooks/"+hook, "#!/bin/sh\ntouch '"+filepath.ToSlash(repo.Dir)+"/hook-ran'\n")
		if err := os.Chmod(filepath.Join(repo.Dir, ".git", "hooks", hook), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	index := readFile(t, filepath.Join(repo.Dir, ".git", "index"))

	in, o := branchInstall(t)
	seedInstalled(t, *o.Env, "0.34.0")
	o.Branch, o.Checkout = sourcetest.Branch, repo.Dir
	// As in a git hook of another repository.
	env := sourcetest.Env(t, o.Env.Home())
	env["GIT_DIR"], env["GIT_INDEX_FILE"], env["GOFLAGS"], env["GOWORK"] = in.dir, "nowhere", "-tags=nope", "nowhere"
	p := paths.New(env, paths.Current(), nil)
	o.Env = &p
	var steps []Step
	o.Progress = func(p Progress) { steps = append(steps, p.Step) }

	c, o := in.run(t, o)
	want := BranchBuild{Branch: sourcetest.Branch, Checkout: repo.Dir, Commit: head}
	if *c.Build != want || c.Latest != "0.34.0+branch.g"+head[:12] || !c.ChannelChanged || c.Channel != config.ChannelBranch {
		t.Errorf("check = %+v, build %+v", c, *c.Build)
	}
	for _, s := range []string{"unsigned", head[:12], sourcetest.Branch, repo.Dir} {
		if !strings.Contains(c.Summary(), s) {
			t.Errorf("summary lacks %q: %s", s, c.Summary())
		}
	}
	if want := []Step{StepBuild, StepSmokeTest, StepRestorePoint, StepSwap, StepReceipt, StepReapply}; !slices.Equal(steps, want) {
		t.Errorf("steps = %v, want %v", steps, want)
	}
	sum, err := fileSHA256(in.exe)
	if err != nil {
		t.Fatal(err)
	}
	rec := in.readReceipt(t)
	wantRec := Receipt{Schema: 1, Method: "install.sh", Channel: ChannelStable, ChannelName: ChannelStable, Line: "main",
		Branch: sourcetest.Branch, Checkout: repo.Dir, Commit: head,
		Version: c.Latest, SHA256: sum, Signature: "unsigned", InstalledAt: rec.InstalledAt}
	if rec != wantRec {
		t.Errorf("receipt = %+v\nwant      %+v", rec, wantRec)
	}
	if got := readFile(t, filepath.Join(o.Env.Home(), "ran")); got != c.Latest+" main install --yes" {
		t.Errorf("re-apply ran %q", got)
	}
	if readFile(t, filepath.Join(repo.Dir, ".git", "index")) != index {
		t.Error("the index of the checkout changed")
	}
	if _, err := os.Stat(filepath.Join(repo.Dir, "hook-ran")); err == nil {
		t.Error("a hook of the checkout ran")
	}
	if left, _ := filepath.Glob(filepath.Join(in.dir, ".agi-update-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}

	// Without a new commit nothing is built; with one, a plain update builds the new head.
	if c := CheckForUpdate(context.Background(), o); !c.Updatable || c.NeedsRun() || !strings.HasPrefix(c.Summary(), "up to date: v"+rec.Version+" is the unsigned build of") {
		t.Errorf("check = %+v, summary %q", c, c.Summary())
	}
	repo.Git(t, "-c", "core.hooksPath=/dev/null", "checkout", "--quiet", "--force")
	if err := os.Remove(filepath.Join(repo.Dir, "cmd", "agi", "new.go")); err != nil {
		t.Fatal(err)
	}
	next := repo.Save(t)
	c = CheckForUpdate(context.Background(), o)
	if c.ChannelChanged {
		t.Errorf("a plain update changes the channel: %+v", c)
	}
	// The commit that was shown is the one that is built, also when the branch moves on.
	repo.Save(t)
	if res := Run(context.Background(), c, o); res.Err != nil || !res.Updated {
		t.Fatalf("run = %+v", res)
	}
	if rec := in.readReceipt(t); rec.Commit != next || rec.Version != "0.34.0+branch.g"+next[:12] || rec.Signature != SignatureUnsigned {
		t.Errorf("receipt = %+v, want commit %s", rec, next)
	}
	o.Current = c.Latest

	// The restore point holds the first build.
	rc := CheckRestore(o)
	if !rc.Restorable || rc.Point.Version != rec.Version || rc.Point.Channel != config.ChannelBranch {
		t.Fatalf("restore check = %+v", rc)
	}
	if res := Restore(context.Background(), rc, o); res.Err != nil || res.Version != rec.Version {
		t.Fatalf("restore = %+v", res)
	}
	if got := in.readReceipt(t); got != rec {
		t.Errorf("restored receipt = %+v, want %+v", got, rec)
	}
}

func TestBranchBuildFromTheManagedClone(t *testing.T) {
	repo := sourcetest.New(t)
	head := repo.Head(t)
	in, o := branchInstall(t)
	o = WithSourceRepository(o, repo.Dir)
	o.Branch = sourcetest.Branch
	c, o := in.run(t, o)
	rec := in.readReceipt(t)
	if c.Build.Commit != head || rec.Commit != head || rec.Checkout != "" || rec.Repo != Repo || rec.Signature != SignatureUnsigned {
		t.Errorf("receipt = %+v", rec)
	}
	if _, err := os.Stat(filepath.Join(o.Env.DataDir(), managedClone, "HEAD")); err != nil {
		t.Error(err)
	}

	// The branch is rewritten and a new release is in its history.
	repo.Git(t, "reset", "--quiet", "--hard", "main")
	repo.Git(t, "tag", "v0.35.0-dev.1")
	head = repo.Save(t)
	c, o = in.run(t, o)
	if rec := in.readReceipt(t); rec.Commit != head || rec.Version != "0.35.0-dev.1+branch.g"+head[:12] {
		t.Errorf("receipt = %+v, want %s", rec, head)
	}
	if c.ChannelChanged {
		t.Error("an update changed the channel")
	}

	// A branch whose name was a folder of the old one, one that is not there, and no connection.
	repo.Git(t, "switch", "--quiet", "main")
	repo.Git(t, "branch", "--quiet", "--delete", "--force", sourcetest.Branch)
	repo.Git(t, "branch", "feat")
	o.Branch = "feat"
	if c := CheckForUpdate(context.Background(), o); !c.Updatable {
		t.Errorf("check = %+v", c)
	}
	o.Branch = "gone"
	if c := CheckForUpdate(context.Background(), o); c.Updatable || !strings.Contains(c.Reason, "has no branch gone; list its branches with `git ls-remote --heads ") {
		t.Errorf("reason = %q", c.Reason)
	}
	o = WithSourceRepository(o, filepath.Join(in.dir, "offline"))
	o.Branch = "feat"
	if c := CheckForUpdate(context.Background(), o); c.Updatable || !strings.Contains(c.Reason, "check the connection, then run `agent-config self-update --branch feat`") {
		t.Errorf("reason = %q", c.Reason)
	}
}

// A git that was cut off can leave a lock in the managed clone; the reason names the folder.
func TestBranchCheckMeetsALock(t *testing.T) {
	repo := sourcetest.New(t)
	_, o := branchInstall(t)
	o = WithSourceRepository(o, repo.Dir)
	o.Branch = sourcetest.Branch
	if c := CheckForUpdate(context.Background(), o); !c.Updatable {
		t.Fatalf("check = %+v", c)
	}
	clone := filepath.Join(o.Env.DataDir(), managedClone)
	refs, err := filepath.Glob(filepath.Join(clone, "refs", "agi", "*"))
	if err != nil || len(refs) != 1 {
		t.Fatalf("refs = %q, %v", refs, err)
	}
	repo.Save(t)
	for _, lock := range []string{refs[0] + ".lock", filepath.Join(clone, "config.lock")} {
		if err := os.WriteFile(lock, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		c := CheckForUpdate(context.Background(), o)
		want := "in " + clone + ", or one was cut off: when none is running, delete that folder, then run `agent-config self-update --branch " + sourcetest.Branch + "`"
		if c.Updatable || !strings.Contains(c.Reason, want) {
			t.Errorf("%s: reason = %q", filepath.Base(lock), c.Reason)
		}
		if err := os.Remove(lock); err != nil {
			t.Fatal(err)
		}
	}
	if c := CheckForUpdate(context.Background(), o); !c.Updatable {
		t.Errorf("without a lock: %+v", c)
	}
}

// Going back to a release is verified like any update, whatever version the branch build has.
func TestLeaveABranchBuild(t *testing.T) {
	skipWindows(t)
	repo := sourcetest.New(t)
	repo.Git(t, "tag", "v0.35.0-dev.1")
	in, o := branchInstall(t)
	o.Branch, o.Checkout = sourcetest.Branch, repo.Dir
	_, o = in.run(t, o)
	built := in.readReceipt(t)

	o.Channel = ChannelStable
	for name, spec := range map[string]relSpec{
		"tampered":     {version: "0.34.0", tamper: tamperArchive},
		"other signer": {version: "0.34.0", tamper: tamperIdentity},
	} {
		o.BaseURL = newWorld(t, &spec, nil)
		c := CheckForUpdate(context.Background(), o)
		if res := Run(context.Background(), c, o); res.Err == nil || !strings.Contains(res.Err.Error(), "verification failed") || res.Channel != config.ChannelBranch {
			t.Errorf("%s: run = %+v", name, res)
		}
	}
	o.BaseURL = newWorld(t, &relSpec{version: "0.32.0"}, nil)
	if c := CheckForUpdate(context.Background(), o); c.Updatable || !strings.Contains(c.Reason, "older than v0.33.0") {
		t.Errorf("a release that loses settings: %+v", c)
	}
	if got := in.readReceipt(t); got != built {
		t.Errorf("receipt = %+v, want %+v", got, built)
	}

	o.BaseURL = newWorld(t, &relSpec{version: "0.34.0"}, nil)
	c, _ := in.run(t, o)
	if c.Build != nil || !strings.HasPrefix(c.Summary(), "switch from the build of branch feat/x to a release: v0.35.0-dev.1+branch.g") {
		t.Errorf("summary = %q", c.Summary())
	}
	rec := in.readReceipt(t)
	if rec.Branch != "" || rec.Checkout != "" || rec.Commit != "" || rec.Signature != SignatureSigstore || rec.Version != "0.34.0" || rec.ChannelName != ChannelStable {
		t.Errorf("receipt = %+v", rec)
	}
}

func TestBranchBuildThatDoesNotCompileChangesNothing(t *testing.T) {
	repo := sourcetest.New(t)
	repo.Write(t, "cmd/agi/main.go", "package main\n\nfunc main() { undefinedName() }\n")
	repo.Save(t)
	in, o := branchInstall(t)
	o.Branch, o.Checkout = sourcetest.Branch, repo.Dir
	before := installSnapshot(t, in)
	res := Run(context.Background(), CheckForUpdate(context.Background(), o), o)
	if res.Err == nil || !strings.Contains(res.Err.Error(), "undefined: undefinedName") || res.Channel != ChannelStable {
		t.Errorf("run = %+v", res)
	}
	sameSnapshot(t, before, installSnapshot(t, in))
}

func TestBranchBuildNeedsGitAndGo(t *testing.T) {
	realGo := sourcetest.GoBinary(t)
	for _, tc := range []struct {
		goos string
		have []string
		want []MissingTool
	}{
		{"linux", []string{"git", "go"}, nil},
		{"linux", []string{"git", "pacman"}, []MissingTool{{"Go", "a build from a branch needs Go, which is not on PATH", "sudo pacman -S go"}}},
		{"linux", []string{"go", "apt-get"}, []MissingTool{{"git", "a build from a branch needs git, which is not on PATH", "sudo apt-get install git"}}},
		{"linux", nil, []MissingTool{
			{"git", "a build from a branch needs git, which is not on PATH; install it from https://git-scm.com/downloads", ""},
			{"Go", "a build from a branch needs Go, which is not on PATH; install it from https://go.dev/dl/", ""}}},
		{"darwin", []string{"brew", "xcode-select"}, []MissingTool{
			{"git", "a build from a branch needs git, which is not on PATH", "xcode-select --install"},
			{"Go", "a build from a branch needs Go, which is not on PATH", "brew install go"}}},
		{"windows", []string{"winget"}, []MissingTool{
			{"git", "a build from a branch needs git, which is not on PATH", "winget install --id Git.Git -e"},
			{"Go", "a build from a branch needs Go, which is not on PATH", "winget install --id GoLang.Go -e"}}},
	} {
		in, o := branchInstall(t)
		o.GOOS = tc.goos
		o.lookPath = func(name string) (string, error) {
			if slices.Contains(tc.have, name) {
				if name == "go" {
					return realGo, nil
				}
				return "/tools/" + name, nil
			}
			return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
		}
		if got := MissingBuildTools(o); !slices.Equal(got, tc.want) {
			t.Errorf("%s with %v: got %+v\nwant %+v", tc.goos, tc.have, got, tc.want)
		}
		if tc.want == nil {
			continue
		}
		before := installSnapshot(t, in)
		o.Branch = sourcetest.Branch
		c := CheckForUpdate(context.Background(), o)
		for _, m := range tc.want {
			if c.Updatable || !strings.Contains(c.Reason, m.String()) || !strings.HasSuffix(c.Reason, "; then run `agent-config self-update --branch feat/x`") {
				t.Errorf("reason = %q, want %q", c.Reason, m)
			}
		}
		sameSnapshot(t, before, installSnapshot(t, in))
	}
}

// A Go that is there but cannot build counts as missing, before anything is asked or built.
func TestBranchBuildNeedsANewEnoughGo(t *testing.T) {
	skipWindows(t)
	for body, want := range map[string]string{
		"echo go1.19.8":                     " is Go 1.19; install it from https://go.dev/dl/",
		"echo broken >&2; exit 3":           " does not run: exit status 3: broken; install it from https://go.dev/dl/",
		"echo":                              " is older than Go 1.16; install it from https://go.dev/dl/",
		"echo go1.21.0":                     "",
		"echo devel go1.28-abcdef":          "",
		"echo go1.27.5; sleep 30 & echo; :": "",
	} {
		_, o := branchInstall(t)
		fake := filepath.Join(t.TempDir(), "go")
		if err := os.WriteFile(fake, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		o.lookPath = func(name string) (string, error) {
			if name == "go" {
				return fake, nil
			}
			return exec.LookPath(name)
		}
		got := MissingBuildTools(o)
		if want == "" && len(got) != 0 || want != "" && (len(got) != 1 || got[0].Command != "" || !strings.HasSuffix(got[0].Reason, want)) {
			t.Errorf("%s: got %+v, want %q", body, got, want)
		}
	}
}

func TestBranchBuildRefusals(t *testing.T) {
	repo := sourcetest.New(t)
	untagged := sourcetest.New(t)
	untagged.Git(t, "tag", "--delete", "v0.34.0")
	untagged.Git(t, "tag", "v0.32.0")
	untagged.Git(t, "tag", "v0.34.0-gueyp.1")
	other := sourcetest.New(t)
	other.Write(t, "go.mod", "module example.com/other\n")
	other.Save(t)
	plain := t.TempDir()
	in, base := branchInstall(t)
	before := installSnapshot(t, in)
	for _, tc := range []struct {
		name string
		o    Options
		want string
	}{
		{"flag as a branch", Options{Branch: "--upload-pack=x", Checkout: repo.Dir}, "it starts with -"},
		{"flag as a checkout", Options{Branch: "x", Checkout: "--upload-pack=x"}, "must be an absolute path"},
		{"checkout alone", Options{Checkout: repo.Dir}, "must name the branch to build"},
		{"with a channel", Options{Branch: "x", Channel: ChannelStable}, "cannot be combined"},
		{"with a line", Options{Branch: "x", Line: "main"}, "cannot be combined"},
		{"no such branch", Options{Branch: "gone", Checkout: repo.Dir}, "has no local branch gone; list its branches with `git -C "},
		{"a tag is no branch", Options{Branch: "v0.34.0", Checkout: repo.Dir}, "has no local branch"},
		{"no checkout", Options{Branch: "x", Checkout: filepath.Join(plain, "gone")}, "cannot use the checkout"},
		{"not a repository", Options{Branch: "x", Checkout: plain}, "is not a git checkout that can be used"},
		{"other project", Options{Branch: sourcetest.Branch, Checkout: other.Dir}, "does not have the source of agent-config"},
		{"no release that keeps settings", Options{Branch: sourcetest.Branch, Checkout: untagged.Dir}, "has no release tag of the main line from v0.33.0 on in its history, so the build could lose saved settings; get the tags with `git -C "},
		{"merge advice", Options{Branch: sourcetest.Branch, Checkout: untagged.Dir}, "/agent-config.git`, or merge the main branch into it"},
	} {
		o := base
		o.Branch, o.Checkout, o.Channel, o.Line = tc.o.Branch, tc.o.Checkout, tc.o.Channel, tc.o.Line
		c := CheckForUpdate(context.Background(), o)
		if c.Updatable || c.Build != nil || !strings.Contains(c.Reason, tc.want) {
			t.Errorf("%s: check = %+v\nwant %q", tc.name, c, tc.want)
		}
	}
	sameSnapshot(t, before, installSnapshot(t, in))

	// A build never moves the install to another line.
	gueyp := base
	gueyp.line, gueyp.Branch, gueyp.Checkout = version.LineGueyp, sourcetest.Branch, repo.Dir
	if c := CheckForUpdate(context.Background(), gueyp); c.Updatable || !strings.Contains(c.Reason, "has no release tag of the gueyp line from v0.35.0-gueyp.exp.1 on") ||
		!strings.Contains(c.Reason, ", or merge the gueyp branch into it if it is code of the gueyp line; if it is code of the main line, switch first with `agent-config self-update --channel stable --line main`, then run `agent-config self-update --branch feat/x --checkout ") {
		t.Errorf("gueyp line: check = %+v", c)
	}
	restore := version.SetMinSwitchVersion(version.LineGueyp, "")
	if c := CheckForUpdate(context.Background(), gueyp); c.Updatable || !strings.Contains(c.Reason, "no release of the gueyp line keeps the settings") {
		t.Errorf("line without a minimum: check = %+v", c)
	}
	restore()

	// A hand-built Check cannot smuggle anything into the build either.
	base.Branch, base.Checkout = sourcetest.Branch, repo.Dir
	good := CheckForUpdate(context.Background(), base)
	for name, change := range map[string]func(c *Check, b *BranchBuild){
		"branch":  func(_ *Check, b *BranchBuild) { b.Branch = "-x" },
		"commit":  func(_ *Check, b *BranchBuild) { b.Commit = "HEAD" },
		"version": func(c *Check, _ *BranchBuild) { c.Latest += " -X main.x=y" },
		"release": func(c *Check, _ *BranchBuild) { c.Latest = "0.34.0" },
		"line":    func(c *Check, _ *BranchBuild) { c.Line = "main -X main.x=y" },
	} {
		c, b := good, *good.Build
		change(&c, &b)
		c.Build = &b
		if res := Run(context.Background(), c, base); res.Err == nil || res.Updated {
			t.Errorf("%s: run = %+v", name, res)
		}
	}
	sameSnapshot(t, before, installSnapshot(t, in))
}

// A build of the gueyp line builds branches that hold a gueyp release, and the result stays on the line.
func TestBranchBuildOnTheGueypLine(t *testing.T) {
	repo := sourcetest.New(t)
	repo.Git(t, "tag", "v0.35.0-gueyp.exp.1")
	repo.Write(t, "README.md", "two\n")
	head := repo.Save(t)
	in, o := branchInstall(t)
	in.rec.follow(version.LineGueyp, ChannelExperimental)
	if err := writeReceipt(in.receipt, in.rec); err != nil {
		t.Fatal(err)
	}
	seedInstalled(t, *o.Env, "0.35.0-gueyp.exp.1")
	o.line, o.Current, o.Branch, o.Checkout = version.LineGueyp, "0.35.0-gueyp.exp.1", sourcetest.Branch, repo.Dir
	c, _ := in.run(t, o)
	if want := "0.35.0-gueyp.exp.1+branch.g" + head[:12]; c.Latest != want || c.LineChanged {
		t.Errorf("check = %+v, want version %s", c, want)
	}
	if r := in.readReceipt(t); r.Line != version.LineGueyp || r.Version != c.Latest || r.Signature != SignatureUnsigned {
		t.Errorf("receipt = %+v", r)
	}
	// The new binary is stamped with the line it was built from.
	if got := readFile(t, filepath.Join(o.Env.Home(), "ran")); !strings.HasPrefix(got, c.Latest+" "+version.LineGueyp+" ") {
		t.Errorf("the built agi reports %q", got)
	}
}

// The gueyp branch sets its line in the source, whatever is stamped: such a build is refused on another
// line, before anything of the install changes.
func TestBranchBuildOfAnotherLine(t *testing.T) {
	const setLine = "package version\n\nfunc init() { Line = %q }\n"
	for _, tc := range []struct{ name, line, tag, sets, want string }{
		{"gueyp source on main", version.LineMain, "0.34.0", version.LineGueyp,
			"builds the gueyp line, and this install is on the main line, which a branch build does not change; " +
				"switch first with `agent-config self-update --channel experimental --line gueyp`, then run `agent-config self-update --branch feat/x --checkout "},
		{"main source on gueyp", version.LineGueyp, "0.35.0-gueyp.exp.1", version.LineMain,
			"switch first with `agent-config self-update --channel stable --line main`, then run `"},
		{"a line this version does not know", version.LineMain, "0.34.0", "other",
			"builds the other line, and this install is on the main line, which a branch build does not change"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := sourcetest.New(t)
			if tc.line == version.LineGueyp {
				repo.Git(t, "tag", "v"+tc.tag)
			}
			repo.Write(t, "internal/version/line.go", fmt.Sprintf(setLine, tc.sets))
			repo.Save(t)
			in, o := branchInstall(t)
			seedInstalled(t, *o.Env, tc.tag)
			o.line, o.Current, o.Branch, o.Checkout = tc.line, tc.tag, sourcetest.Branch, repo.Dir
			before := installSnapshot(t, in)
			c := CheckForUpdate(context.Background(), o)
			if !c.Updatable {
				t.Fatalf("check = %+v", c)
			}
			res := Run(context.Background(), c, o)
			if res.Err == nil || res.Updated || !strings.Contains(res.Message, tc.want) {
				t.Errorf("run = %+v, want %q", res, tc.want)
			}
			sameSnapshot(t, before, installSnapshot(t, in))
			if _, err := os.Stat(RestoreDir(*o.Env)); !os.IsNotExist(err) {
				t.Errorf("restore folder: %v", err)
			}
		})
	}
}

// Source from before v0.34.0 has no release lines: it is of the main line.
func TestBranchBuildWithoutReleaseLines(t *testing.T) {
	for line, ok := range map[string]bool{version.LineMain: true, version.LineGueyp: false} {
		repo := sourcetest.New(t)
		repo.Git(t, "tag", "v0.35.0-gueyp.exp.1")
		repo.Write(t, "internal/version/version.go", "package version\n\nvar Version, Line = \"unset\", \"unset\"\n")
		repo.Save(t)
		_, o := branchInstall(t)
		o.line, o.Branch, o.Checkout = line, sourcetest.Branch, repo.Dir
		if res := Run(context.Background(), CheckForUpdate(context.Background(), o), o); res.Updated != ok {
			t.Errorf("%s line: run = %+v", line, res)
		}
	}
}

// A package manager's install names the commands that lead to a branch build.
func TestBranchBuildOnAPackageManagerInstall(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Caskroom", "agi")
	env := paths.New(nil, paths.Posix(), nil)
	c := CheckForUpdate(context.Background(), Options{Executable: dir, Current: "0.34.0", GOOS: "linux", Env: &env, Branch: "feat/#1"})
	if !c.Refused() || !strings.Contains(c.Reason, "brew uninstall") || !strings.HasSuffix(c.Reason, ", and run `agent-config self-update --branch 'feat/#1'`") {
		t.Errorf("check = %+v", c)
	}
}

// Neither a repository's settings nor the saved channel starts a branch build; only Options.Branch does.
func TestSettingsNeverSelectABranchBuild(t *testing.T) {
	skipWindows(t)
	repo := sourcetest.New(t)
	in, o := branchInstall(t)
	choice := `{"channel":{"name":"branch","branch":"feat/x","checkout":"` + repo.Dir + `"}}`
	repo.Write(t, ".plans/settings.json", choice)
	repo.Write(t, ".plans/settings.local.json", choice)
	repo.Write(t, "config.json", choice)
	t.Chdir(repo.Dir)
	cfgPath := o.Env.ConfigPath()
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte(choice), 0o644); err != nil {
		t.Fatal(err)
	}
	o.BaseURL = newWorld(t, &relSpec{version: "0.35.0"}, nil)
	c, _ := in.run(t, o)
	if c.Build != nil || c.Latest != "0.35.0" {
		t.Errorf("check = %+v", c)
	}
	if rec := in.readReceipt(t); rec.Branch != "" || rec.Signature != SignatureSigstore {
		t.Errorf("receipt = %+v", rec)
	}
}

func TestCheckUnsigned(t *testing.T) {
	commit := strings.Repeat("0a1b", 10)
	built := version.BranchVersion("0.34.0", commit)
	in := Install{Method: MethodInstallSh, Receipt: &Receipt{ChannelName: ChannelDevelopment, Line: "main", Branch: "feat/x", Checkout: "/src", Commit: commit}}
	for _, tc := range []struct {
		name    string
		in      Install
		running string
		want    []string
	}{
		{"release", Install{Receipt: &Receipt{ChannelName: ChannelStable}}, "0.34.0", nil},
		{"no receipt", Install{}, "0.34.0+5.gabc", nil},
		{"branch build", in, built, []string{"agi is built from branch feat/x at commit 0a1b0a1b0a1b from /src and is not signed", "`agent-config self-update --channel development`"}},
		{"branch build without a receipt", Install{}, built, []string{"at commit 0a1b0a1b0a1b and is not signed", "reinstall with `"}},
	} {
		got := checkUnsigned(tc.in, tc.running)
		if tc.want == nil {
			if got != nil {
				t.Errorf("%s: got %+v", tc.name, got)
			}
			continue
		}
		if len(got) != 1 || got[0].OK || got[0].Name != "unsigned build" {
			t.Fatalf("%s: got %+v", tc.name, got)
		}
		for _, w := range tc.want {
			if !strings.Contains(got[0].Detail, w) {
				t.Errorf("%s: detail lacks %q: %s", tc.name, w, got[0].Detail)
			}
		}
	}

	// The saved channel is compared with the branch build too.
	follow := func(saved config.Channel) string {
		got := checkChannel(config.Config{Channel: saved}, in, false)
		if len(got) == 0 {
			return ""
		}
		return got[0].Detail
	}
	if got := follow(config.Channel{Name: "branch", Branch: "feat/x", Checkout: "/src"}); got != "" {
		t.Errorf("a match warns: %s", got)
	}
	keep := "to keep the installed one, run `agent-config self-update --branch feat/x --checkout /src`"
	for _, tc := range []struct {
		saved config.Channel
		want  string
	}{
		{config.Channel{Name: "stable", Line: "main"}, "run `agent-config self-update --channel stable`"},
		{config.Channel{Name: "branch", Branch: "feat/y"}, "which is unsigned, run `agent-config self-update --branch feat/y`"},
	} {
		if got := follow(tc.saved); !strings.Contains(got, tc.want) || !strings.Contains(got, keep) {
			t.Errorf("%+v: %s", tc.saved, got)
		}
	}
}

func TestReadReceiptOfABranchBuild(t *testing.T) {
	good := Receipt{Schema: 1, Method: "install.sh", Channel: "stable", ChannelName: "stable", Line: "main", Branch: "feat/x",
		Commit: strings.Repeat("a", 40), Version: "0.34.0+branch.gaaaaaaaaaaaa", Signature: SignatureUnsigned}
	path := filepath.Join(t.TempDir(), ReceiptName)
	for name, tc := range map[string]struct {
		change func(*Receipt)
		ok     bool
	}{
		"good":        {func(*Receipt) {}, true},
		"flag branch": {func(r *Receipt) { r.Branch = "-x" }, false},
		"no commit":   {func(r *Receipt) { r.Commit = "" }, false},
		"signed":      {func(r *Receipt) { r.Signature = SignatureSigstore }, false},
		"relative":    {func(r *Receipt) { r.Checkout = "src" }, false},
	} {
		r := good
		tc.change(&r)
		if err := os.WriteFile(path, r.marshal(), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := ReadReceipt(path)
		if (err == nil) != tc.ok || tc.ok && got != r {
			t.Errorf("%s: got %+v, %v", name, got, err)
		}
	}
}

func TestQuoteArg(t *testing.T) {
	for _, tc := range []struct {
		s      string
		method Method
		want   string
	}{
		{"feat/x-1.2_y", MethodInstallSh, "feat/x-1.2_y"},
		{"/a b/it's", MethodInstallSh, `'/a b/it'\''s'`},
		{`C:\a b\it's`, MethodInstallPs1, `'C:\a b\it''s'`},
		{"#1", MethodInstallSh, "'#1'"},
		{"", MethodInstallSh, "''"},
	} {
		if got := quoteArg(tc.s, tc.method); got != tc.want {
			t.Errorf("quoteArg(%q) = %s, want %s", tc.s, got, tc.want)
		}
	}
}

func TestFailureLine(t *testing.T) {
	for out, want := range map[string]string{
		"": "",
		"# pkg/x\ngo: downloading a v1\na.go:1:2: undefined: b\nmore\n": ": a.go:1:2: undefined: b",
		"warning: x\nfatal: \x1b[31mno\x1b[0m\nmore\n":                  ": fatal:  [31mno [0m",
	} {
		if got := failureLine(out); got != want {
			t.Errorf("failureLine(%q) = %q, want %q", out, got, want)
		}
	}
}
