package planrepo

import (
	"cmp"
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
		if held, ok := s.held[bodyOf(ch.name)]; ok && ch.to == "" && held.conflict {
			// The merge keeps the record of a changed body, but only of one that is committed.
			return &StopError{Key: c.Key, Path: ch.name, Problem: "was deleted in the plan repo, and its text on this machine has a conflict: " + plainPath(bodyOf(ch.name)) + " " + held.why,
				Next: "Settle that first, then run the command again"}
		}
		done, moved := s.settled(ch)
		if moved == nil && done {
			continue
		}
		if held, ok := s.held[ch.name]; ok {
			if _, err := os.Lstat(c.file(ch.name)); errors.Is(err, fs.ErrNotExist) {
				continue // agi does not share that it is gone, so it comes back
			}
			next := "Settle that first, then run the command again"
			if kindOf(ch.name) == unknownFile {
				next = "Move " + c.file(ch.name) + " out of the clone, then run the command again"
			}
			return &StopError{Key: c.Key, Path: ch.name, Problem: "was changed in the plan repo, and the version on this machine cannot be shared: it " + held.why, Next: next}
		}
		if ch.from == "" && removed.makesRoom(ch.name) {
			continue // what is there now is the file that goes
		}
		if moved != nil {
			return moved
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
	// From here on the change happens, also after a crash.
	if err := s.keep(s.yielded); err != nil {
		return err
	}
	s.yielded = nil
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
	open := map[string]string{} // the texts with a conflict
	for _, ch := range conflicts {
		open[ch.name] = ch.to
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
		open[write[i].name], err = c.storeText(ctx, both)
		return err
	}); err != nil {
		return err
	}
	if err := at("index", ""); err != nil {
		return err
	}
	if err := s.resetIndex(ctx, from, to, changes); err != nil {
		return err
	}
	if err := at("branch", ""); err != nil {
		return err
	}
	if err := s.keepOnDisk(); err != nil {
		return err
	}
	theirs, err := c.blobIDs(ctx, to, sortedKeys(open))
	if err != nil {
		return err
	}
	var lines strings.Builder
	fmt.Fprintf(&lines, "update refs/heads/%s %s %s\nupdate %s %s\ndelete %s %s\n", r.branch, to, orZero(from), lastRef, to, nextRef, r.next)
	for _, name := range sortedKeys(open) {
		if open[name] != "" {
			more, err := s.replaceOpen(ctx, r, name, theirs[name], open[name])
			if err != nil {
				return err
			}
			lines.WriteString(more)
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
		if errors.Is(err, errTooLarge) {
			return nil, fmt.Errorf("plan repo %s: %s is larger than %d MiB, and the plan repo has a new version of it; move it out of the clone and run the command again", c.Key, c.file(ch.name), maxFileSize>>20)
		}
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
			if notText(data) != "" {
				return nil, fmt.Errorf("plan repo %s: %s changed while agi was about to replace it; move it out of the clone and run the command again", c.Key, c.file(ch.name))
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

// notInFile reports whether the text id has a line that the file name does not have.
func (s *Sync) notInFile(ctx context.Context, name, id string) (more bool, err error) {
	if large, err := s.c.tooLarge(ctx, id); err != nil || large {
		return large, err
	}
	now, _, err := s.c.readFile(name)
	if err != nil && !errors.Is(err, errTooLarge) {
		return false, err
	}
	err = s.c.blobs(ctx, []string{id}, func(_ int, data []byte) error { more = moreLines(data, now); return nil })
	return more, err
}

// resetIndex makes the index hold the commit to instead of from, in one step. What git holds as unmerged stays so:
// a person has to settle it, for example after a git stash pop. And so does what a person has staged and agi does
// not commit. Of a file that is among the changes, a note names the staged text.
func (s *Sync) resetIndex(ctx context.Context, from, to string, changes []fileChange) error {
	c := s.c
	marked, err := c.Git(ctx, "ls-files", "-u", "-z")
	if err != nil {
		return err
	}
	var lines strings.Builder
	last := ""
	for _, entry := range strings.Split(marked, "\x00") {
		if _, name, ok := strings.Cut(entry, "\t"); ok {
			if name != last {
				lines.WriteString(indexLines(name, "")) // else the file is also there without a conflict
			}
			last = name
			lines.WriteString(entry + "\x00")
		}
	}
	staged, err := c.Git(ctx, "diff-index", "--cached", "--raw", "-z", "--no-renames", "--no-abbrev", "--diff-filter=AM", cmp.Or(from, emptyTree))
	if err != nil {
		return err
	}
	changed := map[string]string{}
	for _, ch := range changes {
		changed[ch.name] = ch.to
	}
	new, err := c.blobIDs(ctx, to, sortedKeys(changed))
	if err != nil {
		return err
	}
	var notes []string
	parts := strings.Split(strings.TrimSuffix(staged, "\x00"), "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		meta, name := strings.Fields(parts[i]), parts[i+1]
		if len(meta) != 5 || meta[3] == zeroID {
			continue
		}
		work, ok := changed[name]
		if !ok {
			lines.WriteString(meta[1] + " " + meta[3] + "\t" + name + "\x00")
		} else if meta[3] != work && meta[3] != new[name] && meta[1] != "160000" {
			// Staged since agi was killed in the middle of this. The index has room for one version only.
			if more, err := s.notInFile(ctx, name, meta[3]); err != nil {
				return err
			} else if more {
				notes = append(notes, fmt.Sprintf("%s has a new version from the plan repo, and what was staged of it on this machine was never shared. git -C %s cat-file -p %s shows it", plainPath(name), c.Root, meta[3]))
			}
		}
	}
	if err := s.keep(notes); err != nil {
		return err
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
	if _, err := c.runWith(ctx, local, env, nil, "read-tree", "--reset", to); err != nil {
		return err
	}
	if lines.Len() > 0 {
		if _, err := c.runWith(ctx, local, env, strings.NewReader(lines.String()), "update-index", "-z", "--index-info"); err != nil {
			return err
		}
	}
	return os.Rename(tmp, index)
}
