package startup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/handoff/detect"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/private"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// MarkerFile is the name of the start-up re-apply marker, stored in the state directory.
//
// # The marker contract
//
// The marker says "the start-up re-apply is done for version X". It is a JSON object followed
// by a newline, for example {"format":1,"version":"0.31.0"}, where version is the agi version
// whose start-up re-apply finished. Reapply writes it after every re-apply; self-update writes it
// through ForceReapply, PinMarker and FinishReapply; any other writer uses WriteMarker.
//
// The reader (Reapply) re-applies the saved configuration when the running binary is newer
// than the marker's version. So:
//
//   - A package-manager upgrade needs no writer: the new binary is newer than the marker, or
//     than the version stamped on the manifest records when no marker exists yet.
//   - A writer that wants a re-apply on the next start writes an older version than the
//     running one. Deleting the marker is not enough: without a marker the baseline is the
//     highest version stamped on the manifest records, which a finished re-apply,
//     also one without changes, has already raised to the running version.
//   - A writer that has just re-applied for the running version writes that version, which
//     suppresses the start-up re-apply.
//   - A re-apply that fails writes the version it started from (the old baseline), so the
//     running binary stays newer and the next start retries.
//   - "tried":true, left out otherwise, says no `install --yes` is to take the marker for
//     self-update's: a start already tried to re-apply from that version, or self-update pinned
//     it and tells its child by EnvRefresh. A marker at version.FirstGoVersion without it was
//     pinned by an older self-update, which does not set the variable, and the first
//     `install --yes` that sees it is that re-apply (TakeRefresh).
//   - A marker whose format is greater than MarkerFormat comes from a newer agi: it is never
//     acted on and is left alone, except by PinMarker.
//   - A marker that cannot be read as JSON, or has no version, counts as absent and is
//     rewritten after the next re-apply.
const MarkerFile = "startup-reapply.json"

// MarkerFormat is the format of the marker this agi reads and writes.
const MarkerFormat = 1

// EnvRefresh marks the `install --yes` that self-update spawns as its re-apply. The marker alone
// cannot: it is pinned as tried, so that an install the user types is never taken for that child.
const EnvRefresh = "AGI_SELF_UPDATE_REFRESH"

// Marker is the content of the marker file.
type Marker struct {
	// Format is MarkerFormat.
	Format int `json:"format"`
	// Version is the agi version whose start-up re-apply finished.
	Version string `json:"version"`
	// Tried says no `install --yes` is to take this marker for self-update's re-apply.
	Tried bool `json:"tried,omitempty"`
}

// MarkerPath is where the marker lives: in the state directory.
func MarkerPath(p paths.Paths) string {
	return filepath.Join(p.StatePaths().Dir, MarkerFile)
}

// ReadMarker reads the marker. A missing file, a file that is not valid JSON and a marker
// without a version are all ok=false with no error (they count as absent and get rewritten);
// any other read error is returned.
func ReadMarker(p paths.Paths) (m Marker, ok bool, err error) {
	data, err := os.ReadFile(MarkerPath(p))
	if errors.Is(err, os.ErrNotExist) {
		return Marker{}, false, nil
	}
	if err != nil {
		return Marker{}, false, err
	}
	if err := json.Unmarshal(data, &m); err != nil || m.Version == "" {
		return Marker{}, false, nil
	}
	return m, true, nil
}

// WriteMarker records that the start-up re-apply is done for version v. It creates the state
// directory and replaces the file atomically.
func WriteMarker(p paths.Paths, v string) error {
	return writeMarker(p, Marker{Version: v})
}

// writeMarker is WriteMarker for a whole marker; the format is always MarkerFormat.
func writeMarker(p paths.Paths, m Marker) error {
	dir := p.StatePaths().Dir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	m.Format = MarkerFormat
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, MarkerFile+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, err = tmp.Write(append(data, '\n'))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(name, 0o644)
	}
	if err == nil {
		err = os.Rename(name, MarkerPath(p))
	}
	if err != nil {
		_ = os.Remove(name)
	}
	return err
}

// goEra reports the highest record version of a manifest of the Go era: at least one record,
// and every record carries a version that parses and is not from the TypeScript era.
func goEra(m *manifest.Manifest) (highest string, ok bool) {
	if m == nil || len(m.Records) == 0 {
		return "", false
	}
	var top version.Semver
	for i, r := range m.Records {
		if r.Version == nil || version.IsTSEra(*r.Version) {
			return "", false
		}
		v, err := version.Parse(*r.Version)
		if err != nil {
			return "", false
		}
		if i == 0 || version.Compare(v, top) > 0 {
			top = v
			highest = *r.Version
		}
	}
	return highest, true
}

// Reapply re-applies the saved configuration once after the binary became newer than the
// version that last applied it (a package-manager upgrade, which cannot run a re-apply
// itself). It tells what it changed on w and writes the marker when it is done.
//
// Every check that decides to skip (see reapplyDue) comes before anything touches the disk and
// returns nil. An apply that failed returns an error and pins the marker to the baseline, so the
// next start tries again. Of several starts at the same time one re-applies and the others wait
// for it: two at once would each take the files of the other for the user's own.
//
// The re-apply also adds the default item beside what is saved at user scope (see
// app.AddDefaultItem); the configuration is then saved even when no file changes. When it cannot
// be saved, the default item is left out: agi would forget that it added it.
func Reapply(a *app.App, w io.Writer) error {
	if _, _, ok, err := reapplyDue(a); !ok || err != nil {
		return err
	}
	p := a.Paths()
	bin := a.Version()
	release, err := lockReapply(p)
	if err != nil {
		return err
	}
	defer release()
	// Again, because another start may have re-applied while this one waited.
	baseline, cfg, ok, err := reapplyDue(a)
	if !ok || err != nil {
		return err
	}
	key, note := a.AddDefaultItem(&cfg, false)
	if key != "" {
		if err := canWrite(p.ConfigPath()); err != nil {
			key = ""
			note = fmt.Sprintf("%s was not added: %s cannot be written. Make it writable, then run `agi install` to add it.", app.DefaultItem, a.Tildify(p.ConfigPath()))
			if cfg, err = a.LoadConfig(); err != nil {
				return err
			}
		}
	}
	plan, err := a.BuildPlan(cfg, nil)
	if err != nil {
		return err
	}
	if note != "" {
		plan.Notes = append(plan.Notes, note)
	}
	// Nothing else tells the user that an upgrade left them a choice, and they need not run `agi install`.
	for _, line := range plan.Undecided {
		_, _ = fmt.Fprintf(w, "agent-config: %s\n", line)
	}
	if key == "" && len(plan.Changes()) == 0 {
		// Nothing to change: leave the configuration file alone, record the version and bring the
		// installed records up to date.
		if err := a.Engine.ConfirmPlan(plan.Ops); err != nil {
			return keepBaseline(p, baseline, err)
		}
		printNotes(w, plan.Notes)
		return WriteMarker(p, bin)
	}
	res, err := a.Apply(cfg, plan)
	if err != nil {
		return keepBaseline(p, baseline, err)
	}
	printNotes(w, res.Notes)
	if len(res.Errors) > 0 {
		var msgs []string
		for _, e := range res.Errors {
			msgs = append(msgs, fmt.Sprintf("%s (%s): %s", e.Op.Label, a.Tildify(e.Op.Path), e.Err))
		}
		return keepBaseline(p, baseline, errors.New(strings.Join(msgs, "; ")))
	}
	seen := map[string]bool{}
	var scopes []string
	user := false
	for _, pl := range res.Changes() {
		// An item key without a project (the hook shim) belongs to the user scope.
		project := ""
		if strings.Contains(pl.Op.Item, "@") {
			_, project = catalog.ParseEntryKey(pl.Op.Item)
		}
		switch {
		case project == "" || !filepath.IsAbs(project):
			user = true
		case !seen[project]:
			seen[project] = true
			scopes = append(scopes, a.Tildify(project))
		}
	}
	slices.Sort(scopes)
	if user {
		scopes = append([]string{"user scope"}, scopes...)
	}
	if len(scopes) > 0 {
		_, _ = fmt.Fprintf(w, "agent-config: re-applied the configuration for %s after an upgrade: %s\n", bin, strings.Join(scopes, ", "))
	}
	return WriteMarker(p, bin)
}

// reapplyDue reports whether the saved configuration is to be re-applied, with the version it was
// last applied by and the configuration. It only reads. It is not due with a binary version that is
// not semver, a manifest that is missing, unreadable or not entirely from the Go era, a binary that
// is not newer than the baseline, a TypeScript install not yet taken over (finish-upgrade stays
// opt-in), and an empty configuration (which would plan every install as a removal). The baseline
// is the marker's version, else the highest version stamped on the manifest records.
func reapplyDue(a *app.App) (baseline string, cfg config.Config, ok bool, err error) {
	p := a.Paths()
	bin := a.Version()
	if _, err := version.Parse(bin); err != nil {
		return "", cfg, false, nil
	}
	m, err := manifest.Load(p.StatePaths().Manifest)
	if err != nil {
		return "", cfg, false, nil
	}
	baseline, ok = goEra(m)
	if !ok {
		return "", cfg, false, nil
	}
	marker, found, err := ReadMarker(p)
	if err != nil {
		return "", cfg, false, err
	}
	if found {
		if marker.Format > MarkerFormat {
			return "", cfg, false, nil
		}
		if _, err := version.Parse(marker.Version); err == nil {
			baseline = marker.Version
		}
	}
	if !version.IsNewer(bin, baseline) || detect.FindTSInstall(p).Found() {
		return "", cfg, false, nil
	}
	cfg, err = a.LoadConfig()
	if err != nil {
		return "", cfg, false, err
	}
	return baseline, cfg, len(cfg.Catalog) > 0, nil
}

// lockFile is the file in the state directory that a re-apply holds locked. It stays there.
const lockFile = "startup-reapply.lock"

// lockWait is how long a start waits for the re-apply of another one. Tests change it.
var lockWait = 10 * time.Second

// lockReapply takes the lock of the re-apply, between processes. Where the file cannot be locked,
// as on some network file systems, the re-apply runs without it.
func lockReapply(p paths.Paths) (release func(), err error) {
	file := filepath.Join(p.StatePaths().Dir, lockFile)
	deadline := time.Now().Add(lockWait)
	for {
		release, err := private.Lock(file)
		switch {
		case err == nil:
			return release, nil
		case !errors.Is(err, private.ErrLocked):
			return func() {}, nil
		case !time.Now().Before(deadline):
			return nil, fmt.Errorf("another agi has been re-applying for %s", lockWait)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// canWrite reports why the file at path cannot be written. It leaves the file as it is.
func canWrite(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	return f.Close()
}

func printNotes(w io.Writer, notes []string) {
	for _, n := range notes {
		_, _ = fmt.Fprintf(w, "agent-config: %s\n", n)
	}
}

// keepBaseline returns err after pinning the marker to the baseline the failed re-apply started
// from. A partial apply stamps the running version on the records it wrote, so without a
// marker the next start would take that as its baseline and never retry; with the old baseline
// pinned, the running binary stays newer and the next start re-applies again.
func keepBaseline(p paths.Paths, baseline string, err error) error {
	if werr := writeMarker(p, Marker{Version: baseline, Tried: true}); werr != nil {
		return errors.Join(err, werr)
	}
	return err
}

// ForceReapply prepares a re-apply by a binary that is not necessarily newer than the one that
// applied last: self-update calls it after every replaced binary, and then runs the new one, since
// the old binary cannot apply the new one's content. It pins the marker to the oldest version, as
// tried, so that every start of the new binary re-applies until one succeeds, even when self-update
// is interrupted.
//
// needed is false, with nothing written, when nothing is there to re-apply: a manifest that is
// missing, unreadable, empty or not entirely from the Go era, a TypeScript install not yet taken
// over, or a configuration that has no items or cannot be read. A marker from a newer format is
// left alone, but the re-apply is still needed.
func ForceReapply(p paths.Paths) (needed bool, err error) {
	m, err := manifest.Load(p.StatePaths().Manifest)
	if err != nil {
		return false, nil
	}
	if _, ok := goEra(m); !ok {
		return false, nil
	}
	if detect.FindTSInstall(p).Found() {
		return false, nil
	}
	if config.CheckFile(p.ConfigPath()) != nil {
		return false, nil
	}
	// The items this binary does not know count: the new one may have them.
	cfg, err := config.LoadWith(p.ConfigPath(), catalog.ConfigOptions())
	if err != nil || len(cfg.Catalog)+len(cfg.Unknown) == 0 {
		return false, nil
	}
	return true, writeUnlessNewer(p, pinnedMarker)
}

// pinnedMarker is the oldest version, as tried: every binary is newer than it.
var pinnedMarker = Marker{Version: version.FirstGoVersion, Tried: true}

// PinMarker writes pinnedMarker over whatever is there, also a newer format or a file that cannot
// be read: Restore puts an older binary in place, which must be able to read it and retry.
func PinMarker(p paths.Paths) error { return writeMarker(p, pinnedMarker) }

// TakeRefresh reports whether an older self-update, which does not set EnvRefresh, pinned the
// marker and no start has tried yet. It marks the marker as tried, so that an install typed after
// a failed or killed re-apply is not taken for self-update's again.
func TakeRefresh(p paths.Paths) bool {
	m, found, err := ReadMarker(p)
	if err != nil || !found || m.Format > MarkerFormat || m.Version != version.FirstGoVersion || m.Tried {
		return false
	}
	m.Tried = true
	// A failed write only means the next such install counts as the refresh too.
	_ = writeMarker(p, m)
	return true
}

// FinishReapply records that the binary at version v re-applied the configuration after a
// ForceReapply. It writes v also when it is older than the version that applied before: a higher
// one would keep the next update of v from re-applying.
func FinishReapply(p paths.Paths, v string) error { return writeUnlessNewer(p, Marker{Version: v}) }

// writeUnlessNewer writes the marker unless the one there has a newer format.
func writeUnlessNewer(p paths.Paths, m Marker) error {
	marker, found, err := ReadMarker(p)
	if err != nil {
		return err
	}
	if found && marker.Format > MarkerFormat {
		return nil
	}
	return writeMarker(p, m)
}
