package planrepo

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"syscall"
	"unicode/utf8"
)

// maxBody is the size limit of one body, as in planstore.
const maxBody = 1 << 20

// emptyTree is the tree without files, which every git knows.
const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// heldFile is a file with changes that agi does not commit. silent ones are not worth a message.
type heldFile struct {
	why      string
	silent   bool
	conflict bool
	lost     bool // it is gone, and agi brings it back
}

// ErrNoIdentity means that git does not know who commits.
var ErrNoIdentity = errors.New("git does not know your name and email address, which every commit needs, so your changes stay on this machine. " +
	`Run git config --global user.name "<name>" and git config --global user.email "<address>"; everyone who can read the plan repo sees both`)

// commit commits every known file that changed, and brings back the records that are gone. What it does not
// commit is in s.held afterwards. It runs with the lock.
func (s *Sync) commit(ctx context.Context) error {
	for range 6 { // files that come back take four of them
		again, err := s.commitAndRestore(ctx)
		if err == nil && !again {
			s.rest, err = s.c.refs(ctx)
			return err
		}
		if err != nil && !errors.Is(err, errMoved) {
			return err
		}
	}
	return s.moving()
}

// atRest reports whether the clone is where commit left it earlier in this sync: every ref is what it was. A file may
// have changed since, but it can wait for the commit after the command, and merge looks at each file that it replaces.
func (s *Sync) atRest(ctx context.Context) (bool, error) {
	r, err := s.c.refs(ctx)
	return err == nil && s.rest.branch != "" && reflect.DeepEqual(r, s.rest), err
}

func (s *Sync) commitAndRestore(ctx context.Context) (again bool, err error) {
	r, err := s.c.refs(ctx)
	if err != nil {
		return false, err
	}
	// First, because the commits of agi move lastRef too.
	if err := s.dropOpen(ctx, r, false); err != nil {
		return false, err
	}
	if err := s.nameDropped(ctx, r); err != nil {
		return false, err
	}
	if err := at("named", ""); err != nil {
		return false, err
	}
	if err := s.commitOnce(ctx); err != nil {
		return false, err
	}
	if ok, _ := s.usable(); !ok {
		if _, there, err := s.c.readFile(SettingsFile); err != nil || there {
			return false, nil // this agi may not write here; settle says why
		}
	}
	if r, err = s.c.refs(ctx); err != nil {
		return false, err
	}
	if again, err := s.restore(ctx, r); err != nil || again {
		return again, err
	}
	return false, s.dropOpen(ctx, r, true)
}

func (s *Sync) commitOnce(ctx context.Context) error {
	c := s.c
	s.held = map[string]heldFile{}
	usable, _ := s.usable()
	if !usable {
		if _, there, err := c.readFile(SettingsFile); err != nil || there {
			return nil // settle says why, once what is fetched did not help
		}
	}
	out, err := c.run(ctx, local, "-c", "core.fileMode=false", "status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all", "--ignored=traditional")
	if err != nil || out == "" {
		return err
	}
	r, err := c.refs(ctx)
	if err != nil {
		return err
	}
	if !usable {
		// The branch may be from before the settings file, as after a git reset. The merge brings it.
		if usable, err = s.sharedSettings(ctx, r); err != nil {
			return err
		}
	}
	var names []string
	states := map[string]string{}
	for _, entry := range strings.Split(strings.TrimSuffix(out, "\x00"), "\x00") {
		if len(entry) < 4 {
			return fmt.Errorf("git status in the plan repo: cannot read %q", entry)
		}
		name, state := entry[3:], entry[:2]
		if state == "!!" {
			// An ignore file of this machine decides nothing about what agi shares. It only keeps agi from naming
			// the files that it would not share anyway.
			if state = "??"; kindOf(name) == unknownFile {
				continue
			}
		}
		if states[name] != "" {
			continue // as after git rm --cached: gone from the index, and then untracked. It is a changed file
		}
		names = append(names, name)
		states[name] = state
	}
	committed, err := c.blobIDs(ctx, r.local, names)
	if err != nil {
		return err
	}
	var files []CommitFile
	var stages []string // files that are gone and that git holds as unmerged
	var gone []string   // records with their bodies, and whatever git has staged a text of
	var index strings.Builder
	for _, name := range names {
		state := states[name]
		unmerged := strings.Contains(state, "U") || state == "AA" || state == "DD"
		if state == "AD" {
			gone = append(gone, name) // only git has it, whatever it is
			continue
		}
		data, held, err := s.load(ctx, r, name, state == "??", committed[name] == "", unmerged)
		if err != nil {
			return err
		}
		if held != nil && held.lost && !unmerged {
			if folded, err := s.foldedAway(ctx, r.local, name, committed[name]); err != nil {
				return err
			} else if folded {
				held = nil // its deletion is shared, as that of a body is
			}
		}
		if unmerged && (data == nil && held == nil || held != nil && held.lost) {
			stages = append(stages, name)
		}
		if held != nil && held.lost {
			gone = append(gone, name)
			continue
		}
		if held != nil {
			s.held[name] = *held
			continue
		}
		if data == nil && !unmerged && strings.ContainsAny(state[:1], "AMT") {
			gone = append(gone, name)
			continue
		}
		file := CommitFile{Path: name, Data: data, Deleted: data == nil}
		if id := file.id(); id != committed[name] {
			files = append(files, file)
		} else if state[0] == ' ' {
			continue // only its time or its mode changed
		}
		index.WriteString(indexLines(name, file.id()))
	}
	if err := s.nameStages(ctx, r, stages); err != nil {
		return err
	}
	if len(gone) > 0 {
		return cmp.Or(s.commitGone(ctx, r, gone, committed), errMoved)
	}
	if !usable {
		s.held = map[string]heldFile{}
		return nil // restore looks for the settings, or nobody has made a plan repo here yet
	}
	if len(files) > 0 {
		if err := c.runBeforeCommit(ctx, files); err != nil {
			return err
		}
		if err := s.store(ctx, files); err != nil {
			return err
		}
		var changed, settled strings.Builder
		for _, f := range files {
			changed.WriteString(indexLines(f.Path, f.id()))
			settled.WriteString(s.typed[f.Path])
			delete(s.onDisk, f.Path) // now it is in the commit
		}
		tree, err := s.tree(ctx, r.local, changed.String())
		if err != nil {
			return err
		}
		commit, err := c.commitTree(ctx, tree, fmt.Sprintf("agi: update %d %s", len(files), plural(len(files), "file")), r.local)
		if err != nil {
			return err
		}
		if err := s.keep(s.removed(r, files)); err != nil {
			return err
		}
		if err := s.moveBranch(ctx, r, commit, "commit", settled.String()); err != nil {
			return err
		}
	}
	// Last: when agi is killed before this, git status names the files again and the loop above finds that they
	// are what the commit holds.
	if err := at("committed", ""); err != nil {
		return err
	}
	if index.Len() == 0 {
		return nil
	}
	_, err = c.runWith(ctx, local, nil, strings.NewReader(index.String()), "update-index", "-z", "--index-info")
	return err
}

// sharedSettings reports whether the plan repo has settings that this agi can use.
func (s *Sync) sharedSettings(ctx context.Context, r refs) (ok bool, err error) {
	if r.remote == "" {
		return false, nil
	}
	ids, err := s.c.blobIDs(ctx, r.remote, []string{SettingsFile})
	if err != nil || ids[SettingsFile] == "" {
		return false, err
	}
	err = s.c.blobs(ctx, []string{ids[SettingsFile]}, func(_ int, data []byte) error {
		ok = s.checkSettings(data) == nil
		return nil
	})
	return ok, err
}

func (s *Sync) note(text string) { s.notes = appendNew(s.notes, "plan repo "+s.c.Key+": "+text) }

func appendNew(list []string, text string) []string {
	for _, have := range list {
		if have == text {
			return list
		}
	}
	return append(list, text)
}

func plural(n int, noun string) string {
	if n == 1 {
		return noun
	}
	return noun + "s"
}

// id is the git name of the content of the file, "" for a deleted one.
func (f CommitFile) id() string {
	if f.Deleted {
		return ""
	}
	return blobID(f.Data)
}

func blobID(data []byte) string {
	h := sha1.New() // the clone uses sha1 names, see fixedConfig
	_, _ = fmt.Fprintf(h, "blob %d\x00", len(data))
	_, _ = h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

const zeroID = "0000000000000000000000000000000000000000"

func orZero(id string) string {
	if id == "" {
		return zeroID
	}
	return id
}

// indexLines sets the file name in an index to the blob id, or removes it for "". The first line also ends a
// conflict that the index holds.
func indexLines(name, id string) string {
	lines := "0 " + zeroID + "\t" + name + "\x00"
	if id != "" {
		lines += "100644 " + id + "\t" + name + "\x00"
	}
	return lines
}

// load reads the file name of the working tree, nil when it is gone. held is set when agi must not commit it.
// fresh means that no commit has it yet.
func (s *Sync) load(ctx context.Context, r refs, name string, untracked, fresh, unmerged bool) (data []byte, held *heldFile, err error) {
	c := s.c
	hold := func(why string) ([]byte, *heldFile, error) { return nil, &heldFile{why: why}, nil }
	kind := kindOf(name)
	if !fresh {
		kind = kindOf(knownName(name)) // restore gives it that name, with the text that it has now
	}
	if name == SettingsFile {
		if _, there, err := c.readFile(name); err != nil || !there {
			return nil, &heldFile{lost: true}, err
		}
		if text, err := readSettings(c.file(name)); err == nil {
			ids, err := c.blobIDs(ctx, r.local, []string{name})
			if err != nil {
				return nil, nil, err
			}
			if ours, err := c.wroteSettings(ids[name], text); err != nil || ours {
				return text, nil, err
			}
		}
	}
	if kind == unknownFile {
		hidden := strings.HasPrefix(name, ".") || strings.Contains(name, "/.") || strings.HasSuffix(name, "~")
		return nil, &heldFile{why: "is not a file that agi shares, so it stays on this machine", silent: hidden}, nil
	}
	data, there, err := c.readFile(name)
	if errors.Is(err, errTooLarge) {
		return hold(fmt.Sprintf("is larger than %d MiB, so it is not shared", maxFileSize>>20))
	}
	if err != nil {
		return nil, nil, err
	}
	if !there {
		if kind == recordFile {
			return nil, &heldFile{lost: true}, nil
		}
		if kind == bodyText {
			// Without its record it was not deleted as a body: somebody removed the plan or its folder.
			record := strings.TrimSuffix(name, ".md") + ".json"
			if _, there, err := c.readFile(record); err != nil {
				return nil, nil, err
			} else if !there {
				return nil, &heldFile{lost: true}, nil
			}
		}
		return nil, nil, nil
	}
	if data == nil {
		data = []byte{}
	}
	switch kind {
	case recordFile:
		if !json.Valid(data) {
			return hold("is not valid JSON, so it is not shared")
		}
		if isSnapshot(name) {
			ids, err := c.blobIDs(ctx, r.local, []string{name})
			if err != nil {
				return nil, nil, err
			}
			if why, err := s.unfitSnapshot(ctx, ids[name], data); err != nil {
				return nil, nil, err
			} else if why != "" {
				return hold(why + ", so it is not shared. Delete the file, and the next command brings back the version before it")
			}
		}
		return data, nil, nil
	case bodyText:
		record := strings.TrimSuffix(name, ".md") + ".json"
		of, there, err := c.readFile(record)
		if err != nil && !errors.Is(err, errTooLarge) {
			return nil, nil, err
		}
		if err == nil && !there {
			if there, err = c.misspelled(ctx, r.local, record); err != nil {
				return nil, nil, err
			} else if there {
				of = []byte("{}") // a record in the commit is fit, or toPush says so
			}
		}
		switch {
		case err != nil || there && !json.Valid(of):
			if ids, err := c.blobIDs(ctx, r.local, []string{record}); err != nil {
				return nil, nil, err
			} else if ids[record] == "" {
				return hold("describes " + path.Base(record) + ", which is not shared yet, so it is not either")
			}
		case !there && fresh:
			return hold("describes no record, so it is not shared")
		case !there:
			// It may be a new text in the place of one that went with the record. restore merges the two. A body
			// whose record somebody deleted for everyone is a text like any other.
			if had, err := s.had(ctx, r, record); err != nil {
				return nil, nil, err
			} else if had {
				return nil, &heldFile{lost: true}, nil
			}
		}
		if why := notText(data); why != "" {
			return hold(why + ", so it is not shared")
		}
	case pageFile:
		if untracked {
			return hold(fmt.Sprintf("is a new page that nobody has added to git, so it is not shared. To share it, run git -C %s add -- %s", ShellWord(c.Root), ShellWord(plainPath(name))))
		}
	}
	if HasConflictMarkers(string(data)) || unmerged && hasMarkerLine(string(data)) {
		return nil, &heldFile{conflict: true, why: fmt.Sprintf("was changed on this machine and in the plan repo. Edit %s: keep the right text and remove the lines that start with <<<<<<<, ======= and >>>>>>>. "+
			"The next command then shares it; until then it stays on this machine, and all other files are shared", c.file(name))}, nil
	}
	return data, nil, nil
}

// misspelled reports whether the file name is there and in commit with another case, as after git mv.
func (c *Clone) misspelled(ctx context.Context, commit, name string) (bool, error) {
	if commit == "" {
		return false, nil
	}
	files, err := c.list(ctx, commit)
	if err != nil {
		return false, err
	}
	is := files.files[files.key(name)].name
	if is == "" || is == name {
		return false, nil
	}
	_, there, err := c.readFile(is)
	return there, err
}

// had reports whether restore can bring the record back: this machine has a version of it that is fit, in its
// commit or in one that is not pushed.
func (s *Sync) had(ctx context.Context, r refs, record string) (bool, error) {
	ids, err := s.c.blobIDs(ctx, r.remote, []string{record})
	if err != nil {
		return false, err
	}
	files, err := s.c.list(ctx, r.local)
	if err != nil {
		return false, err
	}
	touched, _, err := s.c.touches(ctx, r)
	if err != nil {
		return false, err
	}
	key := files.key(record)
	var versions []old
	if f := files.files[key]; f.blob != "" && !f.link {
		versions = append(versions, old{mode: "100644", blob: f.blob})
	}
	for _, t := range touched {
		if t.blob != "" && files.key(knownName(t.name)) == key {
			versions = append(versions, t.old)
		}
	}
	for _, v := range versions {
		if why, err := s.unfitVersion(ctx, record, v, ids[record]); err != nil || why == "" {
			return why == "" && err == nil, err
		}
	}
	return false, nil
}

// plainWord is a path that no shell changes, also on Windows.
var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./:\\@%+=,-]+$`)

// ShellWord is a path as a shell takes it. agi shares no name with a double quote.
func ShellWord(path string) string {
	if plainWord.MatchString(path) {
		return path
	}
	if !strings.ContainsAny(path, "$`!") {
		return `"` + path + `"`
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

func notText(data []byte) string {
	switch {
	case len(data) > maxBody:
		return fmt.Sprintf("is larger than %d bytes", maxBody)
	case bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data):
		return "is not UTF-8 text"
	}
	return ""
}

func (c *Clone) file(name string) string { return filepath.Join(c.Root, filepath.FromSlash(name)) }

var errTooLarge = errors.New("the file is too large")

// readFile reads a file of the working tree, whose folders checkFiles has checked.
func (c *Clone) readFile(name string) (data []byte, there bool, err error) {
	file := c.file(name)
	st, err := os.Lstat(file)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if st.IsDir() {
		return nil, false, nil // a folder that took the place of the file
	}
	if !st.Mode().IsRegular() {
		return nil, false, fmt.Errorf("plan repo %s: %s is not a regular file", c.Key, file)
	}
	if st.Size() > maxFileSize {
		return nil, true, errTooLarge
	}
	data, err = os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	return data, err == nil, err
}

// blobIDs are the git names of the files names in commit, without those that it does not have.
func (c *Clone) blobIDs(ctx context.Context, commit string, names []string) (map[string]string, error) {
	ids := map[string]string{}
	if commit == "" || len(names) == 0 {
		return ids, nil
	}
	var in strings.Builder
	asked := make([]string, 0, len(names))
	for _, name := range names {
		if !strings.Contains(name, "\n") { // agi commits no such file
			asked = append(asked, name)
			in.WriteString(commit + ":" + name + "\n")
		}
	}
	out, err := c.runWith(ctx, local, nil, strings.NewReader(in.String()), "cat-file", "--batch-check=%(objectname)")
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != len(asked) {
		return nil, errors.New("git cat-file in the plan repo: an answer is missing")
	}
	for i, line := range lines {
		if len(line) == len(zeroID) && !strings.Contains(line, " ") {
			ids[asked[i]] = line
		}
	}
	return ids, nil
}

// store puts the content of files into the object store. It fails with errMoved when one is no longer what was
// read, so that a commit holds what was checked.
func (s *Sync) store(ctx context.Context, files []CommitFile) error {
	var in, want strings.Builder
	for _, f := range files {
		if !f.Deleted {
			in.WriteString(f.Path + "\n")
			want.WriteString(f.id() + "\n")
		}
	}
	if in.Len() == 0 {
		return nil
	}
	got, err := s.c.runWith(ctx, local, nil, strings.NewReader(in.String()), "hash-object", "-w", "--no-filters", "--stdin-paths")
	if err != nil && ctx.Err() == nil {
		for _, f := range files {
			if _, there, readErr := s.c.readFile(f.Path); readErr == nil && !there && !f.Deleted {
				return errMoved
			}
		}
	}
	if err == nil && got != want.String() {
		return errMoved
	}
	return err
}

// storeText puts one text that is in no file into the object store.
func (c *Clone) storeText(ctx context.Context, data []byte) (id string, err error) {
	out, err := c.runWith(ctx, local, nil, bytes.NewReader(data), "hash-object", "-w", "--stdin")
	return strings.TrimSpace(out), err
}

// tree writes the tree of commit, changed by lines (see indexLines). It uses an index of its own.
func (s *Sync) tree(ctx context.Context, commit, lines string) (string, error) {
	index := []string{"GIT_INDEX_FILE=" + filepath.Join(s.tmp, "index")}
	from := []string{"read-tree", commit}
	if commit == "" {
		from = []string{"read-tree", "--empty"}
	}
	if _, err := s.c.runWith(ctx, local, index, nil, from...); err != nil {
		return "", err
	}
	if _, err := s.c.runWith(ctx, local, index, strings.NewReader(lines), "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	out, err := s.c.runWith(ctx, local, index, nil, "write-tree")
	return strings.TrimSpace(out), err
}

// commitTree makes a commit of tree in the name of the person.
func (c *Clone) commitTree(ctx context.Context, tree, message string, parents ...string) (string, error) {
	args := []string{"commit-tree", "-m", message}
	for _, p := range parents {
		if p != "" {
			args = append(args, "-p", p)
		}
	}
	out, err := c.Git(ctx, append(args, tree)...)
	if err != nil {
		if text := err.Error(); strings.Contains(text, "ident name") || strings.Contains(text, "tell me who you are") ||
			strings.Contains(text, "was given and auto-detection is disabled") {
			return "", fmt.Errorf("plan repo %s: %w", c.Key, ErrNoIdentity)
		}
		return "", err
	}
	commit := strings.TrimSpace(out)
	if len(parents) == 1 && parents[0] != "" {
		c.facts.child(commit, parents[0])
	}
	return commit, nil
}
