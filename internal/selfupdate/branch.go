package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// A branch build is agi compiled on this machine from the head of a git branch. Nobody signed it, so
// only an explicit request (Options.Branch) starts to follow one, and the receipt then says unsigned
// with the commit. It never stands in for a release, nor a release for it: install picks by
// Check.Build, and a release is always verified.
//
// git and go run directly, never through a shell. The checkout and the managed clone reach git as its
// working directory or through its environment. The branch name is the one user value among the
// arguments, always behind "refs/heads/" and checked by config.CheckBranch.

const (
	sourceModule = "github.com/" + Repo
	sourceURL    = githubWeb + "/" + Repo + ".git"
	// managedClone is the folder of the clone agi manages, in the data directory.
	managedClone = "source.git"

	// gitTimeout bounds one local git command, fetchTimeout a download and buildTimeout a compile,
	// which may download modules and a Go toolchain first.
	gitTimeout   = 2 * time.Minute
	fetchTimeout = 15 * time.Minute
	buildTimeout = 30 * time.Minute
)

// StepBuild replaces StepDownload, StepVerify and StepExtract for a branch build.
const StepBuild Step = "build"

// BranchBuild is what a branch build is made of. No signature vouches for it.
type BranchBuild struct {
	// Branch is the git branch, and Checkout the absolute path of the local checkout that has it;
	// an empty Checkout means the clone agi manages of the official repository.
	Branch, Checkout string
	// Commit is the full hash of the commit to build: the head of Branch when it was checked.
	Commit string
}

// ShortCommit is Commit as messages show it.
func (b BranchBuild) ShortCommit() string {
	if len(b.Commit) < version.ShortCommitLen {
		return b.Commit
	}
	return b.Commit[:version.ShortCommitLen]
}

// Source is where the branch comes from: the checkout, or the GitHub repository.
func (b BranchBuild) Source() string {
	if b.Checkout != "" {
		return b.Checkout
	}
	return Repo
}

func (b BranchBuild) channel() config.Channel {
	return config.Channel{Name: config.ChannelBranch, Branch: b.Branch, Checkout: b.Checkout}
}

func (b BranchBuild) String() string {
	return fmt.Sprintf("branch %s at commit %s from %s", b.Branch, b.ShortCommit(), b.Source())
}

// branchBuild is the branch build r describes; ok is false for a release.
func (r *Receipt) branchBuild() (b BranchBuild, ok bool) {
	if r == nil || r.Branch == "" {
		return BranchBuild{}, false
	}
	return BranchBuild{Branch: r.Branch, Checkout: r.Checkout, Commit: r.Commit}, true
}

// followCommand is the self-update command that follows c.
func followCommand(c config.Channel, method Method) string {
	if c.Name != config.ChannelBranch {
		return switchCommand(c.Name)
	}
	cmd := "agent-config self-update --branch " + quoteArg(c.Branch, method)
	if c.Checkout != "" {
		cmd += " --checkout " + quoteArg(c.Checkout, method)
	}
	return cmd
}

// quoteArg is s as one argument of a command shown to the user: quoted for PowerShell for an
// install.ps1 install, else for the POSIX shells.
func quoteArg(s string, method Method) string {
	special := func(r rune) bool {
		return r > unicode.MaxASCII || !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-_./", r)
	}
	switch {
	case s != "" && !strings.ContainsFunc(s, special):
		return s
	case method == MethodInstallPs1:
		return "'" + strings.ReplaceAll(s, "'", "''") + "'"
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// WithSourceRepository returns o with the git repository at url in place of the official one as the
// source of the managed clone, for tests. Outside a go test binary it returns o unchanged, so agi
// itself always builds from the official repository.
func WithSourceRepository(o Options, url string) Options {
	if testing.Testing() {
		o.sourceURL = url
	}
	return o
}

// MissingTool is a program a branch build needs and this machine does not have.
type MissingTool struct {
	// Name is git or Go.
	Name string
	// Reason says what is wrong, and Command is the exact command that fixes it. Command is empty
	// when no package manager was found; Reason then has the download page.
	Reason, Command string
}

// String is the reason with the command.
func (m MissingTool) String() string {
	if m.Command == "" {
		return m.Reason
	}
	return m.Reason + "; install it with `" + m.Command + "`"
}

// MissingBuildTools lists what a branch build needs and this machine lacks; empty when it can build.
// It uses no network.
func MissingBuildTools(o Options) []MissingTool {
	var out []MissingTool
	if _, err := o.findGit(); err != nil {
		out = append(out, o.missingTool("git", err))
	}
	if goBin, err := o.look("go"); err != nil {
		out = append(out, o.missingTool("Go", err))
	} else if why := o.unusableGo(goBin); why != "" {
		// A package manager may be where the old one came from.
		out = append(out, MissingTool{Name: "Go", Reason: "a build from a branch needs Go 1." + strconv.Itoa(minGoMinor) + " or newer, " + why + "; install it from " + goPage})
	}
	return out
}

// minGoMinor is the first Go 1 minor version that downloads the version a branch asks for itself.
const minGoMinor = 21

const (
	gitPage = "https://git-scm.com/downloads"
	goPage  = "https://go.dev/dl/"
)

var goVersionRE = regexp.MustCompile(`\bgo1\.([0-9]+)`)

// unusableGo says why the go command at goBin cannot build a branch, or is "".
func (o Options) unusableGo(goBin string) string {
	// Outside any module, so that no go.mod asks for another version.
	cmd := command{bin: goBin, dir: os.TempDir(), timeout: gitTimeout, env: append(o.toolEnv(), "GOTOOLCHAIN=local", "GOWORK=off")}
	out, err := cmd.run(context.Background(), "env", "GOVERSION")
	if err != nil {
		return fmt.Sprintf("and %s does not run: %v", goBin, err)
	}
	if strings.TrimSpace(out) == "" {
		// Go 1.16 was the first to know GOVERSION.
		return fmt.Sprintf("and %s is older than Go 1.16", goBin)
	}
	if m := goVersionRE.FindStringSubmatch(out); m != nil {
		if minor, err := strconv.Atoi(m[1]); err == nil && minor < minGoMinor {
			return fmt.Sprintf("and %s is Go 1.%d", goBin, minor)
		}
	}
	return ""
}

func (o Options) look(name string) (string, error) {
	if o.lookPath != nil {
		return o.lookPath(name)
	}
	return exec.LookPath(name)
}

// findGit finds a git that runs. Apple's /usr/bin/git is always there, but without the command line
// tools it only opens an installer window, so it counts as missing then.
func (o Options) findGit() (string, error) {
	git, err := o.look("git")
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "darwin" && git == "/usr/bin/git" {
		ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
		defer cancel()
		if err := exec.CommandContext(ctx, "/usr/bin/xcode-select", "-p").Run(); err != nil {
			return "", exec.ErrNotFound
		}
	}
	return git, nil
}

// installers has, per package manager, the commands that install git and Go. The first one found
// that has a command is used.
var installers = []struct{ goos, bin, git, golang string }{
	{"darwin", "xcode-select", "xcode-select --install", ""},
	{"darwin", "brew", "brew install git", "brew install go"},
	{"windows", "winget", "winget install --id Git.Git -e", "winget install --id GoLang.Go -e"},
	{"windows", "scoop", "scoop install git", "scoop install go"},
	{"linux", "pacman", "sudo pacman -S git", "sudo pacman -S go"},
	{"linux", "apt-get", "sudo apt-get install git", "sudo apt-get install golang-go"},
	{"linux", "dnf", "sudo dnf install git", "sudo dnf install golang"},
	{"linux", "zypper", "sudo zypper install git", "sudo zypper install go"},
	{"linux", "apk", "sudo apk add git", "sudo apk add go"},
}

func (o Options) missingTool(name string, cause error) MissingTool {
	m := MissingTool{Name: name, Reason: "a build from a branch needs " + name + ", which is not on PATH"}
	if !errors.Is(cause, exec.ErrNotFound) {
		m.Reason = fmt.Sprintf("a build from a branch needs %s, which cannot be used: %v", name, cause)
	}
	for _, i := range installers {
		cmd := i.git
		if name == "Go" {
			cmd = i.golang
		}
		if i.goos != o.goos() || cmd == "" {
			continue
		}
		if _, err := o.look(i.bin); err == nil {
			m.Command = cmd
			return m
		}
	}
	page := gitPage
	if name == "Go" {
		page = goPage
	}
	m.Reason += "; install it from " + page
	return m
}

// wantedBranch is the branch build to follow: the one asked for, else the installed one unless a
// release channel or line is asked for.
func (o Options) wantedBranch(in Install) (BranchBuild, bool) {
	if o.Branch != "" {
		b := BranchBuild{Branch: o.Branch, Checkout: o.Checkout}
		if b.Checkout != "" {
			b.Checkout = filepath.Clean(b.Checkout)
		}
		return b, true
	}
	if o.Channel != "" || o.Line != "" {
		return BranchBuild{}, false
	}
	return in.Receipt.branchBuild()
}

// missingTools is the reason why this machine cannot build b, with the commands that fix it, or nil.
func (o Options) missingTools(b BranchBuild, method Method) error {
	missing := MissingBuildTools(o)
	if len(missing) == 0 {
		return nil
	}
	var why []string
	for _, m := range missing {
		why = append(why, m.String())
	}
	return fmt.Errorf("%s; then run `%s`", strings.Join(why, "; "), followCommand(b.channel(), method))
}

// noBranchBase refuses a build on line because version.MinSwitchVersion has none for it.
func noBranchBase(line string) error {
	return fmt.Errorf("no release of the %s line keeps the settings it does not know yet, so a build from a branch could lose saved settings; stay on the releases, which `%s` keeps up to date", line, updateCommand)
}

// CannotBuild is the reason, with the next command, why no branch can be built and installed here
// whatever its name is, or "". o.Branch only stands in the commands. It uses no network, so
// CheckForUpdate can still refuse the branch.
func CannotBuild(ctx context.Context, o Options) string {
	in := o.Installed()
	if !in.SelfManaged() {
		// The install alone refuses it, before anything is downloaded.
		return CheckForUpdate(ctx, o).Reason
	}
	if line := o.releaseLine(); version.MinSwitchVersion(line) == "" {
		return noBranchBase(line).Error()
	}
	if err := o.missingTools(BranchBuild{Branch: o.Branch, Checkout: o.Checkout}, in.Method); err != nil {
		return err.Error()
	}
	return ""
}

// checkBranch fills in c for the head of the branch of b. It refreshes the managed clone, and
// changes nothing else.
func (o Options) checkBranch(ctx context.Context, c Check, b BranchBuild) Check {
	fail := func(err error) Check {
		c.Reason = err.Error()
		return c
	}
	method := c.Install.Method
	installed, _ := c.Install.Receipt.branchBuild()
	c.Channel = config.ChannelBranch
	c.ChannelChanged = installed.channel() != b.channel()
	if err := o.missingTools(b, method); err != nil {
		return fail(err)
	}
	repo, head, err := o.branchHead(ctx, b, method)
	if err != nil {
		return fail(err)
	}
	b.Commit = head
	if err := repo.checkModule(ctx, b); err != nil {
		return fail(err)
	}
	line := o.releaseLine()
	base, err := repo.base(ctx, b, line, method)
	if err != nil {
		return fail(err)
	}
	c.Build = &b
	c.Line, c.Latest, c.Repo = line, version.BranchVersion(base, head), b.Source()
	// A binary put in place by hand has another version than the receipt.
	c.Available = c.Force || c.ChannelChanged || installed.Commit != head || c.Install.Receipt.Version != c.Current
	c.Updatable = true
	return c
}

// buildBranch compiles c.Build in tmp and records it in r.
func (o Options) buildBranch(ctx context.Context, c Check, tmp string, r *Receipt) (string, error) {
	// Run is exported, so the Check may be hand-built.
	b := *c.Build
	if err := b.channel().Check(); err != nil {
		return "", err
	}
	if short, ok := version.BranchCommit(c.Latest); !ok || !version.IsCommit(b.Commit) || short != b.ShortCommit() {
		return "", fmt.Errorf("invalid version %q for a build of commit %q", c.Latest, b.Commit)
	}
	if !version.IsLine(c.Line) {
		return "", unknownLine(c.Line)
	}
	goBin, err := o.look("go")
	if err != nil {
		return "", errors.New(o.missingTool("Go", err).String())
	}
	o.progress(StepBuild, "building "+b.String())
	repo, err := o.openRepo(ctx, b, c.Install.Method)
	if err != nil {
		return "", err
	}
	// Exactly the commit that was checked and shown is built, also when the branch moved since, and
	// never the uncommitted files of a checkout.
	src := filepath.Join(tmp, "source")
	if err := repo.export(ctx, b.Commit, src, filepath.Join(tmp, "source.index")); err != nil {
		return "", fmt.Errorf("could not read the files of %s: %w", b, err)
	}
	newBin := filepath.Join(tmp, binaryName(o.goos()))
	const pkg = sourceModule + "/internal/version."
	stamp := "-ldflags=-s -w -X " + pkg + "Version=" + c.Latest + " -X " + pkg + "Line=" + c.Line
	build := command{
		// Not in the source: a version manager's go shim would read the branch's tool files there.
		bin: goBin, dir: tmp, timeout: buildTimeout,
		env: append(o.toolEnv(),
			"CGO_ENABLED=0", "GOOS="+o.goos(), "GOARCH="+o.goarch(),
			"GO111MODULE=on", "GOWORK=off", "GOFLAGS=-mod=readonly",
			// A cancelled go leaves its work folder behind; here it goes away with tmp.
			"GOTMPDIR="+tmp),
	}
	// Before the long build, and before anything of the install changes.
	line, err := sourceLine(ctx, build, src, stamp)
	if err != nil {
		return "", fmt.Errorf("could not read the release line of %s: %w", b, err)
	}
	if line != c.Line {
		return "", otherLine(b, c.Line, line, c.Install.Method)
	}
	if _, err := build.run(ctx, "build", "-C", src, "-trimpath", "-buildvcs=false", stamp, "-o", newBin, "./cmd/agi"); err != nil {
		return "", fmt.Errorf("could not build %s: %w", b, err)
	}
	sum, err := fileSHA256(newBin)
	if err != nil {
		return "", err
	}
	r.Line, r.Branch, r.Checkout, r.Commit = c.Line, b.Branch, b.Checkout, b.Commit
	r.Repo, r.Asset, r.SHA256, r.Signature = "", "", sum, SignatureUnsigned
	if b.Checkout == "" {
		r.Repo = Repo
	}
	return newBin, nil
}

// lineProbe prints the release line of the source it is compiled in.
const lineProbe = `package main

import (
	"fmt"

	"` + sourceModule + `/internal/version"
)

func main() { fmt.Println(version.ReleaseLine()) }
`

// sourceLine is the release line that the agi built from the exported source src with the flag stamp
// reports. The source can set its own line, as the gueyp branch does, and then the stamped one does not
// count. agi has no command that prints its line, so a small program of the same source does it. It
// goes into src, which is a temporary copy.
func sourceLine(ctx context.Context, build command, src, stamp string) (string, error) {
	files, err := filepath.Glob(filepath.Join(src, "internal", "version", "*.go"))
	if err != nil {
		return "", err
	}
	hasLines := false
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		hasLines = hasLines || strings.Contains(string(data), "\nfunc ReleaseLine() string {")
	}
	if !hasLines {
		// Source from before v0.34.0, the first version with release lines: it is all main.
		return version.LineMain, nil
	}
	dir, err := os.MkdirTemp(filepath.Join(src, "internal"), "lineprobe")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(lineProbe), 0o600); err != nil {
		return "", err
	}
	out, err := build.run(ctx, "run", "-C", src, "-trimpath", "-buildvcs=false", stamp, "./internal/"+filepath.Base(dir))
	return strings.TrimSpace(out), err
}

// otherLine refuses b, whose source is of the line built, for an install of the line installed: only
// Options.Line and the Channel tab cross lines.
func otherLine(b BranchBuild, installed, built string, method Method) error {
	why := fmt.Sprintf("%s builds the %s line, and this install is on the %s line, which a branch build does not change", b, built, installed)
	if !version.IsLine(built) {
		return errors.New(why)
	}
	return fmt.Errorf("%s; %s", why, switchFirst(b, built, method))
}

// switchFirst is the advice to move to line and then build b.
func switchFirst(b BranchBuild, line string, method Method) string {
	return fmt.Sprintf("switch first with `%s`, then run `%s`",
		Options{Line: line, Channel: version.InstallChannel(line)}.command(), followCommand(b.channel(), method))
}

// command is one program run without a shell, a terminal or input.
type command struct {
	bin, dir string
	env      []string
	timeout  time.Duration
}

// run returns the standard output. An error has the line of the output that explains it.
func (c command) run(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.bin, args...)
	cmd.Dir, cmd.Env = c.dir, c.env
	// A grandchild that keeps the output open does not hold up the end.
	cmd.WaitDelay = 5 * time.Second
	cmd.Cancel = func() error { return stop(cmd) }
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if err == nil || errors.Is(err, exec.ErrWaitDelay) {
		// ErrWaitDelay means that it succeeded, but such a grandchild was cut off.
		return out.String(), nil
	}
	if ctx.Err() != nil {
		err = errors.Join(ctx.Err(), err)
	}
	return "", fmt.Errorf("%w%s", err, failureLine(errOut.String()))
}

// failureLine is ": " and the line of the error output of git or go that says what went wrong, or ""
// when there is none. Control characters are left out, because a server can write some of it.
func failureLine(out string) string {
	first := ""
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(strings.Map(func(r rune) rune {
			if unicode.IsPrint(r) {
				return r
			}
			return ' '
		}, line))
		if strings.HasPrefix(line, "fatal: ") || strings.HasPrefix(line, "error: ") {
			return lastLine([]byte(line))
		}
		if first == "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "go: downloading ") {
			first = line
		}
	}
	return lastLine([]byte(first))
}

// gitLocalEnv are the variables that tie git to one repository (git rev-parse --local-env-vars). agi
// may run inside a git hook, which sets some of them for another repository.
var gitLocalEnv = []string{
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
	"GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_GRAFT_FILE",
	"GIT_INDEX_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX",
	"GIT_SHALLOW_FILE", "GIT_COMMON_DIR", "GIT_NAMESPACE", "GIT_QUARANTINE_PATH",
}

// toolEnv is the environment of git and go: o's, without another repository's variables, and with
// git set to never ask for anything.
func (o Options) toolEnv() []string {
	env := slices.DeleteFunc(slices.Clone(o.env().Environ()), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(gitLocalEnv, strings.ToUpper(name))
	})
	return append(env, "LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "GIT_NO_REPLACE_OBJECTS=1")
}

// gitFlags turn off the settings of a repository or user that would run a hook, or change which files
// a commit is written out as.
var gitFlags = []string{
	"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false",
	"-c", "core.sparseCheckout=false", "-c", "core.splitIndex=false", "-c", "core.autocrlf=false",
	"-c", "core.longpaths=true", "-c", "submodule.recurse=false",
	"-c", "gc.auto=0", "-c", "maintenance.auto=false",
}

// gitRepo is an open git repository.
type gitRepo struct{ command }

func (g gitRepo) git(ctx context.Context, args ...string) (string, error) {
	return g.run(ctx, append(slices.Clone(gitFlags), args...)...)
}

// locked reports whether git failed on a lock file. The path in its message can be cut off, so the
// start of the message counts too.
func locked(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "cannot lock ref") || strings.Contains(msg, "could not lock config file") || strings.Contains(msg, ".lock'")
}

// unlock says what to do about a lock in the managed clone at dir. Another agi may be using the
// clone, so agi does not remove the lock itself.
func unlock(dir string, b BranchBuild, method Method) string {
	return fmt.Sprintf("another git uses the clone in %s, or one was cut off: when none is running, delete that folder, then run `%s`", dir, followCommand(b.channel(), method))
}

// openRepo opens the repository b comes from: its checkout, or the managed clone, which it creates.
func (o Options) openRepo(ctx context.Context, b BranchBuild, method Method) (gitRepo, error) {
	git, err := o.findGit()
	if err != nil {
		return gitRepo{}, errors.New(o.missingTool("git", err).String())
	}
	g := gitRepo{command{bin: git, env: o.toolEnv(), timeout: gitTimeout}}
	if b.Checkout == "" {
		g.dir = filepath.Join(o.env().DataDir(), managedClone)
		if err := os.MkdirAll(g.dir, 0o755); err != nil {
			return gitRepo{}, err
		}
		g.env = append(g.env, "GIT_DIR="+g.dir)
		// This does nothing to a clone that is there, and completes one that was interrupted.
		if _, err := g.git(ctx, "init", "--quiet", "--bare"); err != nil {
			err = fmt.Errorf("could not prepare the clone in %s: %w", g.dir, err)
			if locked(err) {
				err = fmt.Errorf("%w; %s", err, unlock(g.dir, b, method))
			}
			return gitRepo{}, err
		}
		return g, nil
	}
	if st, err := os.Stat(b.Checkout); err != nil {
		return gitRepo{}, fmt.Errorf("cannot use the checkout: %w", err)
	} else if !st.IsDir() {
		return gitRepo{}, fmt.Errorf("cannot use the checkout: %s is not a folder", b.Checkout)
	}
	g.dir = b.Checkout
	// git finds the repository itself here, so it also refuses one that another user owns. With
	// GIT_DIR set, as every later command has it, git would not check that.
	dir, err := g.git(ctx, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return gitRepo{}, fmt.Errorf("%s is not a git checkout that can be used: %w", b.Checkout, err)
	}
	g.env = append(g.env, "GIT_DIR="+strings.TrimRight(dir, "\r\n"))
	return g, nil
}

// branchHead opens the repository of b and returns the commit its branch is at. In the managed clone
// it first fetches the branch and the release tags.
func (o Options) branchHead(ctx context.Context, b BranchBuild, method Method) (gitRepo, string, error) {
	g, err := o.openRepo(ctx, b, method)
	if err != nil {
		return g, "", err
	}
	ref := "refs/heads/" + b.Branch
	if b.Checkout == "" {
		url := sourceURL
		if o.sourceURL != "" {
			url = o.sourceURL
		}
		// One flat ref per branch: a deleted branch "a" never blocks a new branch "a/b".
		sum := sha256.Sum256([]byte(b.Branch))
		kept := "refs/agi/" + hex.EncodeToString(sum[:])
		fetch := g
		fetch.timeout = fetchTimeout
		if _, err := fetch.git(ctx, "fetch", "--quiet", "--no-tags", "--no-recurse-submodules", url,
			"+"+ref+":"+kept, "+refs/tags/v*:refs/tags/v*"); err != nil {
			if strings.Contains(err.Error(), "couldn't find remote ref") {
				return g, "", fmt.Errorf("%s has no branch %s; list its branches with `git ls-remote --heads %s`", Repo, b.Branch, url)
			}
			if locked(err) {
				return g, "", fmt.Errorf("could not download branch %s of %s: %w; %s", b.Branch, Repo, err, unlock(g.dir, b, method))
			}
			return g, "", fmt.Errorf("could not download branch %s of %s: %w; check the connection, then run `%s`",
				b.Branch, Repo, err, followCommand(b.channel(), method))
		}
		ref = kept
	}
	out, err := g.git(ctx, "rev-parse", "--verify", ref)
	if err != nil && b.Checkout != "" {
		return g, "", fmt.Errorf("%s has no local branch %s; list its branches with `git -C %s branch`", b.Checkout, b.Branch, quoteArg(b.Checkout, method))
	}
	if err != nil {
		return g, "", err
	}
	head := strings.TrimSpace(out)
	if !version.IsCommit(head) {
		return g, "", fmt.Errorf("git gave no commit for branch %s", b.Branch)
	}
	return g, head, nil
}

// checkModule refuses a repository that is not agent-config's or a fork of it.
func (g gitRepo) checkModule(ctx context.Context, b BranchBuild) error {
	mod, err := g.git(ctx, "cat-file", "blob", b.Commit+":go.mod")
	if err == nil {
		for line := range strings.Lines(mod) {
			if f := strings.Fields(line); len(f) == 2 && f[0] == "module" && strings.Trim(f[1], `"`) == sourceModule {
				return nil
			}
		}
	}
	return fmt.Errorf("%s does not have the source of agent-config: its go.mod is not that of %s", b, sourceModule)
}

// base is the newest release of line in the history of b.Commit that keeps the items and settings it
// does not know: the build counts as that version. A commit without one could drop saved settings, as
// in refuseTarget. Releases of other lines do not count, because only Options.Line crosses lines.
func (g gitRepo) base(ctx context.Context, b BranchBuild, line string, method Method) (string, error) {
	oldest := version.MinSwitchVersion(line)
	if oldest == "" {
		return "", noBranchBase(line)
	}
	out, err := g.git(ctx, "for-each-ref", "--merged="+b.Commit, "--format=%(refname:strip=2)", "refs/tags")
	if err != nil {
		return "", fmt.Errorf("could not read the release tags of %s: %w", b, err)
	}
	best, other := "", ""
	for tag := range strings.Lines(out) {
		v, ok := strings.CutPrefix(strings.TrimSpace(tag), "v")
		l, _, known := classifyTag(v)
		if !ok || !known {
			continue
		}
		if l != line {
			if m := version.MinSwitchVersion(l); m != "" && compareRelease(v, m) >= 0 {
				other = l
			}
			continue
		}
		if compareRelease(v, oldest) < 0 {
			continue
		}
		if best == "" || compareRelease(v, best) > 0 {
			best = v
		}
	}
	if best != "" {
		return best, nil
	}
	why := fmt.Sprintf("%s has no release tag of the %s line from v%s on in its history, so the build could lose saved settings", b, line, oldest)
	advice := fmt.Sprintf("merge the %s branch into it", line)
	if other != "" {
		// Such as main on a gueyp install: merging the lines is no way to build it. The tags do not
		// tell it from a gueyp branch without the newest gueyp tag, because gueyp has main's releases too.
		advice += fmt.Sprintf(" if it is code of the %s line; if it is code of the %s line, %s", line, other, switchFirst(b, other, method))
	}
	if b.Checkout == "" {
		return "", fmt.Errorf("%s; %s", why, advice)
	}
	fetch := "fetch --tags"
	if shallow, err := g.git(ctx, "rev-parse", "--is-shallow-repository"); err == nil && strings.TrimSpace(shallow) == "true" {
		fetch += " --unshallow"
	}
	return "", fmt.Errorf("%s; get the tags with `git -C %s %s %s`, or %s", why, quoteArg(b.Checkout, method), fetch, sourceURL, advice)
}

// export writes the files of commit to the new folder src. It leaves the repository and its index
// alone: index is the path of a temporary one.
func (g gitRepo) export(ctx context.Context, commit, src, index string) error {
	if err := os.Mkdir(src, 0o700); err != nil {
		return err
	}
	g.dir = src
	g.env = append(slices.Clone(g.env), "GIT_WORK_TREE="+src, "GIT_INDEX_FILE="+index)
	_, err := g.git(ctx, "read-tree", "--reset", "-u", commit)
	return err
}
