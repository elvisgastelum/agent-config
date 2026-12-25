// Package selfupdate updates agi itself.
//
// Check detects how agi was installed and which release its channel follows.
// Only an install whose receipt says install.sh or install.ps1 wrote it is
// replaced by Run; Homebrew, Scoop and go install installs get their
// package manager's upgrade command instead, and an unknown install gets the
// install one-liner.
//
// Run never executes or installs a binary that internal/verify has not
// verified: it downloads the archive, checksums.txt and its Sigstore bundle
// into a temporary directory next to the binary, verifies the bundle and the
// archive checksum (failing closed on any error), extracts agi, smoke-tests it
// with --version, saves a restore point, renames the new one over the current
// binary (on Windows through a staged <agi>.new and the launcher target file),
// smoke-tests it again and rolls back on any failure, then rewrites the
// receipt. Restore brings the restore point back, without a download.
//
// A branch build (Options.Branch) is the one exception to the signature: it is
// compiled here from a git checkout or clone instead of downloaded, and
// recorded as unsigned. From the smoke test on it takes the same steps.
package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sigstore/sigstore-go/pkg/root"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/verify"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// Options configures Check and Run. The zero value updates the running binary
// from GitHub Releases.
type Options struct {
	// Executable is the agi to update; empty means the running binary.
	Executable string
	// Current is the version of Executable; empty means version.Version.
	Current string
	// Channel switches the followed channel (stable, development or
	// experimental; pre means development) and is saved in the receipt; empty
	// keeps the receipt's channel.
	Channel string
	// Line switches the release line (main or gueyp) and is saved in the
	// receipt; empty keeps the line of the running build. Only an explicit
	// request may set it: every other update stays in its line.
	Line string
	// Branch follows builds of this git branch instead of releases, compiled on
	// this machine from Checkout, the absolute path of a local checkout, or from
	// a clone agi manages when that is empty. Such a build is unsigned, so only
	// an explicit choice of the user on this machine may set it, never a file of
	// a repository. Channel and Line must be empty then.
	Branch, Checkout string
	// line is the release line of Executable; empty means version.ReleaseLine()
	// (tests set it).
	line string
	// Force allows reinstalling the same version and installing an older one.
	Force bool
	// BaseURL replaces https://github.com and https://api.github.com; empty
	// means the EnvBaseURL environment variable, and GitHub when it is unset.
	BaseURL string
	// HTTPClient makes the requests; nil means a client with a 10 minute timeout.
	HTTPClient *http.Client
	// TrustedMaterial is the Sigstore trust root; nil means the public-good
	// root (verify.PublicGoodTrustedRoot), fetched through TUF.
	TrustedMaterial root.TrustedMaterial
	// GOOS and GOARCH pick the release archive; empty means this platform.
	GOOS, GOARCH string
	// Progress, when set, is called at the start of each step of Run.
	Progress func(Progress)
	// Env is the environment (EnvBaseURL, GOBIN, GOPATH, HOME); nil means
	// paths.FromOS().
	Env *paths.Paths
	// verifyChecksums replaces the Sigstore check of the checksums file; nil
	// (always, in agi) means Sigstore against TrustedMaterial. Only
	// WithChecksumVerifier sets it, and only under go test.
	verifyChecksums ChecksumVerifier

	// reapply replaces the re-apply run of the new binary in tests.
	reapply func(ctx context.Context, exe string) (notes []string, err error)

	// lookPath replaces exec.LookPath, and sourceURL the official repository, in tests.
	lookPath  func(string) (string, error)
	sourceURL string

	// now replaces time.Now in tests.
	now func() time.Time
}

// Step is one stage of Run, reported through Options.Progress.
type Step string

// Steps of Run, in order.
const (
	StepDownload  Step = "download"
	StepVerify    Step = "verify"
	StepExtract   Step = "extract"
	StepSmokeTest Step = "smoke-test"
	// StepRestorePoint comes before anything changes.
	StepRestorePoint Step = "restore-point"
	StepSwap         Step = "swap"
	StepReceipt      Step = "receipt"
	// StepReapply follows every replaced binary that has installed items to re-apply.
	StepReapply Step = "re-apply"
)

// Progress is one progress report of Run.
type Progress struct {
	Step Step
	// Detail is a short human-readable line, such as the asset being downloaded.
	Detail string
}

// Check is what Check found: the install, the channel and the target release.
type Check struct {
	// Install is the detected install of the binary.
	Install Install
	// Updatable is true when Run may replace the binary (a receipt install
	// whose target release resolved).
	Updatable bool
	// Reason says why the binary cannot be updated here when Updatable is
	// false; for a package-manager install it names the command to run.
	Reason string
	// Channel is the channel followed: ChannelStable, ChannelDevelopment,
	// ChannelExperimental, or config.ChannelBranch for a branch build.
	Channel string
	// ChannelChanged is true when Options.Channel, or a given Options.Line or
	// Options.Branch, differs from the receipt.
	ChannelChanged bool
	// Line is the release line Latest belongs to.
	Line string
	// LineChanged is true when Line is not the line of the running build. Its
	// newest release is then installed even when its version is lower.
	LineChanged bool
	// Build is set when Run compiles a branch instead of installing a release.
	// It is unsigned: ask the user first, and show Build.Commit.
	Build *BranchBuild
	// Current is the running version; Latest the newest release the channel
	// follows, from Repo, as the archive Asset. For a branch build Latest is the
	// version it gets, Repo its BranchBuild.Source, and Asset is empty.
	Current, Latest, Repo, Asset string
	// Available is true when Run would install Latest: it is newer than
	// Current, on another line, or Force allows the reinstall or downgrade.
	Available bool
	// Downgrade is true when Latest is older than Current.
	Downgrade bool
	// Force is Options.Force, kept for Summary.
	Force bool
	// Warning is set when releases come from the EnvBaseURL test override.
	Warning string
}

// PackageManaged reports whether a package manager owns the binary, so the
// update is its upgrade command (Install.UpgradeCommand) rather than Run.
func (c Check) PackageManaged() bool { return c.Install.Manager() != "" }

// NeedsRun reports whether Run has something to do: install Latest or save a
// channel switch in the receipt.
func (c Check) NeedsRun() bool { return c.Updatable && (c.Available || c.ChannelChanged) }

// Refused reports whether a package manager owns the binary and cannot provide
// the channel or line asked for. Reason then names the command that does.
func (c Check) Refused() bool { return c.PackageManaged() && c.ChannelChanged }

// Summary is the one-line status for the user.
func (c Check) Summary() string {
	switch {
	case c.PackageManaged() && !c.Refused():
		return fmt.Sprintf("agi was installed with %s; update it with: %s", c.Install.Manager(), c.Install.UpgradeCommand())
	case !c.Updatable:
		return "cannot update: " + c.Reason
	case c.Build != nil && c.Available:
		return fmt.Sprintf("build %s, which is unsigned: v%s -> v%s", c.Build, c.Current, c.Latest)
	case c.Build != nil:
		return fmt.Sprintf("up to date: v%s is the unsigned build of %s", c.Current, c.Build)
	case c.Available && c.Install.leavesBranch():
		return fmt.Sprintf("switch from the build of branch %s to a release: v%s -> v%s (%s, %s)", c.Install.Receipt.Branch, c.Current, c.Latest, c.Channel, c.Repo)
	case c.Available && c.LineChanged:
		return fmt.Sprintf("switch to the %s line: v%s -> v%s (%s, %s)", c.Line, c.Current, c.Latest, c.Channel, c.Repo)
	case c.Available && c.Downgrade:
		return fmt.Sprintf("downgrade available: v%s -> v%s (%s, %s)", c.Current, c.Latest, c.Channel, c.Repo)
	case c.Available && c.Latest == c.Current:
		return fmt.Sprintf("reinstall: v%s (%s, %s)", c.Current, c.Channel, c.Repo)
	case c.Available:
		return fmt.Sprintf("update available: v%s -> v%s (%s, %s)", c.Current, c.Latest, c.Channel, c.Repo)
	case c.Downgrade:
		return fmt.Sprintf("up to date: v%s (%s); the newest %s release v%s is older, pass --force to install it", c.Current, c.Channel, c.Channel, c.Latest)
	}
	return fmt.Sprintf("up to date: v%s (%s)", c.Current, c.Channel)
}

func (o Options) goos() string {
	if o.GOOS != "" {
		return o.GOOS
	}
	return runtime.GOOS
}

func (o Options) goarch() string {
	if o.GOARCH != "" {
		return o.GOARCH
	}
	return runtime.GOARCH
}

func (o Options) current() string {
	if o.Current != "" {
		return o.Current
	}
	return version.Version
}

func (o Options) source() (*source, error) {
	base := o.BaseURL
	if base == "" {
		base = o.env().Var(EnvBaseURL)
	}
	return newSource(base, o.HTTPClient)
}

func (o Options) env() paths.Paths {
	if o.Env != nil {
		return *o.Env
	}
	return paths.FromOS()
}

func (o Options) timeNow() time.Time {
	if o.now != nil {
		return o.now()
	}
	return time.Now()
}

// releaseLine is the release line of the running build.
func (o Options) releaseLine() string {
	if o.line != "" {
		return o.line
	}
	return version.ReleaseLine()
}

// targetLine is the release line to follow: the one asked for, else the
// running build's own.
func (o Options) targetLine() string {
	if o.Line != "" {
		return o.Line
	}
	return o.releaseLine()
}

// refuseTarget is the reason why latest may not replace current, or nil. A
// release of another line, or an older one, must be recent enough to keep the
// items and settings it does not know: an earlier one would drop them from
// config.json when it saves it. A branch build may know more than any release of
// its version, so whatever replaces it counts as older.
func (o Options) refuseTarget(in Install, current, latest string) error {
	line := o.targetLine()
	if !in.leavesBranch() && line == o.releaseLine() && compareRelease(current, latest) <= 0 {
		return nil
	}
	oldest := version.MinSwitchVersion(line)
	if oldest == "" {
		return noSwitchTarget(line, current)
	}
	if compareRelease(latest, oldest) < 0 {
		return fmt.Errorf("v%s is older than v%s, the first release of the %s line that keeps the settings it does not know, so switching to it could lose saved settings; stay on v%s, which `%s` keeps up to date", latest, oldest, line, current, updateCommand)
	}
	return nil
}

// updateCommand updates agi in the channel and line it follows, or names the command that does.
const updateCommand = "agent-config self-update"

// command is the self-update command that asks for the channel and line o does.
func (o Options) command() string {
	cmd := updateCommand
	if o.Channel != "" {
		cmd += " --channel " + o.Channel
	}
	if o.Line != "" {
		cmd += " --line " + o.Line
	}
	return cmd
}

// noSwitchTarget refuses line because version.MinSwitchVersion has none for it.
func noSwitchTarget(line, current string) error {
	return fmt.Errorf("no release of the %s line keeps the settings it does not know yet, so switching to it could lose saved settings; stay on v%s, which `%s` keeps up to date", line, current, updateCommand)
}

// installCommand is the one-liner that installs what o asks for over nothing:
// the target line's own, for the channel asked for when there is one.
func (o Options) installCommand() string {
	if o.Channel == "" {
		return version.InstallCommandFor(o.targetLine())
	}
	method := MethodInstallSh
	if o.goos() == "windows" {
		method = MethodInstallPs1
	}
	return scriptCommand(method, o.targetLine(), o.Channel, "")
}

// CheckForUpdate detects the install and, for a receipt install, resolves the
// release or the branch head its channel follows. It changes nothing, but for a
// branch without a checkout it refreshes the managed clone. Failures (no network, no
// release, a bad receipt) come back as a Check with Updatable false and a
// Reason.
func CheckForUpdate(ctx context.Context, o Options) Check {
	in := Detect(o.Executable, o.env())
	c := Check{Install: in, Current: o.current(), Force: o.Force}
	if o.Channel != "" {
		ch, err := ParseChannel(o.Channel)
		if err != nil {
			c.Reason = err.Error()
			return c
		}
		o.Channel = ch
	}
	if o.Line != "" && !version.IsLine(o.Line) {
		c.Reason = unknownLine(o.Line).Error()
		return c
	}
	if o.Branch != "" || o.Checkout != "" {
		err := config.Channel{Name: config.ChannelBranch, Branch: o.Branch, Checkout: o.Checkout}.Check()
		if err == nil && (o.Channel != "" || o.Line != "") {
			err = errors.New("a branch cannot be combined with a release channel or line")
		}
		if err != nil {
			c.Reason = err.Error()
			return c
		}
	}
	c.Line = o.targetLine()
	c.LineChanged = c.Line != o.releaseLine()
	if c.LineChanged && version.MinSwitchVersion(c.Line) == "" {
		// Whatever installed agi and whatever the line has released: no command would help.
		c.ChannelChanged = true
		c.Reason = noSwitchTarget(c.Line, c.Current).Error()
		return c
	}
	// Package managers carry only the main line's stable releases.
	beyondManager := c.LineChanged || o.Branch != "" || (o.Channel != "" && o.Channel != ChannelStable)
	if !in.SelfManaged() {
		if in.ReceiptErr != nil {
			c.ChannelChanged = beyondManager
			c.Reason = fmt.Sprintf("the install receipt cannot be used (%v); reinstall with: %s", in.ReceiptErr, o.installCommand())
		} else if in.Method == MethodUnknown {
			c.Reason = fmt.Sprintf("no install receipt next to %s, so agi does not know how it was installed; reinstall with: %s", in.Executable, o.installCommand())
		} else if beyondManager {
			c.Channel, c.ChannelChanged = o.Channel, true
			c.Reason = fmt.Sprintf("agi was installed with %s, which has only stable releases of the main line; to switch, remove it with `%s`, then install with: %s",
				in.Manager(), in.removeCommand(), o.installCommand())
			if o.Branch != "" {
				c.Channel = config.ChannelBranch
				method := MethodInstallSh
				if o.goos() == "windows" {
					method = MethodInstallPs1
				}
				c.Reason += fmt.Sprintf(", and run `%s`", followCommand(config.Channel{Name: config.ChannelBranch, Branch: o.Branch, Checkout: o.Checkout}, method))
			}
		} else {
			c.Reason = "installed with " + in.Manager()
		}
		return c
	}
	if b, ok := o.wantedBranch(in); ok {
		return o.checkBranch(ctx, c, b)
	}
	c.Channel = in.Receipt.ChannelName
	if o.Channel != "" && o.Channel != c.Channel {
		c.Channel, c.ChannelChanged = o.Channel, true
	}
	if in.leavesBranch() || (o.Line != "" && o.Line != in.Receipt.Line) {
		c.ChannelChanged = true
	}
	if !isReleaseVersion(c.Current) && !in.leavesBranch() {
		c.Reason = fmt.Sprintf("agi v%s is a development build with no release tag, so self-update cannot tell which release replaces it; install a release with: %s", c.Current, o.installCommand())
		return c
	}
	src, err := o.source()
	if err != nil {
		c.Reason = err.Error()
		return c
	}
	if src.web != githubWeb {
		c.Warning = fmt.Sprintf("%s is set; downloading from %s (test only)", EnvBaseURL, src.web)
	}
	latest, repo, err := src.resolve(ctx, c.Line, c.Channel)
	if errors.Is(err, errNoRelease) {
		c.Reason = fmt.Sprintf("%v; once there is one, run `%s`", err, o.command())
		return c
	}
	if err != nil {
		c.Reason = err.Error()
		if !errors.Is(err, errNoStable) {
			c.Reason += fmt.Sprintf("; check the connection, then run `%s`", o.command())
		}
		return c
	}
	c.Latest, c.Repo = latest, repo
	c.Asset = assetName(latest, o.goos(), o.goarch())
	c.Downgrade = compareRelease(c.Current, latest) > 0
	c.Available = c.LineChanged || in.leavesBranch() || compareRelease(latest, c.Current) > 0 || (o.Force && (c.Downgrade || latest == c.Current))
	if c.Available {
		if err := o.refuseTarget(in, c.Current, latest); err != nil {
			c.Available, c.Reason = false, err.Error()
			return c
		}
	}
	c.Updatable = true
	return c
}

// Result is what Run did.
type Result struct {
	// Updated is true when the binary was replaced by Version.
	Updated bool
	// Version is the installed version afterwards.
	Version string
	// Channel is the channel saved in the receipt.
	Channel string
	// Backup is the previous binary in the restore point (see Restore); empty
	// when nothing was replaced.
	Backup string
	// Message is one sentence for the user.
	Message string
	// Err is the failure, nil on success. On failure the previous binary and
	// receipt are in place unless Inconsistent is set.
	Err error
	// Inconsistent is set when a rollback itself failed.
	Inconsistent bool
	// Reapplied is true when the new binary re-applied the installed items.
	Reapplied bool
	// Notes are what the new binary told while it re-applied, such as where it saved a file the
	// user had edited.
	Notes []string
	// Warning is a problem after a successful update that the user should know about; empty
	// when none.
	Warning string
}

// Run carries out c, the result of CheckForUpdate with the same Options:
// it installs c.Latest after verifying it, or only saves a channel switch.
// A cancelled ctx stops it only before the restore point; what follows always runs to its end.
// After every replaced binary, whether it is newer, older or the same version
// again, it also has the new binary re-apply the installed items.
func Run(ctx context.Context, c Check, o Options) Result {
	fail := func(err error) Result {
		return Result{
			Version: c.Current, Channel: c.Install.receiptChannel(), Err: err,
			Message: fmt.Sprintf("Update failed: %v; the previous version is still installed.", err),
		}
	}
	if !c.Updatable {
		return fail(errors.New(c.Reason))
	}
	in := c.Install
	if !c.Available {
		if !c.ChannelChanged || c.Build != nil || in.leavesBranch() {
			// The receipt of a branch build changes only together with the binary.
			return Result{Version: c.Current, Channel: c.Channel, Message: c.Summary()}
		}
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		ctx = context.WithoutCancel(ctx)
		r := *in.Receipt
		r.follow(o.targetLine(), c.Channel)
		o.progress(StepRestorePoint, "saving a restore point")
		point, err := o.saveRestorePoint(ctx, in)
		if err != nil {
			return fail(err)
		}
		defer point.release()
		if err := writeReceipt(in.ReceiptPath, r); err != nil {
			point.drop()
			return fail(err)
		}
		point.keep()
		msg := fmt.Sprintf("Now following the %s channel; v%s is up to date.", c.Channel, c.Current)
		if c.Downgrade {
			msg = fmt.Sprintf("Now following the %s channel; v%s is newer than its newest release v%s, pass --force to install that.", c.Channel, c.Current, c.Latest)
		}
		return Result{Version: c.Current, Channel: c.Channel, Message: msg}
	}
	res, err := install(ctx, c, o)
	if err != nil {
		res.Err = err
		res.Version, res.Channel = c.Current, in.receiptChannel()
		if res.Inconsistent {
			res.Message = fmt.Sprintf("Update failed: %v, and restoring the previous binary failed; reinstall with: %s", err, version.InstallCommandFor(o.releaseLine()))
		} else {
			res.Message = fmt.Sprintf("Update failed: %v; the previous version is still installed.", err)
		}
		return res
	}
	return res
}

func (i Install) receiptChannel() string {
	if i.Receipt == nil {
		return ""
	}
	return i.Receipt.Follows().Name
}

// leavesBranch reports whether the installed agi is a branch build, which a release then replaces.
func (i Install) leavesBranch() bool {
	_, ok := i.Receipt.branchBuild()
	return ok
}

func (o Options) progress(step Step, detail string) {
	if o.Progress != nil {
		o.Progress(Progress{Step: step, Detail: detail})
	}
}

// install gets c.Latest, as a verified download or a branch build, smoke-tests it, swaps it in, and has
// it re-apply the items.
func install(ctx context.Context, c Check, o Options) (Result, error) {
	in := c.Install
	exe := in.Executable
	dir := filepath.Dir(exe)
	if in.Receipt == nil || in.ReceiptPath == "" {
		return Result{}, errors.New("no install receipt")
	}
	// The temporary directory sits next to the binary so the final rename
	// stays on one filesystem, and only this user can write to it.
	tmp, err := os.MkdirTemp(dir, ".agi-update-")
	if err != nil {
		return Result{}, fmt.Errorf("cannot write to %s: %w", dir, err)
	}
	defer func() {
		// A compiler of a cancelled build can still write for a moment.
		for range 10 {
			if os.RemoveAll(tmp) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	}()

	receipt := *in.Receipt
	get := o.downloadRelease
	if c.Build != nil {
		get = o.buildBranch
	}
	newBin, err := get(ctx, c, tmp, &receipt)
	if err != nil {
		return Result{}, err
	}

	o.progress(StepSmokeTest, "checking that the new agi runs")
	if err := smokeTest(ctx, newBin, c.Latest); err != nil {
		return Result{}, err
	}

	receipt.Version, receipt.InstalledAt = c.Latest, receiptTime(o.timeNow())
	staged, err := stageReceipt(in.ReceiptPath, receipt)
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = os.Remove(staged) }()

	// Until here a cancelled ctx leaves everything as it was. From here on it is ignored: stopping
	// halfway would need a rollback, or skip the re-apply.
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	ctx = context.WithoutCancel(ctx)

	o.progress(StepRestorePoint, "saving a restore point")
	point, err := o.saveRestorePoint(ctx, in)
	if err != nil {
		return Result{}, err
	}
	// Held until the end: no restore may bring the previous version back during the re-apply.
	defer point.release()
	res, err := o.replace(ctx, exe, newBin, tmp, c.Latest, func() error {
		o.progress(StepReceipt, "updating "+in.ReceiptPath)
		if err := os.Rename(staged, in.ReceiptPath); err != nil {
			return fmt.Errorf("could not write the install receipt %s: %w", in.ReceiptPath, err)
		}
		return nil
	})
	if err != nil {
		if res.Inconsistent {
			// The restore point still holds what the rollback could not bring back.
			point.keep()
			err = fmt.Errorf("%w; a copy of the previous binary is at %s", err, point.binary())
		} else {
			point.drop()
		}
		return res, err
	}
	point.keep()
	_ = os.RemoveAll(tmp)
	res = Result{
		Updated: true, Version: c.Latest, Channel: c.Channel, Backup: point.binary(),
		Message: fmt.Sprintf("Updated to v%s (%s)", c.Latest, c.Channel),
	}
	if c.Build != nil {
		res.Message = fmt.Sprintf("Installed v%s, an unsigned build of %s", c.Latest, c.Build)
	}
	o.reapplyWith(ctx, &res, exe, c.Current, false)
	return res, nil
}

// downloadRelease downloads c.Latest to tmp, verifies and extracts it, and records it in r.
func (o Options) downloadRelease(ctx context.Context, c Check, tmp string, r *Receipt) (string, error) {
	// Run is exported, so the Check may be hand-built: only a release version
	// and its own asset name may reach a path or URL.
	if sv, err := version.Parse(c.Latest); err != nil || sv.String() != c.Latest {
		return "", fmt.Errorf("invalid release version %q", c.Latest)
	}
	if c.Asset != assetName(c.Latest, o.goos(), o.goarch()) {
		return "", fmt.Errorf("unexpected release asset %q", c.Asset)
	}
	if err := o.refuseTarget(c.Install, c.Current, c.Latest); err != nil {
		return "", err
	}
	src, err := o.source()
	if err != nil {
		return "", err
	}
	o.progress(StepDownload, fmt.Sprintf("downloading %s from %s", c.Asset, c.Repo))
	checksums, err := src.getBytes(ctx, src.downloadURL(c.Repo, c.Latest, verify.ChecksumsAsset), maxSmallAsset)
	if err != nil {
		return "", fmt.Errorf("could not download %s: %w", verify.ChecksumsAsset, err)
	}
	bundle, err := src.getBytes(ctx, src.downloadURL(c.Repo, c.Latest, verify.BundleAsset), maxSmallAsset)
	if err != nil {
		return "", fmt.Errorf("could not download %s: %w", verify.BundleAsset, err)
	}
	archive := filepath.Join(tmp, c.Asset)
	if err := src.getFile(ctx, src.downloadURL(c.Repo, c.Latest, c.Asset), archive, maxArchiveSize); err != nil {
		return "", fmt.Errorf("could not download %s: %w", c.Asset, err)
	}

	o.progress(StepVerify, "verifying the signature and checksum of "+c.Asset)
	identities, err := identitiesFor(c.Repo, o.targetLine(), c.Latest)
	if err != nil {
		return "", err
	}
	verifier := o.verifyChecksums
	if verifier == nil {
		verifier = o.sigstoreVerifier
	}
	vc, err := verifier(checksums, bundle, identities)
	if err != nil {
		return "", fmt.Errorf("verification failed: %w", err)
	}
	if err := vc.VerifyFile(c.Asset, archive); err != nil {
		return "", fmt.Errorf("verification failed: %w", err)
	}
	sum, err := fileSHA256(archive)
	if err != nil {
		return "", err
	}

	o.progress(StepExtract, "extracting agi")
	newBin := filepath.Join(tmp, binaryName(o.goos()))
	if err := extractBinary(archive, binaryName(o.goos()), newBin); err != nil {
		return "", err
	}

	r.follow(o.targetLine(), c.Channel)
	r.Repo, r.Asset, r.SHA256, r.Signature = c.Repo, c.Asset, sum, SignatureSigstore
	return newBin, nil
}

// replace swaps newBin in for exe, checks that it runs as version want and calls commit, which must
// leave nothing changed when it fails. On any failure the previous binary comes back; Inconsistent
// is set in the result when that failed too. tmp is a temporary folder beside exe that the caller
// removes.
//
// The previous binary waits as <agi>.old only while this runs: the copy that lasts is in the restore
// point. On Windows a running one cannot be removed, and the next start does it.
func (o Options) replace(ctx context.Context, exe, newBin, tmp, want string, commit func() error) (Result, error) {
	o.progress(StepSwap, "replacing "+exe)
	backup := exe + ".old"
	if runtime.GOOS == "windows" {
		// The lock comes first: it stops a second update from moving the backup too.
		release, err := acquireUpdateLock(osFS{}, exe+".updating", time.Now())
		if err != nil {
			return Result{}, err
		}
		defer release()
	}
	// A backup that an earlier version left moves into tmp (removed with it on
	// success) and comes back if this fails.
	before, err := fileSHA256(exe)
	if err != nil {
		return Result{}, err
	}
	prev, err := stashBackup(backup, tmp)
	if err != nil {
		return Result{}, err
	}
	// keepEarlier moves the earlier backup out of tmp, whose removal would delete it, while backup
	// still holds the previous binary.
	keepEarlier := func(cause error) error {
		if prev == "" {
			return cause
		}
		kept := backup + ".earlier"
		if err := os.Rename(prev, kept); err != nil {
			return cause
		}
		return fmt.Errorf("%w; the earlier backup is at %s", cause, kept)
	}
	unstash := func(cause error) error {
		if prev == "" {
			return cause
		}
		if err := os.Rename(prev, backup); err != nil {
			return fmt.Errorf("%w (restoring the earlier backup %s: %v)", cause, backup, err)
		}
		return cause
	}
	target := ""
	if runtime.GOOS == "windows" {
		target = resolveTarget(osFS{}, LauncherTargetPath(o.env()), exe, exe+".new", backup)
	}
	if err := swap(exe, newBin, backup, target); err != nil {
		// On Windows the undo of a failed swap can fail too.
		if sum, serr := fileSHA256(exe); serr != nil || sum != before {
			return Result{Inconsistent: true}, keepEarlier(err)
		}
		return Result{}, unstash(err)
	}
	rollback := func(cause error) (Result, error) {
		if rerr := restore(exe, backup, target); rerr != nil {
			return Result{Inconsistent: true}, keepEarlier(fmt.Errorf("%w (rollback: %v; the previous binary is at %s)", cause, rerr, backup))
		}
		return Result{}, unstash(cause)
	}
	if err := smokeTest(ctx, exe, want); err != nil {
		return rollback(fmt.Errorf("the installed agi failed its check: %w", err))
	}
	if err := commit(); err != nil {
		return rollback(err)
	}
	_ = os.Remove(backup)
	return Result{}, nil
}

// identitiesFor is the set of certificate identities accepted for release ver
// (no leading "v") of repo: the signers of line, the target line, for the
// channel ver belongs to (verify.ChannelIdentities). Releases of any other repository, the archived
// pre-cutover one included, and versions that are not a release of line are
// refused.
func identitiesFor(repo, line, ver string) ([]string, error) {
	if repo != Repo {
		return nil, fmt.Errorf("unknown release repository %s", repo)
	}
	l, channel, ok := classifyTag(ver)
	if !ok || l != line {
		return nil, fmt.Errorf("v%s is not a release of the %s line", ver, line)
	}
	ids := verify.ChannelIdentities(line, channel)
	if len(ids) == 0 {
		return nil, fmt.Errorf("no trusted release identity for %s releases of the %s line", channel, line)
	}
	return ids, nil
}

// FileVerifier checks an archive against verified checksums.
type FileVerifier interface {
	VerifyFile(assetName, path string) error
}

// ChecksumVerifier verifies the checksums file against its bundle for any one
// of identities; only the result may check archives.
type ChecksumVerifier func(checksums, bundle []byte, identities []string) (FileVerifier, error)

// WithChecksumVerifier returns o with v replacing the Sigstore check of the
// checksums file, for tests (see selfupdatetest.WithTestVerifier). Outside a
// go test binary (testing.Testing() is false) it returns o unchanged, so agi
// itself can never skip the signature check.
func WithChecksumVerifier(o Options, v ChecksumVerifier) Options {
	return withChecksumVerifier(o, v, testing.Testing())
}

// withChecksumVerifier sets v on o only when underTest is true.
func withChecksumVerifier(o Options, v ChecksumVerifier, underTest bool) Options {
	if !underTest {
		return o
	}
	o.verifyChecksums = v
	return o
}

// sigstoreVerifier is the production verifier: internal/verify against the
// configured or public-good trust root, narrowed to identities.
func (o Options) sigstoreVerifier(checksums, bundle []byte, identities []string) (FileVerifier, error) {
	trust := verify.Options{TrustedMaterial: o.TrustedMaterial}
	if o.TrustedMaterial == nil {
		var err error
		if trust, err = o.defaultTrust(); err != nil {
			return nil, err
		}
	}
	trust.Identities = identities
	vc, err := verify.VerifyChecksums(o.targetLine(), checksums, bundle, trust)
	if err != nil {
		return nil, err
	}
	return vc, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// smokeTimeout bounds one --version run of a new binary.
const smokeTimeout = 30 * time.Second

// smokeTest runs bin --version and requires it to print want.
func smokeTest(ctx context.Context, bin, want string) error {
	ctx, cancel := context.WithTimeout(ctx, smokeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--version")
	cmd.Stdin = nil
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			err = errors.Join(ctx.Err(), err)
		}
		return fmt.Errorf("agi v%s does not run on this system: %w", want, err)
	}
	if got := strings.TrimSpace(string(out)); got != want {
		return fmt.Errorf("agi reports version %q, expected %s", got, want)
	}
	return nil
}
