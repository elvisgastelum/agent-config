package selfupdate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/private"
	"github.com/elvisgastelum/agent-config/internal/startup"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// A restore point is a folder with a copy of the binary and of the files that describe the install,
// plus point.json with their checksums. RestoreDir holds these, under a lock (openPoints):
//
//   - current: the only restore point, from before the last update or switch;
//   - previous: the one it replaced, kept until that update succeeds;
//   - next: the state from before a running Restore, which becomes current when it is done. One that
//     is still there was left by an interrupted Restore, and the next Restore carries on from it;
//   - held: a next set aside by a running update, which removes it or, when it fails, puts it back;
//   - new and .saving: a restore point being written, removed by settlePoints.
//
// Every one is complete before it gets its name, and a missing current is found again by currentPoint.
const (
	pointCurrent  = "current"
	pointPrevious = "previous"
	pointNext     = "next"
	pointHeld     = "held"
	pointNew      = "new"
	pointSaving   = ".saving"

	// pointStarted is an empty file in next, written right before Restore changes anything.
	pointStarted = "started"

	pointFile   = "point.json"
	pointFormat = 1
	// maxPointFile bounds the reads of the small files of a restore point.
	maxPointFile = 64 << 20
)

// Names of the files in a restore point.
const (
	savedBinary     = "agi"
	savedReceipt    = "receipt.json"
	savedConfig     = "config.json"
	savedMigrations = "migrations.json"
	savedManifest   = "manifest.json"
	savedMarker     = "startup-reapply.json"
)

// savedState is every small file of a restore point; the binary is copied apart from them.
var savedState = []string{savedReceipt, savedConfig, savedMigrations, savedManifest, savedMarker}

// errNoRestorePoint is returned when nothing was saved yet.
var errNoRestorePoint = errors.New("there is no restore point; `agent-config self-update` saves one when it replaces agi or switches its channel")

// errUpdateRunning is returned while another agi holds the lock.
var errUpdateRunning = errors.New("another agi update is running")

// RestoreDir is the folder of the restore point, readable by its owner only.
func RestoreDir(p paths.Paths) string { return filepath.Join(p.StatePaths().Dir, "restore") }

// Point describes a restore point (point.json).
type Point struct {
	Format int `json:"format"`
	// Version, Line and Channel are those of the saved binary and receipt; Channel is
	// config.ChannelBranch for a branch build.
	Version string `json:"version"`
	Line    string `json:"line"`
	Channel string `json:"channel"`
	// Executable is the agi it was taken from, and the only one it is restored to.
	Executable string      `json:"executable"`
	SavedAt    string      `json:"saved_at"`
	Files      []PointFile `json:"files"`
}

// PointFile is one saved file. Absent means that the file did not exist, which Restore brings back too.
type PointFile struct {
	Name   string `json:"name"`
	Absent bool   `json:"absent,omitempty"`
	Mode   uint32 `json:"mode,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
}

// fileState is the content and mode of one file; a nil one does not exist.
type fileState struct {
	data []byte
	mode fs.FileMode
}

func (f *fileState) equal(g *fileState) bool {
	if f == nil || g == nil {
		return f == g
	}
	return f.mode == g.mode && bytes.Equal(f.data, g.data)
}

// sameData reports whether f exists with the content of g.
func (f *fileState) sameData(g *fileState) bool { return f != nil && bytes.Equal(f.data, g.data) }

// statePath is where the file saved as name lives.
func statePath(env paths.Paths, in Install, name string) string {
	switch name {
	case savedReceipt:
		return in.ReceiptPath
	case savedConfig:
		return env.ConfigPath()
	case savedMigrations:
		return env.MigrationsPath()
	case savedManifest:
		return env.StatePaths().Manifest
	case savedMarker:
		return startup.MarkerPath(env)
	}
	return ""
}

// readState reads the files that a restore point saves beside the binary.
func readState(env paths.Paths, in Install) (map[string]*fileState, error) {
	out := map[string]*fileState{}
	for _, name := range savedState {
		f, err := readFileState(statePath(env, in, name))
		if err != nil && name == savedMarker {
			// The marker only times a re-apply, so a broken one counts as absent.
			f, err = nil, nil
		}
		if err != nil {
			return nil, err
		}
		out[name] = f
	}
	if out[savedReceipt] == nil {
		return nil, fmt.Errorf("%s is missing", in.ReceiptPath)
	}
	return out, nil
}

func readFileState(path string) (*fileState, error) {
	st, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	if st.Size() > maxPointFile {
		return nil, fmt.Errorf("%s is too large to save", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return &fileState{data: data, mode: st.Mode().Perm()}, nil
}

// writeFileState makes path what f says: it removes it, or replaces it atomically, through a symlink.
func writeFileState(path string, f *fileState) error {
	if f == nil {
		if err := (osFS{retryRemove: true}).Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := osFS{}.WriteTemp(dir, "."+filepath.Base(path)+".restore-*", f.data)
	if err != nil {
		return err
	}
	if err = os.Chmod(tmp, f.mode); err == nil {
		err = osFS{}.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// openPoints creates the restore folder and takes its lock, which ends with the process.
func openPoints(env paths.Paths) (dir string, release func(), err error) {
	dir = RestoreDir(env)
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return "", nil, err
	}
	if err := private.Mkdir(dir); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", nil, err
	}
	st, err := os.Lstat(dir)
	if err != nil {
		return "", nil, err
	}
	if !st.IsDir() {
		return "", nil, fmt.Errorf("%s is not a folder", dir)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", nil, err
	}
	release, err = private.Lock(filepath.Join(dir, "lock"))
	if errors.Is(err, private.ErrLocked) {
		return "", nil, errUpdateRunning
	}
	if err != nil {
		return "", nil, err
	}
	return dir, release, nil
}

// currentPoint is the folder of the restore point, also when a crash came between the two renames
// that replace it, or "" when there is none.
func currentPoint(dir string) string {
	for _, name := range []string{pointCurrent, pointNext, pointPrevious} {
		if p := filepath.Join(dir, name); exists(osFS{}, p) {
			return p
		}
	}
	return ""
}

// settlePoints finishes a replacement that a crash interrupted. The caller holds the lock.
func settlePoints(dir string) error {
	at := func(name string) string { return filepath.Join(dir, name) }
	// With both there, the update that set held aside had put its restore point in place.
	promoted := exists(osFS{}, at(pointCurrent)) && exists(osFS{}, at(pointPrevious))
	if p := currentPoint(dir); p != "" && p != at(pointCurrent) {
		if err := (osFS{}).Rename(p, at(pointCurrent)); err != nil {
			return err
		}
	}
	if !promoted && exists(osFS{}, at(pointHeld)) && !exists(osFS{}, at(pointNext)) {
		if err := (osFS{}).Rename(at(pointHeld), at(pointNext)); err != nil {
			return err
		}
	}
	for _, name := range []string{pointHeld, pointPrevious, pointNew, pointSaving} {
		if err := os.RemoveAll(at(name)); err != nil {
			return err
		}
	}
	return nil
}

// promotePoint makes the restore point name the current one. The one it replaces stays as previous.
func promotePoint(dir, name string) error {
	current, previous := filepath.Join(dir, pointCurrent), filepath.Join(dir, pointPrevious)
	had := exists(osFS{}, current)
	if had {
		if err := (osFS{}).Rename(current, previous); err != nil {
			return err
		}
	}
	if err := (osFS{}).Rename(filepath.Join(dir, name), current); err != nil {
		if had {
			err = errors.Join(err, osFS{}.Rename(previous, current))
		}
		return err
	}
	return nil
}

// installedVersion is the version of the binary of in. The running agi may be another one: an app left
// open keeps running its own version while the binary is replaced.
func (o Options) installedVersion(ctx context.Context, in Install) string {
	ctx, cancel := context.WithTimeout(ctx, smokeTimeout)
	defer cancel()
	if out, err := exec.CommandContext(ctx, in.Executable, "--version").Output(); err == nil {
		if v := strings.TrimSpace(string(out)); isVersion(v) {
			return v
		}
	}
	return o.current()
}

func isVersion(v string) bool {
	_, err := version.Parse(v)
	return err == nil
}

// checkUnchanged refuses an install that another run changed since it was detected. The caller
// holds the lock.
func (i Install) checkUnchanged() error {
	r, err := ReadReceipt(i.ReceiptPath)
	if err != nil {
		return err
	}
	if r != *i.Receipt {
		return errors.New("the installed version changed since it was checked; run the command again")
	}
	return nil
}

// writePoint saves the binary of in and state as the restore point name in dir.
func (o Options) writePoint(ctx context.Context, dir, name string, in Install, state map[string]*fileState) (err error) {
	tmp := filepath.Join(dir, pointSaving)
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := private.Mkdir(tmp); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(tmp)
		}
	}()
	st, err := os.Stat(in.Executable)
	if err != nil {
		return err
	}
	bin, err := os.Open(in.Executable)
	if err != nil {
		return err
	}
	defer func() { _ = bin.Close() }()
	sum, err := writePrivate(filepath.Join(tmp, savedBinary), bin)
	if err != nil {
		return err
	}
	p := Point{
		Format: pointFormat, Version: o.installedVersion(ctx, in), Line: in.Receipt.Line, Channel: in.Receipt.Follows().Name,
		Executable: in.Executable, SavedAt: receiptTime(o.timeNow()),
		Files: []PointFile{{Name: savedBinary, Mode: uint32(st.Mode().Perm()), SHA256: sum}},
	}
	for _, n := range savedState {
		f := state[n]
		if f == nil {
			p.Files = append(p.Files, PointFile{Name: n, Absent: true})
			continue
		}
		sum, err := writePrivate(filepath.Join(tmp, n), bytes.NewReader(f.data))
		if err != nil {
			return err
		}
		p.Files = append(p.Files, PointFile{Name: n, Mode: uint32(f.mode), SHA256: sum})
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if _, err := writePrivate(filepath.Join(tmp, pointFile), bytes.NewReader(append(data, '\n'))); err != nil {
		return err
	}
	return osFS{}.Rename(tmp, filepath.Join(dir, name))
}

// writePrivate writes r to a new file that only its owner can read and returns its checksum.
func writePrivate(path string, r io.Reader) (string, error) {
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, cerr := io.Copy(io.MultiWriter(out, h), r)
	if err := errors.Join(cerr, out.Sync(), out.Close()); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// readPoint reads the description of the restore point at path, without checking its files.
func readPoint(path string) (Point, error) {
	if path == "" {
		return Point{}, errNoRestorePoint
	}
	f, err := readSaved(filepath.Join(path, pointFile))
	if err != nil {
		return Point{}, damaged(path, err.Error())
	}
	var p Point
	if err := json.Unmarshal(f, &p); err != nil {
		return Point{}, damaged(path, pointFile+" cannot be read")
	}
	if p.Format > pointFormat {
		return Point{}, fmt.Errorf("the restore point in %s was saved by a newer agi, which this version cannot restore", path)
	}
	if p.Format != pointFormat || p.Version == "" || p.Executable == "" {
		return Point{}, damaged(path, pointFile+" is incomplete")
	}
	return p, nil
}

// loadPoint reads the restore point at path and checks every file against its saved checksum.
func loadPoint(path string) (Point, map[string]*fileState, error) {
	p, err := readPoint(path)
	if err != nil {
		return Point{}, nil, err
	}
	files := map[string]PointFile{}
	for _, f := range p.Files {
		files[f.Name] = f
	}
	bin, ok := files[savedBinary]
	if !ok || bin.Absent || files[savedReceipt].Absent {
		return Point{}, nil, damaged(path, pointFile+" is incomplete")
	}
	if st, err := os.Lstat(filepath.Join(path, savedBinary)); err != nil || !st.Mode().IsRegular() {
		return Point{}, nil, damaged(path, savedBinary+" is missing")
	}
	if sum, err := fileSHA256(filepath.Join(path, savedBinary)); err != nil || sum != bin.SHA256 {
		return Point{}, nil, damaged(path, savedBinary+" does not match its checksum")
	}
	state := map[string]*fileState{}
	for _, name := range savedState {
		f, ok := files[name]
		if !ok {
			return Point{}, nil, damaged(path, pointFile+" is incomplete")
		}
		if f.Absent {
			continue
		}
		data, err := readSaved(filepath.Join(path, name))
		if err != nil {
			return Point{}, nil, damaged(path, err.Error())
		}
		if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != f.SHA256 {
			return Point{}, nil, damaged(path, name+" does not match its checksum")
		}
		state[name] = &fileState{data: data, mode: fs.FileMode(f.Mode).Perm()}
	}
	return p, state, nil
}

func readSaved(path string) ([]byte, error) {
	name := filepath.Base(path)
	st, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("%s is missing", name)
	}
	if !st.Mode().IsRegular() || st.Size() > maxPointFile {
		return nil, fmt.Errorf("%s is not a saved file", name)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be read", name)
	}
	return data, nil
}

func damaged(path, why string) error {
	return fmt.Errorf("the restore point in %s is damaged: %s", path, why)
}

// saved is the restore point of a running update.
type saved struct {
	dir     string
	release func()
	had     bool
}

// saveRestorePoint saves the install as it is now as the restore point, in place of the earlier one.
// The caller ends it with keep or drop, then release, and changes nothing when it fails.
func (o Options) saveRestorePoint(ctx context.Context, in Install) (*saved, error) {
	fail := func(err error) (*saved, error) {
		return nil, fmt.Errorf("could not save a restore point, so nothing was changed: %w", err)
	}
	env := o.env()
	dir, release, err := openPoints(env)
	if err != nil {
		return fail(err)
	}
	s := &saved{dir: dir, release: release}
	var state map[string]*fileState
	if err = in.checkUnchanged(); err == nil {
		state, err = readState(env, in)
	}
	if err == nil {
		err = settlePoints(dir)
	}
	if err == nil {
		s.had = exists(osFS{}, filepath.Join(dir, pointCurrent))
		// Saved under another name first: a failure leaves the earlier restore point alone.
		if err = o.writePoint(ctx, dir, pointNew, in, state); err == nil {
			next, held := filepath.Join(dir, pointNext), filepath.Join(dir, pointHeld)
			if exists(osFS{}, next) {
				err = osFS{}.Rename(next, held)
			}
			if err == nil {
				err = promotePoint(dir, pointNew)
			}
			if err != nil {
				_ = os.RemoveAll(filepath.Join(dir, pointNew))
				s.unhold()
			}
		}
	}
	if err != nil {
		release()
		return fail(err)
	}
	return s, nil
}

// binary is the saved copy of the previous agi.
func (s *saved) binary() string { return filepath.Join(s.dir, pointCurrent, savedBinary) }

// keep is for an update that worked: the restore point stays and the one before it goes.
func (s *saved) keep() {
	// What an interrupted Restore left is older than the new restore point. It goes first, while
	// previous still tells settlePoints that the update was done.
	_ = os.RemoveAll(filepath.Join(s.dir, pointHeld))
	_ = os.RemoveAll(filepath.Join(s.dir, pointPrevious))
}

// unhold puts back what an interrupted Restore left. Without a current restore point it waits for
// settlePoints, which must find previous first.
func (s *saved) unhold() {
	if !exists(osFS{}, filepath.Join(s.dir, pointCurrent)) {
		return
	}
	if held := filepath.Join(s.dir, pointHeld); exists(osFS{}, held) {
		_ = osFS{}.Rename(held, filepath.Join(s.dir, pointNext))
	}
}

// drop is for an update that changed nothing: the earlier restore point comes back. It renames before it
// deletes, so that a crash never leaves half of a restore point as the current one.
func (s *saved) drop() {
	current, gone := filepath.Join(s.dir, pointCurrent), filepath.Join(s.dir, pointNew)
	if (osFS{}).Rename(current, gone) != nil {
		return
	}
	if s.had {
		_ = osFS{}.Rename(filepath.Join(s.dir, pointPrevious), current)
	}
	s.unhold()
	_ = os.RemoveAll(gone)
}

// SavedPoint is the restore point, for a menu: it does not check its files.
func SavedPoint(env paths.Paths) (Point, bool) {
	p, err := readPoint(currentPoint(RestoreDir(env)))
	return p, err == nil
}

func sameExecutable(a, b string) bool {
	if runtime.GOOS == "windows" {
		return samePath(a, b)
	}
	return a == b
}

// savedDate is SavedAt for a person.
func (p Point) savedDate() string {
	t, err := time.Parse(time.RFC3339, p.SavedAt)
	if err != nil {
		return strings.TrimSpace(p.SavedAt)
	}
	return t.Format("2006-01-02 15:04") + " UTC"
}
