package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/startup"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// RestoreCheck is what CheckRestore found.
type RestoreCheck struct {
	// Install is the detected install of the binary.
	Install Install
	// Restorable is true when Restore may bring Point back.
	Restorable bool
	// Reason says why not when Restorable is false.
	Reason string
	// Current is the running version.
	Current string
	// Point is the restore point; zero when there is none that can be read.
	Point Point
}

// PackageManaged reports whether a package manager owns the binary, which then has no restore point.
func (c RestoreCheck) PackageManaged() bool { return c.Install.Manager() != "" }

// Summary is the one-line status for the user.
func (c RestoreCheck) Summary() string {
	switch {
	case c.PackageManaged():
		return Check{Install: c.Install}.Summary()
	case !c.Restorable:
		return "cannot restore: " + c.Reason
	}
	return fmt.Sprintf("restore v%s (%s, %s line) with the configuration saved on %s; v%s is installed now",
		c.Point.Version, c.Point.Channel, c.Point.Line, c.Point.savedDate(), c.Current)
}

// CheckRestore looks for the restore point and checks its files against their checksums. It uses no
// network and changes nothing.
func CheckRestore(o Options) RestoreCheck {
	in := Detect(o.Executable, o.env())
	c := RestoreCheck{Install: in, Current: o.current()}
	if !in.SelfManaged() {
		switch {
		case in.ReceiptErr != nil:
			c.Reason = fmt.Sprintf("the install receipt cannot be used (%v); reinstall with: %s", in.ReceiptErr, o.installCommand())
		case in.Method == MethodUnknown:
			c.Reason = fmt.Sprintf("no install receipt next to %s, so agi does not know how it was installed; reinstall with: %s", in.Executable, o.installCommand())
		default:
			c.Reason = "installed with " + in.Manager()
		}
		return c
	}
	p, _, err := loadPoint(currentPoint(RestoreDir(o.env())))
	if err == nil {
		err = p.belongsTo(in)
	}
	if err != nil {
		c.Reason = err.Error()
		return c
	}
	c.Point, c.Restorable = p, true
	return c
}

func (p Point) belongsTo(in Install) error {
	if !sameExecutable(p.Executable, in.Executable) {
		return fmt.Errorf("the restore point is for %s, not for %s", p.Executable, in.Executable)
	}
	return nil
}

// Restore brings back the restore point that c, the result of CheckRestore with the same Options,
// describes: the binary, the receipt and the global configuration as they were. The state it
// replaces becomes the restore point, so a second Restore undoes the first.
//
// The records are not copied back, because they must describe what is on disk, which the replaced
// version wrote. The restored binary re-applies the restored configuration over them instead: that
// removes what only the replaced version wrote and leaves its own records. The saved records are
// used only when the current ones are missing or cannot be read.
//
// A failure before the binary and the files are in place leaves everything as it was. When agi is
// stopped half way, the start-up marker makes the next start re-apply what is configured, and
// another Restore finishes the work.
func Restore(ctx context.Context, c RestoreCheck, o Options) Result {
	res := Result{Version: c.Current, Channel: c.Install.receiptChannel()}
	if !c.Restorable {
		res.Err = errors.New(c.Reason)
		res.Message = "Restore failed: " + c.Reason + "; nothing was changed."
		return res
	}
	done, inconsistent, err := o.restoreFiles(ctx, c)
	if err != nil {
		res.Err, res.Inconsistent = err, inconsistent
		if inconsistent {
			res.Message = fmt.Sprintf("Restore failed: %v, and putting the installed version back failed; reinstall with: %s", err, version.InstallCommandFor(o.releaseLine()))
		} else {
			res.Message = fmt.Sprintf("Restore failed: %v; the installed version and configuration are unchanged.", err)
		}
		return res
	}
	p := c.Point
	res = Result{
		Updated: true, Version: p.Version, Channel: p.Channel,
		Message: fmt.Sprintf("Restored v%s (%s) and its configuration", p.Version, p.Channel),
	}
	if done.leftover != nil {
		res.Notes = append(res.Notes, fmt.Sprintf("the replaced version could not be kept as the new restore point: %v", done.leftover))
	}
	notes := res.Notes
	if !o.reapplyWith(ctx, &res, c.Install.Executable, c.Current) {
		o.finishWithoutItems(ctx, &res, c.Install, done)
	}
	res.Notes = append(notes, res.Notes...)
	return res
}

// restored is what restoreFiles leaves for the re-apply.
type restored struct {
	state map[string]*fileState
	// installedSince is true when the records have an entry that the saved ones lack.
	installedSince bool
	// leftover is why the replaced state is not the restore point.
	leftover error
}

// restoreFiles does the part of Restore that is undone when it fails.
func (o Options) restoreFiles(ctx context.Context, c RestoreCheck) (out restored, inconsistent bool, err error) {
	env, in := o.env(), c.Install
	exe := in.Executable
	dir, release, err := openPoints(env)
	if err != nil {
		return out, false, err
	}
	defer release()
	if err := settlePoints(dir); err != nil {
		return out, false, err
	}
	current, next := filepath.Join(dir, pointCurrent), filepath.Join(dir, pointNext)
	p, state, err := loadPoint(currentPoint(dir))
	if err != nil {
		return out, false, err
	}
	if err := p.belongsTo(in); err != nil {
		return out, false, err
	}
	if !slices.Equal(p.Files, c.Point.Files) || p.Version != c.Point.Version {
		return out, false, errors.New("the restore point changed since it was checked; run the command again")
	}
	live, err := readState(env, in)
	if err != nil {
		return out, false, err
	}

	tmp, err := os.MkdirTemp(filepath.Dir(exe), ".agi-update-")
	if err != nil {
		return out, false, fmt.Errorf("cannot write to %s: %w", filepath.Dir(exe), err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	newBin := filepath.Join(tmp, binaryName(o.goos()))
	if err := copyFile(filepath.Join(current, savedBinary), newBin); err != nil {
		return out, false, err
	}
	// The copy that will run is checked, not only the saved file.
	saved := p.Files[slices.IndexFunc(p.Files, func(f PointFile) bool { return f.Name == savedBinary })]
	if sum, err := fileSHA256(newBin); err != nil || sum != saved.SHA256 {
		return out, false, damaged(current, savedBinary+" does not match its checksum")
	}
	if err := os.Chmod(newBin, fs.FileMode(saved.Mode).Perm()); err != nil {
		return out, false, err
	}
	o.progress(StepSmokeTest, "checking that the saved agi runs")
	if err := smokeTest(ctx, newBin, p.Version); err != nil {
		return out, false, err
	}

	o.progress(StepRestorePoint, "saving the installed version as the new restore point")
	if err := o.saveNext(dir, in, live, saved.SHA256); err != nil {
		return out, false, fmt.Errorf("could not save a restore point: %w", err)
	}
	// From here a stopped restore is repaired by the next start of either version.
	if err := startup.WriteMarker(env, version.FirstGoVersion); err != nil {
		return out, false, errors.Join(err, os.RemoveAll(next))
	}
	want := map[string]*fileState{}
	for _, name := range []string{savedReceipt, savedConfig, savedMigrations} {
		want[name] = state[name]
	}
	liveRecords, liveErr := manifest.Load(env.StatePaths().Manifest)
	if liveErr != nil || live[savedManifest] == nil {
		want[savedManifest] = state[savedManifest]
	} else if old, err := manifest.Load(filepath.Join(current, savedManifest)); err == nil {
		known := map[string]bool{}
		for _, r := range old.Records {
			known[manifest.RecordKey(r)] = true
		}
		out.installedSince = slices.ContainsFunc(liveRecords.Records, func(r *manifest.Record) bool { return !known[manifest.RecordKey(r)] })
	}
	put := func() error {
		// In the order of savedState: the receipt, which names the version that runs, goes first.
		for i, name := range savedState {
			f, ok := want[name]
			if !ok || f.equal(live[name]) {
				continue
			}
			path := statePath(env, in, name)
			if err := writeFileState(path, f); err != nil {
				return undoFiles(fmt.Errorf("could not restore %s: %w", path, err), savedState[:i], func(done string) error {
					if _, ok := want[done]; !ok || want[done].equal(live[done]) {
						return nil
					}
					return writeFileState(statePath(env, in, done), live[done])
				})
			}
		}
		return nil
	}
	res, err := o.replace(ctx, exe, newBin, tmp, p.Version, put)
	if err != nil {
		if res.Inconsistent || errors.Is(err, errUndoFailed) {
			// next still holds the installed version and its files.
			return out, true, fmt.Errorf("%w; a copy of what was installed is in %s", err, next)
		}
		return out, false, errors.Join(err, writeFileState(startup.MarkerPath(env), live[savedMarker]), os.RemoveAll(next))
	}
	out.state = state
	if err := promotePoint(dir, pointNext); err != nil {
		out.leftover = err
	} else {
		_ = os.RemoveAll(filepath.Join(dir, pointPrevious))
	}
	return out, false, nil
}

// errUndoFailed marks a failure that left some of the files changed.
var errUndoFailed = errors.New("undoing it failed")

// undoFiles runs undo on every one of names and returns cause, with errUndoFailed when one failed.
func undoFiles(cause error, names []string, undo func(name string) error) error {
	var errs []error
	for _, name := range names {
		errs = append(errs, undo(name))
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("%w (%w: %v)", cause, errUndoFailed, err)
	}
	return cause
}

// saveNext saves the installed version and live as next. The one that an interrupted Restore left is
// kept when that Restore had already put the saved binary, whose checksum is savedSum, in place: the
// files may be a mix of both states by now.
func (o Options) saveNext(dir string, in Install, live map[string]*fileState, savedSum string) error {
	next := filepath.Join(dir, pointNext)
	if exists(osFS{}, next) {
		sum, err := fileSHA256(in.Executable)
		if err != nil {
			return err
		}
		if sum == savedSum {
			if _, _, err := loadPoint(next); err == nil {
				return nil
			}
		}
		if err := os.RemoveAll(next); err != nil {
			return err
		}
	}
	return o.writePoint(dir, pointNext, in, live)
}

// finishWithoutItems ends a Restore whose configuration has nothing to re-apply. Items installed
// since the restore point was saved are then removed by the restored binary, since no saved item
// makes a re-apply do it, and the saved start-up marker comes back.
func (o Options) finishWithoutItems(ctx context.Context, res *Result, in Install, r restored) {
	env := o.env()
	cfg, err := config.LoadWith(env.ConfigPath(), catalog.ConfigOptions())
	if r.installedSince && err == nil && len(cfg.Catalog)+len(cfg.Unknown) == 0 {
		o.progress(StepReapply, "removing the items installed since")
		notes, err := o.runInstalled(ctx, in.Executable, "uninstall")
		res.Notes = append(res.Notes, notes...)
		if err != nil {
			res.Notes = append(res.Notes, fmt.Sprintf("some files of the items installed since could not be removed: %v; run `agent-config status` to list them", err))
		}
		// uninstall saves the configuration in its own form.
		for _, name := range []string{savedConfig, savedMigrations} {
			if err := writeFileState(statePath(env, in, name), r.state[name]); err != nil {
				res.Warning = fmt.Sprintf("could not restore %s: %v", statePath(env, in, name), err)
			}
		}
	}
	if err := writeFileState(startup.MarkerPath(env), r.state[savedMarker]); err != nil {
		res.Warning = fmt.Sprintf("could not restore the start-up marker: %v", err)
	}
}
