package planrepo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/text/cases"
)

const (
	moveDir   = "move"  // in Clone.Home: folders that a move is still writing; the next move removes what a crash left
	movedFile = "moved" // in Clone.Home: what moves of this machine copied, see yieldMoved
)

// Moved is a folder that a move copies from a code repo into the plan repo, such as a plan. For a page see MovedPage.
type Moved struct {
	Dir   string            // the slash path of the folder in the plan repo, which does not have it yet
	Files map[string][]byte // by slash path in Dir
}

// CheckMove returns for each of the folders why the plan repo cannot take it, or nil. A path that it lets through
// is one that the sync commits and that every machine can check out: one bad name would stop the sync of the whole
// clone. It does not look for secrets (see CheckWrite). It runs with the lock.
func (c *Clone) CheckMove(folders []Moved) ([]error, error) {
	fold := cases.Fold()
	have := map[string]string{} // by folded path: the files and folders of the clone, and of the folders that it can take
	size := int64(0)
	err := filepath.WalkDir(c.Root, func(file string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // an editor's temporary file
		}
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return fs.SkipDir
		}
		rel, err := filepath.Rel(c.Root, file)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		have[foldPath(fold, rel)] = rel
		if info, err := d.Info(); err == nil && !d.IsDir() {
			size += info.Size()
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	why := make([]error, len(folders))
	for i, m := range folders {
		if why[i] = checkMoved(fold, have, m); why[i] != nil {
			continue
		}
		names, more := map[string]string{}, int64(0)
		for rel, data := range m.Files {
			more += int64(len(data))
			for at := path.Join(m.Dir, rel); at != "."; at = path.Dir(at) {
				if key := foldPath(fold, at); have[key] == "" {
					names[key] = at
				}
			}
		}
		// As treeCheck: with one file more than this, nobody could use the plan repo.
		if len(have)+len(names) > maxTreeNames || size+more > maxTreeSize {
			why[i] = fmt.Errorf("the plan repo would be too large with it: it can have %d files and folders and %d MiB", maxTreeNames, maxTreeSize>>20)
			continue
		}
		maps.Copy(have, names)
		size += more
	}
	return why, nil
}

func checkMoved(fold cases.Caser, have map[string]string, m Moved) error {
	const sameName = "%s and %s are the same name on a disk that ignores case"
	if other, taken := have[foldPath(fold, m.Dir)]; taken {
		if other == m.Dir {
			return fmt.Errorf("the plan repo has %s already", plainPath(m.Dir))
		}
		return fmt.Errorf(sameName, plainPath(m.Dir), plainPath(other)+" of the plan repo")
	}
	own := map[string]string{}
	for _, rel := range sortedKeys(m.Files) {
		name := path.Join(m.Dir, rel)
		for _, part := range strings.Split(name, "/") {
			if problem := nameProblem(part); problem != "" {
				return fmt.Errorf("%s %s", plainPath(name), problem)
			}
		}
		switch {
		case len(name) > maxPathLen:
			return fmt.Errorf("%s is longer than %d bytes", plainPath(name), maxPathLen)
		case kindOf(name) == unknownFile:
			return fmt.Errorf("%s is not where a plan repo has its files: a month is <MM-yyyy>, and no name starts with a dot", plainPath(name))
		case len(m.Files[rel]) > maxFileSize:
			return fmt.Errorf("%s is larger than %d MiB", plainPath(name), maxFileSize>>20)
		}
		for at := name; at != "."; at = path.Dir(at) {
			key := foldPath(fold, at)
			for _, taken := range []map[string]string{have, own} {
				if other, ok := taken[key]; ok && other != at {
					return fmt.Errorf(sameName, plainPath(at), plainPath(other))
				}
			}
			own[key] = at
		}
	}
	return nil
}

// Move copies the folders into the clone, whose next sync commits them. Each folder appears in one step and with
// all its files, so neither a crash nor a sync in between shares half of one. It runs with the lock, after
// CheckMove and CheckWrite, and never writes into a folder that is there. When it fails, done says how many of
// the folders are in the clone.
func (c *Clone) Move(folders []Moved) (done int, err error) {
	stage := filepath.Join(c.Home, moveDir)
	if err := os.RemoveAll(stage); err != nil {
		return 0, err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	for i, m := range folders {
		for _, rel := range sortedKeys(m.Files) {
			file := filepath.Join(stage, fmt.Sprint(i), filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				return 0, err
			}
			if err := os.WriteFile(file, m.Files[rel], 0o644); err != nil {
				return 0, err
			}
		}
	}
	// Before the folders: without its line, a folder that another machine moved too stops the sync.
	if err := c.rememberMoved(folders); err != nil {
		return 0, err
	}
	for i, m := range folders {
		if err := at("move", m.Dir); err != nil {
			return i, err
		}
		to := c.file(m.Dir)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return i, err
		}
		if _, err := os.Lstat(to); !errors.Is(err, fs.ErrNotExist) { // a rename replaces an empty folder on some systems
			if err == nil {
				err = fmt.Errorf("%s is there already", to)
			}
			return i, err
		}
		if err := os.Rename(filepath.Join(stage, fmt.Sprint(i)), to); err != nil {
			return i, err
		}
	}
	return len(folders), nil
}

// rememberMoved adds the folders to movedFile, one line each: the hash of the files, then the folder.
func (c *Clone) rememberMoved(folders []Moved) error {
	known, err := c.movedFolders()
	if err != nil {
		return err
	}
	for _, m := range folders {
		blobs := map[string]string{}
		for rel, data := range m.Files {
			blobs[rel] = blobID(data)
		}
		known[m.Dir] = filesHash(blobs)
	}
	var text strings.Builder
	for _, dir := range sortedKeys(known) {
		text.WriteString(known[dir] + " " + dir + "\n")
	}
	return writeWhole(filepath.Join(c.Home, movedFile), []byte(text.String()))
}

// movedFolders reads movedFile: the hash by folder.
func (c *Clone) movedFolders() (map[string]string, error) {
	known := map[string]string{}
	text, err := readSmall(filepath.Join(c.Home, movedFile))
	if errors.Is(err, fs.ErrNotExist) {
		return known, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s cannot be read; it may be deleted: %w", filepath.Join(c.Home, movedFile), reason(err))
	}
	for line := range strings.Lines(string(text)) {
		if hash, dir, ok := strings.Cut(strings.TrimSuffix(line, "\n"), " "); ok {
			known[dir] = hash
		}
	}
	return known, nil
}

// filesHash is one hash of a folder, from the blobs of its files.
func filesHash(blobs map[string]string) string {
	var all strings.Builder
	for _, rel := range sortedKeys(blobs) {
		all.WriteString(blobs[rel] + " " + rel + "\x00")
	}
	return blobID([]byte(all.String()))
}

// yieldMoved settles that two machines moved one folder before either saw the copy of the other. The first one
// that was pushed stays. When the copy of this machine is not the same and nobody has worked in it, it is taken out
// of ours, so the merge takes the other one whole: a mix of two copies would be a plan that nobody ever had. No text
// is lost, since the code repo still has it. A copy in which somebody worked is merged like any other change. Work
// that is not committed yet gives errMoved, so that the sync commits it first.
func (s *Sync) yieldMoved(ctx context.Context, was, ours, theirs listing) error {
	c := s.c
	moved, err := c.movedFolders()
	if err != nil || len(moved) == 0 {
		return err
	}
	for _, dir := range sortedKeys(moved) {
		in := ours.key(dir)
		if len(under(was, in)) > 0 {
			continue // shared before, so this is not about the move
		}
		mine, other := under(ours, in), under(theirs, in)
		if len(mine) == 0 || len(other) == 0 {
			continue
		}
		blobs := map[string]string{}
		same := len(mine) == len(other)
		for _, key := range mine {
			file := ours.files[key]
			blobs[strings.TrimPrefix(strings.TrimPrefix(file.name, dir), "/")] = file.blob
			same = same && theirs.files[key].blob == file.blob
		}
		if same || filesHash(blobs) != moved[dir] {
			continue
		}
		if worked, err := s.workedIn(dir, blobs); err != nil {
			return err
		} else if worked {
			continue
		}
		// First, since agi makes the engine again: it holds the events of the copy that goes.
		if rel, ok := strings.CutPrefix(dir, PlansDir+"/"); ok {
			if err := os.RemoveAll(filepath.Join(c.Engines, filepath.FromSlash(rel))); err != nil {
				return err
			}
		}
		for _, key := range mine {
			delete(ours.files, key)
		}
		where := "Yours is still in the code repository; `agi run plan move --dry-run` there names the files that differ"
		if kindOf(dir) == pageFile {
			where = "Yours is still in the folder that it came from; `agi run plan move --pages --dry-run` names it"
		}
		s.yielded = append(s.yielded, fmt.Sprintf("another machine moved %s first, and its copy is not the same as yours. agi uses that one. %s", plainPath(dir), where))
	}
	return nil
}

// workedIn looks at the folder dir on disk, of which the last commit has the blobs by name. It is true when dir has a
// file that agi holds back, and the error is errMoved when a file is not as in that commit.
func (s *Sync) workedIn(dir string, blobs map[string]string) (bool, error) {
	for name := range s.held {
		if (name == dir || strings.HasPrefix(name, dir+"/")) && kindOf(name) != unknownFile {
			return true, nil
		}
	}
	found := 0
	err := filepath.WalkDir(s.c.file(dir), func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(s.c.file(dir), file)
		if err != nil {
			return err
		}
		if rel = filepath.ToSlash(rel); rel == "." {
			rel = "" // a page
		}
		name := path.Join(dir, rel)
		if kindOf(name) == unknownFile {
			return nil // agi does not touch it
		}
		data, there, err := s.c.readFile(name)
		if err != nil {
			return err
		}
		if !there || blobID(data) != blobs[rel] {
			return errMoved
		}
		found++
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) || err == nil && found != len(blobs) {
		err = errMoved
	}
	return false, err
}

// under returns the keys of the files of l in the folder whose folded path is in, or of the file in itself.
func under(l listing, in string) []string {
	var keys []string
	for key := range l.files {
		if key == in || strings.HasPrefix(key, in+"/") {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}
