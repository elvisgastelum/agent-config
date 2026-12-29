package planrepo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/text/cases"
)

// change moves the plan branch from r.local to the commit to, and the files to the tree work. The two hold the
// same files, except for the ones with a conflict, whose work version has both texts and which stay
// uncommitted.
//
// A crash can come at any moment. So refs/agi/next first names a commit with the tree work, whose parents are
// to and r.local: everything that finish needs. From then on finish can run any number of times.
func (s *Sync) change(ctx context.Context, r refs, to, work string) error {
	c := s.c
	changes, err := c.diff(ctx, r.local, work)
	if err != nil {
		return err
	}
	removed := removals(changes)
	for _, ch := range changes {
		if other, err := s.inTheWay(ch, removed); err != nil {
			return err
		} else if other != "" {
			return &StopError{Key: c.Key, Path: ch.name, Problem: "is new in the plan repo, and " + c.file(other) + " is in its place on this machine", Next: "Move that away, then run the command again"}
		}
		if held, ok := s.held[ch.name]; ok {
			return &StopError{Key: c.Key, Path: ch.name, Problem: "was changed in the plan repo, and the version on this machine cannot be shared: it " + held.why,
				Next: "Settle that first, then run the command again"}
		}
		if ch.from == "" && removed.makesRoom(ch.name) {
			continue // what is there now is the file that goes
		}
		if _, err := s.settled(ch); err != nil {
			return err
		}
	}
	tree, err := c.Git(ctx, "rev-parse", "--verify", work+"^{tree}")
	if err != nil {
		return err
	}
	args := []string{"commit-tree", "-m", "agi: the files that a sync is about to write", "-p", to}
	if r.local != "" {
		args = append(args, "-p", r.local)
	}
	// It never leaves this machine, so it needs no name: whoever only reads need not tell git theirs.
	nobody := []string{"GIT_AUTHOR_NAME=agi", "GIT_AUTHOR_EMAIL=agi@localhost", "GIT_COMMITTER_NAME=agi", "GIT_COMMITTER_EMAIL=agi@localhost"}
	next, err := c.runWith(ctx, local, nobody, nil, append(args, strings.TrimSpace(tree))...)
	if err != nil {
		return err
	}
	if _, err := c.Git(ctx, "update-ref", nextRef, strings.TrimSpace(next)); err != nil {
		return err
	}
	if err := at("next", ""); err != nil {
		return err
	}
	return s.finish(ctx)
}

// goneFiles are the folded paths of the files that a change removes, and of their folders.
type goneFiles struct {
	fold  cases.Caser
	paths map[string]bool
}

func removals(changes []fileChange) goneFiles {
	g := goneFiles{cases.Fold(), map[string]bool{}}
	for _, ch := range changes {
		if ch.to != "" {
			continue
		}
		for p := foldPath(g.fold, ch.name); p != "."; p = path.Dir(p) {
			g.paths[p] = true
		}
	}
	return g
}

// makesRoom reports whether the new file name may have the place of one that goes.
func (g goneFiles) makesRoom(name string) bool { return g.paths[foldPath(g.fold, name)] }

// inTheWay returns what has the place of a file that a change writes and does not go with it: a file where
// the new one needs a folder, or something in a folder where the new one is a file.
func (s *Sync) inTheWay(ch fileChange, removed goneFiles) (string, error) {
	if ch.to == "" {
		return "", nil
	}
	for dir := path.Dir(ch.name); dir != "."; dir = path.Dir(dir) {
		if st, err := os.Lstat(s.c.file(dir)); err == nil && !st.IsDir() && !removed.makesRoom(dir) {
			return dir, nil
		}
	}
	if st, err := os.Lstat(s.c.file(ch.name)); err != nil || !st.IsDir() {
		return "", nil
	}
	other := ""
	err := filepath.WalkDir(s.c.file(ch.name), func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(s.c.Root, file)
		if err != nil {
			return err
		}
		if rel = filepath.ToSlash(rel); !removed.makesRoom(rel) {
			other = rel
			return fs.SkipAll
		}
		return nil
	})
	return other, err
}

// settled reports whether a file of the working tree is already what it should become. It fails with errMoved
// when the file is neither that nor what it was.
func (s *Sync) settled(ch fileChange) (bool, error) {
	if st, err := os.Lstat(s.c.file(ch.name)); err == nil && st.IsDir() {
		if ch.to == "" {
			return true, nil // the file is gone, and a folder has its place already
		}
		return false, fmt.Errorf("plan repo %s: %s is a folder, and the plan repo has a file there; move it away", s.c.Key, s.c.file(ch.name))
	}
	data, there, err := s.c.readFile(ch.name)
	if err != nil && !errors.Is(err, errTooLarge) {
		return false, err
	}
	id := ""
	if there {
		id = blobID(data)
	}
	switch id {
	case ch.to:
		return true, nil
	case ch.from:
		return false, nil
	}
	return false, errMoved
}

// finish does what refs/agi/next asks for, if it is there: it writes the files that differ, then moves the
// branch. A file is replaced in one step, so nobody reads half of one, and every file is either as it was or
// done. An edit that came in between is merged with the new text.
func (s *Sync) finish(ctx context.Context) error {
	c := s.c
	r, err := c.refs(ctx)
	if err != nil || r.next == "" {
		return err
	}
	out, err := c.Git(ctx, "rev-list", "--parents", "-n1", r.next)
	if err != nil {
		return err
	}
	commits := append(strings.Fields(out), "", "")
	to, from := commits[1], commits[2]
	if to == "" || from != r.local {
		// A person moved the branch since. What was written counts as changes of this machine.
		_, err := c.Git(ctx, "update-ref", "-d", nextRef)
		return err
	}
	changes, err := c.diff(ctx, from, r.next)
	if err != nil {
		return err
	}
	conflicts, err := c.diff(ctx, to, r.next)
	if err != nil {
		return err
	}
	before := map[string]string{}
	for _, ch := range changes {
		before[ch.name] = ch.from
	}
	mine := map[string]string{} // the files with a conflict, and their version on this machine
	open := map[string]string{} // and their text with both versions
	for _, ch := range conflicts {
		mine[ch.name], open[ch.name] = before[ch.name], ch.to
	}
	// First what goes: on a disk that ignores case, a renamed file has the place of the new one, and so has a
	// file that became a folder.
	for _, ch := range changes {
		if ch.to != "" {
			continue
		}
		done, err := s.settled(ch)
		if errors.Is(err, errMoved) {
			continue // an edited file stays, as when git merges
		}
		if err != nil {
			return err
		}
		if !done {
			if err := c.removeFile(ch.name); err != nil {
				return err
			}
		}
	}
	if err := at("removed", ""); err != nil {
		return err
	}
	var write []fileChange
	var ids []string
	for _, ch := range changes {
		if ch.to == "" {
			continue
		}
		done, err := s.settled(ch)
		if err != nil && !errors.Is(err, errMoved) {
			return err
		}
		if !done {
			write, ids = append(write, ch), append(ids, ch.to)
		}
	}
	if err := c.blobs(ctx, ids, func(i int, data []byte) error {
		if err := at("file", write[i].name); err != nil {
			return err
		}
		both, err := s.replace(ctx, write[i], data)
		if err != nil || both == nil {
			return err
		}
		mine[write[i].name] = write[i].from
		open[write[i].name], err = c.storeText(ctx, both)
		return err
	}); err != nil {
		return err
	}
	if err := at("index", ""); err != nil {
		return err
	}
	for name, id := range mine {
		if id == "" { // the index must have some version of it, else it does not know the conflict
			mine[name] = open[name]
		}
	}
	if err := s.resetIndex(ctx, to, mine); err != nil {
		return err
	}
	if err := at("branch", ""); err != nil {
		return err
	}
	theirs, err := c.blobIDs(ctx, to, sortedKeys(open))
	if err != nil {
		return err
	}
	var lines strings.Builder
	fmt.Fprintf(&lines, "update refs/heads/%s %s %s\ndelete %s %s\n", r.branch, to, orZero(from), nextRef, r.next)
	for _, name := range sortedKeys(open) {
		if open[name] != "" {
			fmt.Fprintf(&lines, "update %s %s\n", openRef(name, theirs[name]), open[name])
		}
	}
	_, err = c.runWith(ctx, local, nil, strings.NewReader(lines.String()), "update-ref", "-m", "agi: sync", "--stdin")
	return err
}

// replace gives a file its new text. When somebody changed it since it was compared, the two are merged. both is
// the text with the two versions when they conflict.
func (s *Sync) replace(ctx context.Context, ch fileChange, data []byte) (both []byte, err error) {
	c := s.c
	for range 3 {
		now, there, err := c.readFile(ch.name)
		if err != nil {
			return nil, err
		}
		text := data
		conflict := false
		if there && blobID(now) != ch.from {
			if kind := kindOf(ch.name); kind != bodyText && kind != pageFile {
				return nil, fmt.Errorf("plan repo %s: %s changed while agi was about to replace it; move it out of the clone and run the command again", c.Key, c.file(ch.name))
			}
			if why := notText(now); why != "" {
				return nil, fmt.Errorf("plan repo %s: %s %s, and the plan repo has a new version of it; move it out of the clone and run the command again", c.Key, c.file(ch.name), why)
			}
			var base []byte
			if ch.from != "" {
				if err := c.blobs(ctx, []string{ch.from}, func(_ int, old []byte) error { base = old; return nil }); err != nil {
					return nil, err
				}
			}
			if text, conflict, err = s.mergeText(ctx, now, base, data); err != nil {
				return nil, err
			}
		}
		// The last look: an editor that writes in the moment between this and the rename loses its text.
		if again, still, err := c.readFile(ch.name); err != nil {
			return nil, err
		} else if still != there || blobID(again) != blobID(now) {
			continue
		}
		if conflict {
			both = text
		}
		return both, s.writeFile(ch.name, text)
	}
	return nil, s.moving()
}

// writeFile replaces a file of the working tree in one step. checkTree has refused every name that is not
// safe; this looks once more because a mistake there would write anywhere on the disk.
func (s *Sync) writeFile(name string, data []byte) error {
	for _, part := range strings.Split(name, "/") {
		if problem := nameProblem(part); problem != "" {
			return fmt.Errorf("plan repo %s: %q %s", s.c.Key, name, problem)
		}
	}
	file := s.c.file(name)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(s.tmp, "file") // on the disk of the clone, and never left in it
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// removeFile removes a file and the folders that are empty then.
func (c *Clone) removeFile(name string) error {
	file := c.file(name)
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for dir := filepath.Dir(file); dir != c.Root && dir != c.Plans; dir = filepath.Dir(dir) {
		if os.Remove(dir) != nil {
			break
		}
	}
	return nil
}

// resetIndex makes the index hold commit, in one step. The files in conflict, whose version of this machine is
// given, are marked as such there: planstore then sets a body aside, also when its markers are inside a code
// fence.
func (s *Sync) resetIndex(ctx context.Context, commit string, conflict map[string]string) error {
	c := s.c
	marked, err := c.Git(ctx, "ls-files", "-u", "-z")
	if err != nil {
		return err
	}
	theirs, err := c.blobIDs(ctx, commit, sortedKeys(conflict))
	if err != nil {
		return err
	}
	var lines strings.Builder
	seen := map[string]bool{}
	for _, entry := range strings.Split(marked, "\x00") { // conflicts from before that nobody has settled
		if _, name, ok := strings.Cut(entry, "\t"); ok {
			if _, again := conflict[name]; !again {
				if !seen[name] {
					lines.WriteString(indexLines(name, ""))
				}
				seen[name] = true
				lines.WriteString(entry + "\x00")
			}
		}
	}
	for _, name := range sortedKeys(conflict) {
		lines.WriteString(indexLines(name, "")) // else the file is also there without a conflict
		for stage, id := range map[int]string{2: conflict[name], 3: theirs[name]} {
			if id != "" {
				fmt.Fprintf(&lines, "100644 %s %d\t%s\x00", id, stage, name)
			}
		}
	}
	// A copy, so that git keeps what it knows about the files that stay the same.
	tmp, index := filepath.Join(s.tmp, "next-index"), filepath.Join(c.Root, ".git", "index")
	if st, err := os.Lstat(index); err == nil {
		data, err := os.ReadFile(index)
		if err != nil {
			return err
		}
		if err := os.WriteFile(tmp, data, 0o600); err != nil {
			return err
		}
		// git compares the time of the index with those of the files to find an edit right after it.
		if err := os.Chtimes(tmp, st.ModTime(), st.ModTime()); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	env := []string{"GIT_INDEX_FILE=" + tmp}
	if _, err := c.runWith(ctx, local, env, nil, "read-tree", "--reset", commit); err != nil {
		return err
	}
	if lines.Len() > 0 {
		if _, err := c.runWith(ctx, local, env, strings.NewReader(lines.String()), "update-index", "-z", "--index-info"); err != nil {
			return err
		}
	}
	return os.Rename(tmp, index)
}
