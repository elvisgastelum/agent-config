package selfupdate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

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
// stopped half way, during the re-apply too, the start-up marker makes the next start re-apply what is
// configured, and another Restore finishes the work.
func Restore(ctx context.Context, c RestoreCheck, o Options) Result {
	res := Result{Version: c.Current, Channel: c.Install.receiptChannel()}
	if !c.Restorable {
		res.Err = errors.New(c.Reason)
		res.Message = "Restore failed: " + c.Reason + "; nothing was changed."
		return res
	}
	dir, release, err := openPoints(o.env())
	var done restored
	inconsistent := false
	if err == nil {
		// Held until the end: no update may take the restore point's place during the re-apply.
		defer release()
		done, inconsistent, err = o.restoreFiles(ctx, c, dir)
	}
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
	if !o.reapplyWith(ctx, &res, c.Install.Executable, c.Current, done.uninstalledSince && o.hasItems()) {
		o.finishWithoutItems(ctx, &res, c.Install, done)
	}
	// Only now does the replaced state become the restore point: until here another Restore must
	// carry on with this one instead of undoing it.
	current := filepath.Join(dir, pointCurrent)
	if err := promotePoint(dir, pointNext); err != nil {
		res.Notes = append(res.Notes, fmt.Sprintf("the replaced version could not be made the new restore point: %v", err))
		return res
	}
	_ = os.RemoveAll(filepath.Join(dir, pointPrevious))
	if edited, err := filepath.Glob(filepath.Join(current, editedConfigs)); err == nil && len(edited) > 0 {
		res.Notes = append(res.Notes, "config.json was changed after an interrupted restore; copies are kept until the next update or restore: "+strings.Join(edited, ", "))
	}
	return res
}

// restored is what restoreFiles leaves for the re-apply.
type restored struct {
	state map[string]*fileState
	// installedSince is true when the records have an entry that the saved ones lack.
	installedSince bool
	// uninstalledSince is true when the records are empty and the saved ones are not. The marker
	// contract sees nothing to re-apply then, so Restore asks for it.
	uninstalledSince bool
}

// hasItems reports whether the global configuration can be read and lists items.
func (o Options) hasItems() bool {
	cfg, err := config.LoadWith(o.env().ConfigPath(), catalog.ConfigOptions())
	return err == nil && len(cfg.Catalog)+len(cfg.Unknown) > 0
}

// editedConfig is a config.json found by the Restore that finishes an interrupted one, when it is
// neither the one to restore nor the replaced one. It is kept beside the replaced state, and one from
// yet another try gets the next number.
const (
	editedConfig  = "config.edited-%d.json"
	editedConfigs = "config.edited-*.json"
)

// restoreFiles does the part of Restore that is undone when it fails.
func (o Options) restoreFiles(ctx context.Context, c RestoreCheck, dir string) (out restored, inconsistent bool, err error) {
	env, in := o.env(), c.Install
	exe := in.Executable
	if err := in.checkUnchanged(); err != nil {
		return out, false, err
	}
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
	resumed, err := o.saveNext(ctx, dir, in, live, state, saved.SHA256)
	if err != nil {
		return out, false, fmt.Errorf("could not save a restore point: %w", err)
	}
	// What an interrupted Restore saved is still needed when this one fails.
	forget := func() error {
		if resumed {
			return nil
		}
		return os.RemoveAll(next)
	}
	// From here a stopped restore is repaired by the next start of either version.
	if err := startup.WriteMarker(env, version.FirstGoVersion); err != nil {
		return out, false, errors.Join(err, forget())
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
		out.uninstalledSince = len(liveRecords.Records) == 0 && len(old.Records) > 0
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
		return out, false, errors.Join(err, writeFileState(startup.MarkerPath(env), live[savedMarker]), forget())
	}
	out.state = state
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

// leftBy reports whether the binary and receipt of in are those of the replaced state p or of the one
// to restore, as an interrupted Restore leaves them. Anything else was installed since.
func (p Point) leftBy(in Install, live, replaced, state map[string]*fileState, savedSum string) bool {
	r := live[savedReceipt]
	if !r.equal(replaced[savedReceipt]) && !r.equal(state[savedReceipt]) {
		return false
	}
	sum, err := fileSHA256(in.Executable)
	return err == nil && (sum == savedSum || slices.ContainsFunc(p.Files, func(f PointFile) bool {
		return f.Name == savedBinary && f.SHA256 == sum
	}))
}

// sameConfig reports whether two configurations say the same. agi writes them in its own layout when it
// re-applies, so other bytes are not yet an edit.
func sameConfig(a, b *fileState) bool {
	if a == nil || b == nil {
		return a == b
	}
	if bytes.Equal(a.data, b.data) {
		return true
	}
	// Parse reads what is not JSON as the defaults.
	if !json.Valid(a.data) || !json.Valid(b.data) {
		return false
	}
	x, errX := config.Parse(a.data, catalog.ConfigOptions())
	y, errY := config.Parse(b.data, catalog.ConfigOptions())
	return errX == nil && errY == nil && bytes.Equal(x.Marshal(), y.Marshal())
}

// saveNext saves the installed version and live as next. When an interrupted Restore had started to
// change things, its next is kept and resumed is true: what is installed may be a mix by now. savedSum
// is the checksum of the binary to restore.
func (o Options) saveNext(ctx context.Context, dir string, in Install, live, state map[string]*fileState, savedSum string) (resumed bool, err error) {
	next := filepath.Join(dir, pointNext)
	started := filepath.Join(next, pointStarted)
	if exists(osFS{}, started) {
		if p, replaced, err := loadPoint(next); err == nil && p.leftBy(in, live, replaced, state, savedSum) {
			cfg := live[savedConfig]
			if cfg == nil || sameConfig(cfg, state[savedConfig]) || sameConfig(cfg, replaced[savedConfig]) {
				return true, nil
			}
			for i := 1; ; i++ {
				_, err := writePrivate(filepath.Join(next, fmt.Sprintf(editedConfig, i)), bytes.NewReader(cfg.data))
				if !errors.Is(err, fs.ErrExist) {
					return true, err
				}
			}
		}
	}
	if err := os.RemoveAll(next); err != nil {
		return false, err
	}
	if err := o.writePoint(ctx, dir, pointNext, in, live); err != nil {
		return false, err
	}
	if _, err := writePrivate(started, bytes.NewReader(nil)); err != nil {
		return false, errors.Join(err, os.RemoveAll(next))
	}
	return false, nil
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
