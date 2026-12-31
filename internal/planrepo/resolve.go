package planrepo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/private"
	"github.com/elvisgastelum/agent-config/internal/products"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// PlansDir is the folder of a plan repo that holds the plans, each in <MM-yyyy>/<slug>. It is not
// ".plans", so agi never takes a person's own clone of the plan repo for a code repo with plans.
const PlansDir = "plans"

// The entries of Clone.Home. Only cloneDir is under git.
const (
	reposDir   = "plan-repos"
	cloneDir   = "clone"
	enginesDir = "engines"
	lockFile   = "lock"
	// networkFile is the lock under which agi reaches the remote (see lockNetwork).
	networkFile = "network.lock"
)

// repoSettings is the committed settings file of a code repo.
var repoSettings = filepath.Join(".plans", "settings.json")

// maxRepoSettings is more than any settings file holds; it bounds what a guard reads.
const maxRepoSettings = 1 << 20

// Clone is the managed clone of a plan repo: the one agi keeps on this machine for every code repo
// that names the plan repo, whichever form of its URL each one uses. Commands and guards both get it
// from Find, so they always mean the same folder.
type Clone struct {
	Key     string // the plan repo as products.RemoteKey: "host/path"
	Remote  string // its URL as the code repo names it
	Product string // the product of the code repo in it
	Home    string // the folder agi keeps for the plan repo; only its owner can open it
	Root    string // the git clone
	Plans   string // the folder of Root with the plans
	Engines string // the folder with the plan.sqlite engines, outside Root so git never sees them

	facts     *facts                  // what a Sync knows about commits, nil outside of one
	note      func(text string) error // see Say, nil outside of a Sync
	unchanged bool                    // the after-fetch step that runs called Unchanged
}

// NoCloneError means that this machine has no clone of the plan repo that a code repo names.
type NoCloneError struct{ Key, Root string }

func (e *NoCloneError) Error() string {
	return fmt.Sprintf("this repository keeps its plans in the plan repo %s, and this machine has no clone of it yet (expected in %s); make it with `%s` in this repository", e.Key, e.Root, ConnectCommand)
}

// Find returns the managed clone of the plan repo that the code repo checked out at root names in its
// committed settings, nil when it names none. dataDir is paths.DataDir. It reads only that settings
// file: whether the clone is there and may be used is for Enter to say.
//
// Settings that hold a mistake are an error only when they mention a plan repo: plans in the code repo
// do not depend on them. A file that cannot be opened is always one, since it may name a plan repo.
func Find(dataDir, root string) (*Clone, error) {
	file := filepath.Join(root, repoSettings)
	fail := func(err error) (*Clone, error) { return nil, fmt.Errorf("%s: %w", file, err) }
	st, err := os.Stat(file)
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		return nil, nil
	case err != nil:
		return fail(reason(err))
	case st.IsDir():
		return nil, nil
	case !st.Mode().IsRegular() || st.Size() > maxRepoSettings:
		return fail(errors.New("must be a regular file of a sane size"))
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return fail(reason(err))
	}
	c, err := FindIn(dataDir, data)
	if err != nil {
		return fail(err)
	}
	return c, nil
}

// Connected is the managed clone of the plan repo that the repository of dir names, nil without one. It
// starts git only when a settings file above dir names a plan repo and this machine has a clone, so other
// repositories pay nothing. What is wrong with the settings is for the command to say.
func Connected(dataDir, dir string) *Clone {
	if _, err := os.Lstat(ReposDir(dataDir)); err != nil {
		return nil
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil
	}
	for at := dir; ; at = filepath.Dir(at) {
		if c, err := Find(dataDir, at); err != nil || c != nil {
			break
		}
		if at == filepath.Dir(at) {
			return nil
		}
	}
	info, err := gitroot.Resolve(dir)
	if err != nil {
		return nil
	}
	c, err := Find(dataDir, info.Root)
	if err != nil || c == nil {
		return nil
	}
	var none *NoCloneError
	if errors.As(c.Check(), &none) {
		return nil
	}
	return c
}

// FindIn is Find for the content of a settings file, such as a committed one.
func FindIn(dataDir string, settings []byte) (*Clone, error) {
	ps, err := config.ParsePlanSettings(settings)
	if err != nil {
		if !bytes.Contains(settings, []byte(config.PlanRepoKey)) {
			return nil, nil
		}
		return nil, err
	}
	if ps.PlanRepoRemote == "" {
		return nil, nil
	}
	return locate(dataDir, ps.PlanRepoRemote, ps.PlanRepoProduct)
}

// ReposDir is the folder of agi's data folder that holds every managed clone. Plans that nobody has
// pushed yet are only there, so nothing may remove it.
func ReposDir(dataDir string) string { return filepath.Join(dataDir, reposDir) }

// locate works out the paths of the managed clone of remote; it does not touch the disk. remote comes
// from a file that teammates write, so no part of it is used as a path.
func locate(dataDir, remote, product string) (*Clone, error) {
	key, ok := products.RemoteKey(remote)
	if !ok {
		return nil, fmt.Errorf("%s.remote is not the URL of a git repository", config.PlanRepoKey)
	}
	if !filepath.IsAbs(dataDir) {
		return nil, fmt.Errorf("the data folder of agi, %q, is not an absolute path", dataDir)
	}
	home := filepath.Join(ReposDir(dataDir), folderName(key))
	root := filepath.Join(home, cloneDir)
	return &Clone{
		Key: key, Remote: remote, Product: product,
		Home: home, Root: root, Plans: filepath.Join(root, PlansDir), Engines: filepath.Join(home, enginesDir),
	}, nil
}

var notNameChar = regexp.MustCompile(`[^a-z0-9]+`)

// folderName is the folder of a plan repo: the end of its key for a person to read, then a hash of
// the whole key. It holds only a-z, 0-9 and "-", and the hash keeps apart two keys that differ only in
// case, so it is safe and unique on every file system. It is short because Windows limits a whole path to
// 260 characters, and the files of git in the clone have long names.
func folderName(key string) string {
	const maxLabel = 16
	label := strings.Trim(notNameChar.ReplaceAllString(strings.ToLower(key), "-"), "-")
	if len(label) > maxLabel {
		label = strings.Trim(label[len(label)-maxLabel:], "-")
	}
	sum := sha256.Sum256([]byte(key))
	return label + "-" + hex.EncodeToString(sum[:12])
}

// Prepare makes Home, which holds the lock and in which the clone is made, for its owner alone.
func (c *Clone) Prepare() error {
	if err := os.MkdirAll(filepath.Dir(c.Home), 0o755); err != nil {
		return err
	}
	if err := private.Mkdir(c.Home); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if err := realDir(c.Home); err != nil {
		return err
	}
	return os.Chmod(c.Home, 0o700)
}

// Check reports whether the managed clone is there and may be used: its folders are no links, and its git
// config holds only what agi writes. It reads one small file, starts no process and never reaches the
// network, so a guard can call it on every tool call.
func (c *Clone) Check() error {
	for _, dir := range []string{c.Home, c.Root, filepath.Join(c.Root, ".git")} {
		switch err := realDir(dir); {
		case errors.Is(err, fs.ErrNotExist):
			return &NoCloneError{Key: c.Key, Root: c.Root}
		case err != nil:
			return fmt.Errorf("plan repo %s: %w", c.Key, err)
		}
	}
	if err := realDir(c.Plans); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("plan repo %s: %w", c.Key, err)
	}
	return c.checkGitDir()
}

// realDir fails unless dir is a folder and not a link to one.
func realDir(dir string) error {
	st, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	return nil
}

// Enter takes the lock of the clone, then checks that this agi may use the plan repo as it is now
// (Check, checkFiles, Load and newer). Every read and write of the plan repo runs between Enter and leave, with the
// context it returns. See Lock for calling it while the lock is held.
func (c *Clone) Enter(ctx context.Context) (in context.Context, leave func(), err error) {
	if err := c.Check(); err != nil {
		return nil, nil, err
	}
	in, leave, err = c.Lock(ctx)
	if err != nil {
		return nil, nil, err
	}
	// Again under the lock: another agi may have changed the clone while this one waited.
	if err = c.Check(); err == nil {
		if err = c.checkFiles(); err == nil {
			if _, _, err = Load(c.Root); err == nil {
				err = c.newer()
			}
		}
	}
	if err != nil {
		leave()
		return nil, nil, err
	}
	return in, leave, nil
}

// keepNewer remembers the settings of the newest fetched commit while they need a newer agi, and forgets them with nil.
// Such a commit is never checked out, so the files of the clone do not say so. The caller holds the lock.
func (c *Clone) keepNewer(settings []byte) error {
	file := filepath.Join(c.Home, newerFile)
	if settings != nil {
		return os.WriteFile(file, settings, 0o600)
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// newer fails with ErrTooOld when the plan repo, as last fetched, needs a newer agi than this one. After an update of
// agi the kept settings refuse nothing any more, and the next sync forgets them.
func (c *Clone) newer() error {
	data, err := readSmall(filepath.Join(c.Home, newerFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil {
		_, _, err = parse(data, version.Running(), version.ReleaseLine())
		if !errors.Is(err, ErrTooOld) {
			return nil
		}
	}
	return fmt.Errorf("plan repo %s: its newest %s: %w", c.Key, SettingsFile, err)
}

// BodyRecord returns the record that the Markdown body rel describes. Both are slash paths in the
// plans folder: 12-2026/checkout/tickets/T1.md describes 12-2026/checkout/tickets/T1.json. ok is false
// for any path that is not the place of a body.
func BodyRecord(rel string) (record string, ok bool) {
	parts := strings.Split(rel, "/")
	stem, isMarkdown := strings.CutSuffix(parts[len(parts)-1], ".md")
	if !isMarkdown || stem == "" || path.Clean(rel) != rel {
		return "", false
	}
	switch {
	case len(parts) == 3 && stem == "plan":
	case len(parts) == 4 && (parts[2] == "epics" || parts[2] == "tickets"):
	default:
		return "", false
	}
	for _, p := range parts {
		if strings.HasPrefix(p, ".") {
			return "", false
		}
	}
	return strings.TrimSuffix(rel, ".md") + ".json", true
}
