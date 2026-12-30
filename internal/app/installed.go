package app

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/gitsafe"
	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/textedit"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// ErrInstalledUnknown means that nothing shows an item is installed, but something that could have
// shown it could not be read: the answer is not "no".
var ErrInstalledUnknown = errors.New("cannot tell whether the item is installed")

// InstallScope is why an item counts as installed; "" means it does not.
type InstallScope string

const (
	// InstalledUser is an install at user scope.
	InstalledUser InstallScope = "user"
	// InstalledProject is a project install on this machine whose project holds the current folder.
	InstalledProject InstallScope = "project"
	// InstalledCommitted is a checkout that carries the item's files, with no install on this machine.
	InstalledCommitted InstallScope = "committed files"
	// InstalledMainCheckout is a project install in the main checkout of the current linked worktree.
	InstalledMainCheckout InstallScope = "main checkout"
)

// Install is where an item is installed. The zero value means nowhere.
type Install struct {
	Item  string
	Scope InstallScope
	// Dir is the project folder; "" at user scope.
	Dir string
}

// Installs answers which items count as installed for one folder. It reads each source at most
// once, and only when the cheaper ones gave no answer. It is not safe for concurrent use.
//
// The saved catalog entries say what is installed on this machine. A record without an entry is
// only a file an uninstall kept, so the records count only when there is no configuration to read.
//
// A checkout carries an item's committed files when, for one runtime, the item's main file is at its
// project path and, for an item with a managed block, the instructions file has the block with the
// item's id. An item with neither counts by the key that it sets in a configuration file. It is looked for from the current folder up to the root of its checkout, never outside
// a checkout. Contents are not compared: another version, model or OS writes other text. Whether git
// tracks the files is not asked either: it costs a process, and the author of a repository decides
// that anyway.
//
// So any repository can make an item count as installed, also a hostile one, or one with a skill of
// its own under the item's name. That only makes available the commands this binary already has.
// Nothing found in the repository is run or returned but the folder's path, and an Install
// must never be the reason to trust the repository or to write anything.
type Installs struct {
	app    *App
	dir    string
	locate func() (gitroot.Info, error)

	saved      *savedInstalls
	place      *place
	mainDirs   []string
	mainErr    error
	mainLooked bool
}

// Installs is the check for dir; "" is the working directory. locate gives the repository of dir when
// the caller has already resolved it; nil resolves it, which starts git. It is called at most once,
// and only in a linked worktree for an item with a project install somewhere.
func (a *App) Installs(dir string, locate func() (gitroot.Info, error)) *Installs {
	if locate == nil {
		locate = func() (gitroot.Info, error) { return gitroot.Resolve(dir) }
	}
	return &Installs{app: a, dir: dir, locate: locate}
}

// Find is where any of the items is installed. A command that several items declare is available
// when Find on them finds one. When it finds none and a source could not be read, such as an invalid
// config.json without records, the error is ErrInstalledUnknown and names the source. A source that
// cannot be read is no error while another one shows the item.
func (i *Installs) Find(items []string) (Install, error) {
	if len(items) == 0 {
		return Install{}, nil
	}
	saved := i.readSaved()
	for _, item := range items {
		if saved.user[item] {
			return Install{Item: item, Scope: InstalledUser}, nil
		}
	}
	at, err := i.readPlace()
	if err != nil {
		return Install{}, unknownInstall(items, errors.Join(saved.err, err))
	}
	if in, ok := saved.in(items, at.dirs, InstalledProject); ok {
		return in, nil
	}
	if at.root != "" {
		for _, item := range items {
			if dir, ok := i.carries(item, at, saved.cfg); ok {
				return Install{Item: item, Scope: InstalledCommitted, Dir: dir}, nil
			}
		}
	}
	var mainErr error
	if at.linked && saved.anyProject(items) {
		var dirs []string
		if dirs, mainErr = i.mainCheckout(at); mainErr == nil {
			if in, ok := saved.in(items, dirs, InstalledMainCheckout); ok {
				return in, nil
			}
		}
	}
	if err := errors.Join(saved.err, mainErr); err != nil {
		return Install{}, unknownInstall(items, err)
	}
	return Install{}, nil
}

func unknownInstall(items []string, err error) error {
	return fmt.Errorf("%w (%s): %w", ErrInstalledUnknown, strings.Join(items, ", "), err)
}

// savedInstalls is what this machine has saved about its installs.
type savedInstalls struct {
	cfg  config.Config
	user map[string]bool
	// projects is the project folders of each item, as saved.
	projects map[string][]string
	// err is why the configuration or the records could not be read.
	err error
}

func (s *savedInstalls) add(item, project string) {
	if project == "" {
		s.user[item] = true
	} else {
		s.projects[item] = append(s.projects[item], project)
	}
}

func (s *savedInstalls) anyProject(items []string) bool {
	for _, item := range items {
		if len(s.projects[item]) > 0 {
			return true
		}
	}
	return false
}

// in is the first install of the items in one of dirs. It compares the folders themselves: a saved
// path keeps the symlinks and the letter case it was typed with.
func (s *savedInstalls) in(items, dirs []string, scope InstallScope) (Install, bool) {
	if !s.anyProject(items) {
		return Install{}, false
	}
	var infos []os.FileInfo
	for _, dir := range dirs {
		if info, err := os.Stat(dir); err == nil {
			infos = append(infos, info)
		}
	}
	for _, item := range items {
		for _, project := range s.projects[item] {
			info, err := os.Stat(project)
			if err != nil {
				continue
			}
			for _, dir := range infos {
				if os.SameFile(info, dir) {
					return Install{Item: item, Scope: scope, Dir: project}, true
				}
			}
		}
	}
	return Install{}, false
}

func (i *Installs) readSaved() *savedInstalls {
	if i.saved != nil {
		return i.saved
	}
	s := &savedInstalls{user: map[string]bool{}, projects: map[string][]string{}}
	i.saved = s
	path := i.app.Paths().ConfigPath()
	cfg, err := config.LoadWith(path, catalog.ConfigOptions())
	missing := false
	if err != nil {
		err = fmt.Errorf("%s: %w", path, err)
	} else if len(cfg.Catalog) == 0 && len(cfg.Unknown) == 0 {
		// LoadWith gives the defaults for a file it cannot read.
		if err = config.CheckFile(path); err != nil {
			err = fmt.Errorf("%s: %w", filepath.Dir(path), err)
		}
		_, statErr := os.Stat(path)
		missing = errors.Is(statErr, fs.ErrNotExist)
	}
	if err == nil && !missing {
		s.cfg = cfg
		for _, e := range cfg.Catalog {
			s.add(e.Item, e.Project)
		}
		return s
	}
	s.cfg = config.Default()
	records, recordsErr := i.records()
	s.err = errors.Join(err, recordsErr)
	for _, r := range records {
		if key, ok := RecordKey(r); ok {
			s.add(catalog.ParseEntryKey(key))
		}
	}
	return s
}

// records is manifest.Load with an error for a file that exists but cannot be read.
func (i *Installs) records() ([]*manifest.Record, error) {
	path := i.app.Paths().StatePaths().Manifest
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	_ = f.Close()
	m, err := manifest.Load(path)
	if err != nil {
		return nil, err
	}
	return m.Records, nil
}

// place is where the folder sits.
type place struct {
	// dirs is the folder and its parents, up to root, or up to the top outside a checkout.
	dirs []string
	// root is the root of the checkout; "" outside one.
	root string
	// linked is whether the checkout may be a linked worktree.
	linked bool
}

func (i *Installs) readPlace() (*place, error) {
	if i.place != nil {
		return i.place, nil
	}
	// A folder inside .plans/ belongs to the project that holds it.
	folder, err := gitsafe.Folder(i.dir)
	if err != nil {
		return nil, err
	}
	root, linked := gitroot.Enclosing(folder)
	i.place = &place{dirs: upTo(folder, root), root: root, linked: linked}
	return i.place, nil
}

// upTo is dir and its parents up to root; "" is up to the top.
func upTo(dir, root string) []string {
	dirs := []string{dir}
	for dir != root && filepath.Dir(dir) != dir {
		dir = filepath.Dir(dir)
		dirs = append(dirs, dir)
	}
	return dirs
}

// mainCheckout is the folders of the main checkout that match place.dirs; none when the checkout is
// not a linked worktree or has no main checkout.
func (i *Installs) mainCheckout(at *place) ([]string, error) {
	if i.mainLooked {
		return i.mainDirs, i.mainErr
	}
	i.mainLooked = true
	info, err := i.locate()
	switch {
	case errors.Is(err, gitroot.ErrNotInRepo), errors.Is(err, gitroot.ErrNoWorkTree):
	case err != nil:
		i.mainErr = fmt.Errorf("main checkout of %s: %w", at.root, err)
	case info.MainCheckout != info.Root:
		for _, dir := range at.dirs {
			if rel, err := filepath.Rel(at.root, dir); err == nil {
				i.mainDirs = append(i.mainDirs, filepath.Join(info.MainCheckout, rel))
			}
		}
	}
	return i.mainDirs, i.mainErr
}

// carries is the folder of the checkout that carries the item's files (see Installs).
func (i *Installs) carries(id string, at *place, cfg config.Config) (string, bool) {
	item, ok := catalog.Lookup(id)
	if !ok || item.UserOnly {
		return "", false
	}
	ctx := i.app.Context(cfg)
	for _, rt := range tiers.Runtimes {
		if !item.Supports(rt) {
			continue
		}
		// Rendering costs more than looking, so it runs once and the paths are moved to each folder.
		entry := config.Entry{Item: id, Project: at.root, Runtimes: []tiers.Runtime{rt}}
		file, block, setting := signature(item.Ops(ctx, entry, rt))
		if file == nil && block == nil && setting == nil {
			continue
		}
		for _, dir := range at.dirs {
			if file == nil && block == nil {
				if hasSetting(moved(setting.Path, at.root, dir), setting.Pointer) {
					return dir, true
				}
				continue
			}
			if (file == nil || isRegular(moved(file.Path, at.root, dir))) &&
				(block == nil || hasBlock(moved(block.Path, at.root, dir), block.Markers)) {
				return dir, true
			}
		}
	}
	return "", false
}

// signature is the ops that show an item is in a project: its main file, which every item plans
// first, its managed block, and the first key that it sets in a JSON file. Each is nil when the item
// has none.
func signature(ops []manifest.Op) (file, block, setting *manifest.Op) {
	for n := range ops {
		switch op := &ops[n]; {
		case op.Kind == manifest.KindFile && file == nil:
			file = op
		case op.Kind == manifest.KindBlock && len(op.Markers) > 0 && block == nil:
			block = op
		case op.Kind == manifest.KindJSONSet && setting == nil:
			setting = op
		}
	}
	return file, block, setting
}

// moved is path, which lies in from, at the same place in to.
func moved(path, from, to string) string {
	rel, err := filepath.Rel(from, path)
	if err != nil {
		return path
	}
	return filepath.Join(to, rel)
}

func isRegular(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// maxInstructions is how much of a file is searched for a block or a key.
const maxInstructions = 4 << 20

// hasBlock reports whether the file has the block.
func hasBlock(path string, markers manifest.Markers) bool {
	text, ok := readBounded(path)
	return ok && textedit.HasBlock(text, textedit.Markers(markers))
}

// hasSetting reports whether the JSON file has a value at pointer.
func hasSetting(path string, pointer []string) bool {
	text, ok := readBounded(path)
	if !ok {
		return false
	}
	root, _ := jsonc.Parse(text, &jsonc.ParseOptions{AllowTrailingComma: true}) // what an error leaves still counts
	if root == nil {
		return false
	}
	_, ok = jsonc.GetAt(root, pointer)
	return ok
}

// readBounded reads a file that a repository chooses, which may link it to a device or a pipe: it reads
// only a regular file, and no more than the size it states.
func readBounded(path string) (string, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	text, err := io.ReadAll(io.LimitReader(f, min(info.Size(), maxInstructions)))
	return string(text), err == nil
}
