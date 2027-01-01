package planrepo

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/cases"
)

// fileChange is one file that differs between two commits: its blobs, "" where it is not there.
type fileChange struct{ name, from, to string }

// diff lists the files that differ between two commits or trees. "" is the tree without files.
func (c *Clone) diff(ctx context.Context, from, to string) ([]fileChange, error) {
	if from == "" {
		from = emptyTree
	}
	out, err := c.Git(ctx, "diff-tree", "-r", "-z", "--raw", "--no-renames", "--no-abbrev", from, to)
	if err != nil || out == "" {
		return nil, err
	}
	var changes []fileChange
	parts := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		meta := strings.Fields(parts[i])
		if len(meta) != 5 {
			return nil, fmt.Errorf("git diff-tree in the plan repo: cannot read %q", parts[i])
		}
		ch := fileChange{name: parts[i+1], from: meta[2], to: meta[3]}
		if ch.from == zeroID {
			ch.from = ""
		}
		if ch.to == zeroID {
			ch.to = ""
		}
		if ch.from != ch.to { // else only the mode differs, which agi does not use
			changes = append(changes, ch)
		}
	}
	return changes, nil
}

// blobs passes the content of each blob to use, in order. The names may repeat.
func (c *Clone) blobs(ctx context.Context, ids []string, use func(i int, data []byte) error) (err error) {
	if len(ids) == 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd, err := c.command(ctx, local, "cat-file", "--batch")
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stderr = strings.NewReader(strings.Join(ids, "\n")+"\n"), &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	read := func() error {
		r := bufio.NewReader(out)
		for i, id := range ids {
			head, err := r.ReadString('\n')
			if err != nil {
				return err
			}
			meta := strings.Fields(head)
			if len(meta) != 3 || meta[0] != id || meta[1] != "blob" {
				return fmt.Errorf("cannot read %q", head)
			}
			size, err := strconv.Atoi(meta[2])
			if err != nil || size < 0 || size > maxFileSize {
				return fmt.Errorf("cannot read %q", head)
			}
			data := make([]byte, size+1) // with the line end that follows
			if _, err := io.ReadFull(r, data); err != nil {
				return err
			}
			if err := use(i, data[:size:size]); err != nil {
				return &useError{err}
			}
		}
		return nil
	}
	if err := read(); err != nil {
		stopped := ctx.Err()
		cancel()
		_ = cmd.Wait()
		var ours *useError
		switch {
		case errors.As(err, &ours):
			return ours.err
		case stopped != nil:
			return stopped
		}
		return gitError("cat-file", err, stderr.Bytes())
	}
	if err := finished(ctx, cmd.Wait()); err != nil {
		return gitError("cat-file", err, stderr.Bytes())
	}
	return nil
}

type useError struct{ err error }

func (e *useError) Error() string { return e.err.Error() }

// merge makes the plan branch hold r.remote and the changes of r.local, and changes the files to it. Without
// changes of this machine it moves the branch forward; else it makes one commit of all of them on top of
// r.remote. Only their sum counts, so a hundred offline commands merge as fast as one, and a text that was
// changed twice conflicts once at most.
//
// It returns before it changed anything when it cannot: with a *StopError for a person, with errMoved when a
// file changed since the last commit, and with a *TreeError when the result could not be checked out everywhere.
func (s *Sync) merge(ctx context.Context, r refs) error {
	if err := at("merge", ""); err != nil {
		return err
	}
	c := s.c
	s.yielded = nil
	if r.remote == "" {
		return nil
	}
	if r.remote == r.local {
		return c.keepNewer(nil)
	}
	forward := r.local == ""
	if !forward {
		have, err := c.isAncestor(ctx, r.remote, r.local)
		if err != nil {
			return err
		}
		if have {
			return c.keepNewer(nil)
		}
		if forward, err = c.isAncestor(ctx, r.local, r.remote); err != nil {
			return err
		}
	}
	settings, err := c.blobIDs(ctx, r.remote, []string{SettingsFile})
	if err != nil {
		return err
	}
	id, there := settings[SettingsFile]
	if !there {
		if r.local == "" {
			return nil // a repo in which nobody has set up a plan repo yet
		}
		return &StopError{Key: c.Key, Path: SettingsFile, Problem: "was deleted in the plan repo", Next: "Somebody must bring it back there"}
	}
	if err := c.blobs(ctx, []string{id}, func(_ int, data []byte) error {
		err := s.checkSettings(data)
		switch {
		case errors.Is(err, ErrTooOld):
			return errors.Join(err, c.keepNewer(data))
		case err != nil:
			return err // a mistake says nothing about the minimum, so what is kept stays
		}
		return c.keepNewer(nil)
	}); err != nil {
		return err
	}
	if forward {
		return s.change(ctx, r, r.remote, r.remote)
	}

	// The commits of this machine become one. commit did this already, unless this agi may not write here.
	if again, err := s.restore(ctx, r); err != nil {
		return err
	} else if again {
		return errMoved
	}
	base, err := c.mergeBase(ctx, r.local, r.remote)
	if err != nil {
		return err
	}
	if base == "" {
		return &StopError{Key: c.Key, Problem: "the commits on this machine and in the plan repo have nothing in common",
			Next: "Move the folder " + c.Home + " away and run `" + ConnectCommand + "`; the folder still holds what was not pushed"}
	}
	if err := c.checkOwnTree(ctx, r.local); err != nil {
		return err // here, where the message names a commit in which a person can mend it
	}
	was, err := c.list(ctx, base)
	if err != nil {
		return err
	}
	ours, err := c.list(ctx, r.local)
	if err != nil {
		return err
	}
	theirs, err := c.list(ctx, r.remote)
	if err != nil {
		return err
	}
	if err := s.yieldMoved(ctx, was, ours, theirs); err != nil {
		return err
	}
	keys := map[string]bool{}
	for _, l := range []listing{was, ours, theirs} {
		for key := range l.files {
			keys[key] = true
		}
	}
	touched := map[string]bool{}
	var merged []CommitFile // texts that nobody has seen before
	var open []CommitFile   // texts with a conflict: the commit has the version of the remote
	var lines strings.Builder
	for _, key := range sortedKeys(keys) {
		old, our, their := was.files[key].blob, ours.files[key].blob, theirs.files[key].blob
		name := spell(key, was, ours, theirs)
		there := theirs.files[key].name
		id := their
		var both *CommitFile
		switch {
		case our == old || our == their:
		case their == "" && old == "" && isSnapshot(name):
			id = our
			data, changed, err := s.withoutChanged(ctx, name, our, r.remote, ours, theirs)
			if err != nil {
				return err
			}
			if changed {
				id = ""
			}
			if data != nil {
				both = &CommitFile{Path: name, Data: data}
			}
		case their == old:
			id = our
		case our == "" || their == "":
			// A text is not lost because somebody deleted the file: git log shows who did.
			id = our + their
			s.notes = appendNew(s.notes, fmt.Sprintf("plan repo %s: %s was deleted on one side and changed on the other; agi kept the changed file", c.Key, name))
		default:
			data, conflict, err := s.mergeFile(ctx, r.branch, name, old, our, their)
			if err != nil {
				return cmp.Or(s.blocksRebase(ours, theirs), err)
			}
			both = &CommitFile{Path: name, Data: data}
			if conflict {
				open = append(open, *both)
				both = nil
			}
		}
		// A new text is no use without its record, which somebody else has deleted, and the other way round.
		of := recordOf(name)
		if there == "" {
			of = cmp.Or(of, bodyOf(name))
		}
		if of != "" && our != "" && our != old {
			key := ours.key(of)
			if f := ours.files[key]; f.name != "" && theirs.files[key].name == "" && was.files[key].name != "" {
				of = spell(key, was, ours, theirs)
				touched[of] = true
				lines.WriteString(indexLines(of, f.blob))
				s.note(plainPath(of) + " was deleted in the plan repo, and this machine changed " + path.Base(name) + "; agi kept both")
			}
		}
		if there != "" && (id == "" || there != name) {
			touched[there] = true
			lines.WriteString(indexLines(there, ""))
		}
		if both != nil {
			touched[name] = true
			merged = append(merged, *both)
		} else if id != "" && (id != their || there != name) {
			touched[name] = true
			lines.WriteString(indexLines(name, id))
		}
	}
	if len(merged) > 0 {
		if err := c.runBeforeCommit(ctx, merged); err != nil {
			return err
		}
	}
	for _, f := range merged {
		id, err := c.storeText(ctx, f.Data)
		if err != nil {
			return err
		}
		lines.WriteString(indexLines(f.Path, id))
	}
	to := r.remote
	made, err := s.tree(ctx, r.remote, lines.String())
	if err != nil {
		return err
	}
	// git drops a file from the index without a word when another one needs its name for a folder, and the
	// other way round.
	result, err := c.diff(ctx, r.remote, made)
	if err != nil {
		return err
	}
	for _, ch := range result {
		if !touched[ch.name] {
			return &StopError{Key: c.Key, Path: ch.name, Problem: "is a file in the plan repo, and this machine has a folder in its place, or a file where the plan repo has a folder",
				Next: "Rename yours in " + c.Root + " and run the command again"}
		}
	}
	if len(result) > 0 {
		if to, err = c.commitTree(ctx, made, "agi: sync the changes of one machine", r.remote); err != nil {
			return err
		}
		if err := c.checkOwnTree(ctx, to); err != nil {
			return err
		}
	}
	if len(open) == 0 {
		return s.change(ctx, r, to, to)
	}
	lines.Reset()
	for _, f := range open {
		id, err := c.storeText(ctx, f.Data)
		if err != nil {
			return err
		}
		lines.WriteString(indexLines(f.Path, id))
	}
	files, err := s.tree(ctx, to, lines.String())
	if err != nil {
		return err
	}
	return s.change(ctx, r, to, files)
}

// blocksRebase is the error for a file that no commit of this machine has and the plan repo does. The rebase that
// mergeFile asks for does not start while it is there.
func (s *Sync) blocksRebase(ours, theirs listing) error {
	for _, name := range sortedKeys(s.held) {
		key := ours.key(name)
		if _, err := os.Lstat(s.c.file(name)); err == nil && ours.files[key].name == "" && theirs.files[key].name != "" {
			return &StopError{Key: s.c.Key, Path: name, Problem: "is in the plan repo, and the version on this machine cannot be shared: it " + s.held[name].why,
				Next: "Move " + s.c.file(name) + " out of the clone, then run the command again"}
		}
	}
	return nil
}

// listing is what a commit has, by folded path: two names that differ only in case are one file, because they
// cannot be side by side on every disk.
type listing struct {
	all   []listed
	files map[string]listed
	names map[string]string // of the files and of their folders
	fold  cases.Caser
}

func (l listing) key(name string) string { return foldPath(l.fold, name) }

type listed struct {
	name, blob string
	link       bool
}

func (c *Clone) list(ctx context.Context, commit string) (l listing, err error) {
	l = listing{nil, map[string]listed{}, map[string]string{}, cases.Fold()}
	out, err := c.Git(ctx, "ls-tree", "-r", "-z", commit)
	if err != nil {
		return l, err
	}
	for _, entry := range strings.Split(out, "\x00") {
		meta, name, ok := strings.Cut(entry, "\t")
		if f := strings.Fields(meta); ok && len(f) == 3 {
			file := listed{name, f[2], !strings.HasPrefix(f[0], "100")}
			l.all = append(l.all, file)
			l.files[l.key(name)] = file
			for ; name != "." && l.names[l.key(name)] == ""; name = path.Dir(name) {
				l.names[l.key(name)] = name
			}
		}
	}
	return l, nil
}

// spell is the name of the file key after a merge. As with a text, the side that changed it since was wins, and
// theirs when both did.
func spell(key string, was, ours, theirs listing) string {
	name := ""
	for ; key != "."; key = path.Dir(key) {
		old, our, their := was.names[key], ours.names[key], theirs.names[key]
		part := their
		if their == "" || our != "" && path.Base(their) == path.Base(old) {
			part = our
		}
		if part == "" {
			part = old
		}
		name = path.Join(path.Base(part), name)
	}
	return name
}

// mergeFile merges one file that changed on both sides. A body merges line by line. Of a page a person
// decides every difference: conflict is true and data holds both versions, with markers around each place
// where they differ. Everything else that git cannot merge into a file that agi can read stops the sync.
func (s *Sync) mergeFile(ctx context.Context, branch, name, base, ours, theirs string) (data []byte, conflict bool, err error) {
	c := s.c
	stop := func(problem string) ([]byte, bool, error) {
		return nil, false, &StopError{Key: c.Key, Path: name, Problem: problem,
			Next: fmt.Sprintf("In %s run git rebase --autostash origin/%s, settle the file, then git add %s and git rebase --continue", c.Root, branch, name)}
	}
	ids := []string{ours, theirs}
	if base != "" {
		ids = append(ids, base)
	}
	texts := make([][]byte, 3)
	if err := c.blobs(ctx, ids, func(i int, data []byte) error { texts[i] = data; return nil }); err != nil {
		return nil, false, err
	}
	kind := kindOf(name)
	if base == "" && kind == recordFile && strings.Count(name, "/") == 4 && twoRecords(texts[0], texts[1]) { // in the folder of a table
		return nil, false, &StopError{Key: c.Key, Path: name, Problem: "is two records: this machine and another one made the same id, and one of them needs a new one",
			Next: fmt.Sprintf("In %s run git rebase --autostash origin/%s and git checkout --ours %s, which keeps the record of the plan repo, then git add %[3]s and git rebase --continue. "+
				"The next agi command says where your record is: insert it again, which gives it a new id, and correct what names it", c.Root, branch, name)}
	}
	if kind == bodyText || kind == pageFile {
		if notText(texts[0]) != "" || notText(texts[1]) != "" {
			return stop("was changed on this machine and in the plan repo, and agi cannot show both versions in it")
		}
	}
	if kind == pageFile {
		texts[2] = nil // against nothing, every line that is not the same on both sides is a conflict
	}
	if isSnapshot(name) {
		if data, ok := mergeSnapshots(texts[2], texts[0], texts[1]); ok {
			return data, false, nil
		}
		return stop("was changed on this machine and in the plan repo, and agi cannot merge the two")
	}
	if name == SettingsFile {
		if data, ok := mergeSettings(texts[2], texts[0], texts[1]); ok {
			return data, false, nil
		}
	}
	data, conflict, err = s.mergeText(ctx, texts[0], texts[2], texts[1])
	if err != nil {
		return nil, false, err
	}
	switch kind {
	case bodyText:
		if len(data) > maxBody {
			return stop("was changed on this machine and in the plan repo, and is too large with both changes")
		}
		return data, conflict, nil
	case pageFile:
		if !conflict { // one side is empty, and git takes the other
			mine, other := conflictLabels(texts[0], texts[1])
			data = slices.Concat([]byte(conflictStart+" "+mine+"\n"), endLine(texts[0]), []byte("=======\n"), endLine(texts[1]), []byte(conflictEnd+" "+other+"\n"))
		}
		return data, true, nil
	}
	const both = "was changed on this machine and in the plan repo, and agi cannot merge the two"
	if conflict || !json.Valid(data) {
		return stop(both)
	}
	if name == SettingsFile && s.checkSettings(data) != nil {
		return stop(both)
	}
	return data, false, nil
}

// twoRecords reports whether each text is a record of its own: two machines made one id, at different times. Two versions
// of one record, as when both machines moved the same plan, have one time or none.
func twoRecords(a, b []byte) bool {
	made := func(text []byte) string {
		var record struct {
			At string `json:"created_at"`
		}
		_ = json.Unmarshal(text, &record)
		return record.At
	}
	return made(a) != "" && made(b) != "" && made(a) != made(b)
}

// endLine is text with a line end after its last line.
func endLine(text []byte) []byte {
	if len(text) == 0 || text[len(text)-1] == '\n' {
		return text
	}
	return append(slices.Clone(text), '\n')
}

// mergeText merges two versions of a text. With a conflict the text holds both, marked with conflictLabels. git
// does not merge what has a zero byte: then the two are a conflict, which data only puts side by side.
func (s *Sync) mergeText(ctx context.Context, ours, base, theirs []byte) (data []byte, conflict bool, err error) {
	binary := func(text []byte) bool { return bytes.IndexByte(text, 0) >= 0 }
	if binary(ours) || binary(theirs) {
		return slices.Concat(ours, theirs), true, nil
	}
	if binary(base) {
		base = nil
	}
	mine, other := conflictLabels(ours, theirs)
	args := []string{"merge-file", "-p", "-q", "--marker-size=7", "-L", mine, "-L", "before", "-L", other}
	for i, text := range [][]byte{ours, base, theirs} {
		file := filepath.Join(s.tmp, "merge-"+strconv.Itoa(i))
		if err := os.WriteFile(file, text, 0o600); err != nil {
			return nil, false, err
		}
		args = append(args, file)
	}
	cmd, err := s.c.command(ctx, local, args...)
	if err != nil {
		return nil, false, err
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = finished(ctx, cmd.Run())
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() < 128 { // the number of conflicts
		return stdout.Bytes(), true, nil
	}
	if err != nil {
		return nil, false, gitError("merge-file", err, stderr.Bytes())
	}
	return stdout.Bytes(), false, nil
}
