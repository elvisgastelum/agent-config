package selfupdate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/ops"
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
// version wrote. Instead, the restored binary re-applies the restored configuration over them, which
// leaves its own records, and what only the replaced version knew is undone. The saved records are
// used only when the current ones are missing or cannot be read. Removals of the guide recorded in
// the current configuration stay in the restored one.
//
// A failure before the binary and the files are in place leaves everything as it was. When agi is
// stopped half way, during the re-apply too, the start-up marker makes the next start re-apply what
// is configured, and another Restore finishes the work.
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
	if !o.reapplyWith(ctx, &res, c.Install.Executable, c.Current, o.itemsWithoutRecords()) {
		// Nothing to re-apply, so nothing to retry on the next start either.
		if err := writeFileState(startup.MarkerPath(o.env()), done.marker); err != nil {
			res.Warning = fmt.Sprintf("could not restore the start-up marker: %v", err)
		}
	}
	res.Notes = append(res.Notes, o.removeLeftovers(done.known, p.Version, res.Reapplied)...)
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
	// marker is the saved start-up marker.
	marker *fileState
	// known has the key of every saved record; nil when the saved records cannot be read.
	known map[string]bool
}

// removeLeftovers undoes the current records that the saved ones do not have and that are not for
// something the restored configuration lists. The re-apply of the restored version leaves an item or
// a runtime alone that only the replaced version knows, and does not run when the configuration
// lists nothing. This comes after it, because it hands what it knows of a replaced hook entry on to
// the new one. What it wrote itself stays when its version is another one than the running one, whose
// catalog may not know it. That version also reads the configuration with the item names in it, so what
// is under a newer name of a listed item goes. The records of a project whose folder is missing stay:
// nothing can be undone there now, and without them no version would find the files later. It returns
// notes about files that stayed edited.
func (o Options) removeLeftovers(known map[string]bool, restored string, reapplied bool) []string {
	if known == nil {
		return nil
	}
	engine := app.New(o.env()).Engine
	names, otherVersion := catalog.ConfigOptions(), reapplied && restored != o.current()
	if otherVersion {
		names.Renames = nil
	}
	// A file that is not valid JSON would load as one that lists nothing.
	err := config.CheckFile(o.env().ConfigPath())
	var cfg config.Config
	if err == nil {
		cfg, err = config.LoadWith(o.env().ConfigPath(), names)
	}
	var results []ops.UndoResult
	if err == nil {
		results, err = engine.Uninstall(func(r *manifest.Record) bool {
			written := otherVersion && r.Version != nil && *r.Version == restored
			return !written && !known[manifest.RecordKey(r)] && !listed(cfg, r) && !folderMissing(r)
		}, false)
	}
	if err == nil {
		var pruned []ops.UndoResult
		pruned, err = hookcmd.PruneShim(engine, false)
		results = append(results, pruned...)
	}
	var notes []string
	for _, r := range results {
		if r.Outcome == ops.UndoKeptModified {
			notes = append(notes, fmt.Sprintf("%s was installed since, but it was edited, so it stays: %s", r.Record.Path, r.Note))
		}
	}
	if err != nil {
		notes = append(notes, fmt.Sprintf("warning: some of what was installed since could not be removed: %v; run `agent-config status` to list it", err))
	}
	return notes
}

// folderMissing reports whether r is for a project whose folder is not there, such as one on a disk
// that is not mounted.
func folderMissing(r *manifest.Record) bool {
	if r.Item == nil {
		return false
	}
	_, project := catalog.ParseEntryKey(*r.Item)
	if project == "" {
		return false
	}
	_, err := os.Stat(project)
	return err != nil
}

// listed reports whether r is for an item, runtime and component that cfg lists, also when r still has
// the old name of the item. A record of the retired component counts when cfg names it: the restored
// version still has it, and only its own re-apply decides. The hook shim counts as listed, because only
// the hooks that remain decide about it.
func listed(cfg config.Config, r *manifest.Record) bool {
	if r.Item == nil || *r.Item == hookcmd.ShimItem {
		return true
	}
	is := func(item, project string) bool {
		key := catalog.EntryKey(item, project)
		return key == *r.Item || key == catalog.CurrentKey(*r.Item)
	}
	for _, e := range cfg.Unknown {
		if is(e.Item, e.Project) {
			return true
		}
	}
	for _, e := range cfg.Catalog {
		if is(e.Item, e.Project) {
			return (r.Runtime == "" || slices.Contains(e.Runtimes, r.Runtime)) &&
				(e.Item != config.LadderItem || r.Component == "" || slices.Contains(cfg.Components, r.Component) ||
					r.Component == config.RetiredComponent && cfg.ListedRetiredComponent())
		}
	}
	return false
}

// itemsWithoutRecords reports whether the configuration lists items and the records are empty, as after
// a full uninstall. The marker contract sees nothing to re-apply then, so Restore asks for it.
func (o Options) itemsWithoutRecords() bool {
	m, err := manifest.Load(o.env().StatePaths().Manifest)
	if err != nil || len(m.Records) > 0 {
		return false
	}
	cfg, err := config.LoadWith(o.env().ConfigPath(), catalog.ConfigOptions())
	return err == nil && len(cfg.Catalog)+len(cfg.Unknown) > 0
}

// A Restore that finishes an interrupted one may find a config.json with other bytes than the one to
// restore and the replaced one: an edit, or agi's own layout after a re-apply. It keeps it under the
// first free editedConfig name, beside the replaced state. editedConfigs matches every such copy.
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
	// Carried before saveNext, so an interrupted restore does not take its own config for an edit.
	if cfg := live[savedConfig]; cfg != nil {
		var data []byte
		mode := cfg.mode
		if old := state[savedConfig]; old != nil {
			data, mode = old.data, old.mode
		}
		if carried := config.CarryGuideRemoval(cfg.data, data); !bytes.Equal(carried, data) {
			state[savedConfig] = &fileState{data: carried, mode: mode}
		}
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
	if err := startup.PinMarker(env); err != nil {
		return out, false, errors.Join(err, forget())
	}
	want := map[string]*fileState{}
	for _, name := range []string{savedReceipt, savedConfig, savedMigrations} {
		want[name] = state[name]
	}
	if _, err := manifest.Load(env.StatePaths().Manifest); err != nil || live[savedManifest] == nil {
		want[savedManifest] = state[savedManifest]
	}
	if old, err := manifest.Load(filepath.Join(current, savedManifest)); err == nil {
		out.known = map[string]bool{}
		for _, r := range old.Records {
			out.known[manifest.RecordKey(r)] = true
		}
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
	out.marker = state[savedMarker]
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

// leftBy reports whether the binary and receipt of in are those of the replaced state p or of the
// one to restore, as an interrupted Restore leaves them. Anything else was installed since.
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

// saveNext saves the installed version and live as next. When an interrupted Restore had started to
// change things, its next is kept and resumed is true: what is installed may be a mix by now.
// savedSum is the checksum of the binary to restore.
func (o Options) saveNext(ctx context.Context, dir string, in Install, live, state map[string]*fileState, savedSum string) (resumed bool, err error) {
	next := filepath.Join(dir, pointNext)
	started := filepath.Join(next, pointStarted)
	if exists(osFS{}, started) {
		if p, replaced, err := loadPoint(next); err == nil && p.leftBy(in, live, replaced, state, savedSum) {
			cfg := live[savedConfig]
			if cfg == nil || state[savedConfig].sameData(cfg) || replaced[savedConfig].sameData(cfg) {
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
