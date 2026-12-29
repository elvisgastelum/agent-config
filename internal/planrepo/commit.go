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
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"
)

// maxBody is the size limit of one body, as in planstore.
const maxBody = 1 << 20

// emptyTree is the tree without files, which every git knows.
const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// The lines around the two versions of a conflict in a body or a page.
const (
	labelOurs   = "this machine"
	labelTheirs = "plan repo"
)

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

// commit commits every known file that changed. What it does not commit is in s.held afterwards. It runs with
// the lock.
func (s *Sync) commit(ctx context.Context) error {
	for range 3 {
		if err := s.commitOnce(ctx); !errors.Is(err, errMoved) {
			return err
		}
	}
	return s.moving()
}

func (s *Sync) commitOnce(ctx context.Context) error {
	c := s.c
	s.held = map[string]heldFile{}
	if ok, _ := s.usable(); !ok {
		return nil // settle says why, once what is fetched did not help
	}
	out, err := c.run(ctx, local, "-c", "core.fileMode=false", "status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all")
	if err != nil || out == "" {
		return err
	}
	r, err := c.refs(ctx)
	if err != nil {
		return err
	}
	var names []string
	states := map[string]string{}
	for _, entry := range strings.Split(strings.TrimSuffix(out, "\x00"), "\x00") {
		if len(entry) < 4 {
			return fmt.Errorf("git status in the plan repo: cannot read %q", entry)
		}
		names = append(names, entry[3:])
		states[entry[3:]] = entry[:2]
	}
	committed, err := c.blobIDs(ctx, r.local, names)
	if err != nil {
		return err
	}
	var files []CommitFile
	var lost []string
	var index strings.Builder
	for _, name := range names {
		state := states[name]
		unmerged := strings.Contains(state, "U") || state == "AA" || state == "DD"
		data, held, err := s.load(name, state == "??", unmerged)
		if err != nil {
			return err
		}
		if held != nil && held.lost {
			if committed[name] != "" {
				lost = append(lost, name)
				continue
			}
			held = nil // it was only in the index
		}
		if held != nil {
			s.held[name] = *held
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
	if len(lost) > 0 {
		if err := s.bringBack(ctx, lost, committed); err != nil {
			return err
		}
		return errMoved
	}
	if len(files) > 0 {
		if err := c.runBeforeCommit(ctx, files); err != nil {
			return err
		}
		if err := s.store(ctx, files); err != nil {
			return err
		}
		var changed strings.Builder
		for _, f := range files {
			changed.WriteString(indexLines(f.Path, f.id()))
		}
		tree, err := s.tree(ctx, r.local, changed.String())
		if err != nil {
			return err
		}
		commit, err := c.commitTree(ctx, tree, fmt.Sprintf("agi: update %d %s", len(files), plural(len(files), "file")), r.local)
		if err != nil {
			return err
		}
		if _, err := c.Git(ctx, "update-ref", "-m", "agi: commit", "refs/heads/"+r.branch, commit, orZero(r.local)); err != nil {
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

// bringBack writes the files names again, whose blobs are given. agi never deletes a record, so one that is gone
// was removed by a slip, and with it the body it had. The bodies come back first: a missing body beside its
// record means that somebody deleted the body, so when agi is stopped in between, the record must still be gone.
func (s *Sync) bringBack(ctx context.Context, names []string, blobs map[string]string) error {
	order := slices.Clone(names)
	slices.SortStableFunc(order, func(a, b string) int {
		return cmp.Compare(kindOf(b), kindOf(a)) // bodyText is after recordFile
	})
	ids := make([]string, len(order))
	for i, name := range order {
		ids[i] = blobs[name]
	}
	if err := s.c.blobs(ctx, ids, func(i int, data []byte) error {
		if _, there, err := s.c.readFile(order[i]); err != nil || there {
			return err
		}
		if err := at("restore", order[i]); err != nil {
			return err
		}
		return s.writeFile(order[i], data)
	}); err != nil {
		return err
	}
	more := ""
	if n := len(names) - 1; n > 0 {
		more = fmt.Sprintf(" and %d more", n)
	}
	s.notes = appendNew(s.notes, fmt.Sprintf("plan repo %s: %s%s had been deleted on this machine; agi never deletes a record and brought it back. "+
		"To put a plan away, set its state to archived or cancelled", s.c.Key, plainPath(names[0]), more))
	return nil
}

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
func (s *Sync) load(name string, untracked, unmerged bool) (data []byte, held *heldFile, err error) {
	c := s.c
	hold := func(why string) ([]byte, *heldFile, error) { return nil, &heldFile{why: why}, nil }
	kind := kindOf(name)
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
			record, _ := BodyRecord(strings.TrimPrefix(name, PlansDir+"/"))
			if _, there, err := c.readFile(path.Join(PlansDir, record)); err != nil {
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
		return data, nil, nil
	case bodyText:
		record, _ := BodyRecord(strings.TrimPrefix(name, PlansDir+"/"))
		if _, there, err := c.readFile(path.Join(PlansDir, record)); err != nil {
			return nil, nil, err
		} else if !there && untracked {
			return hold("describes no record, so it is not shared")
		}
		if why := notText(data); why != "" {
			return hold(why + ", so it is not shared")
		}
	case pageFile:
		if untracked {
			return hold("is a new page that nobody has added to git, so it is not shared")
		}
	}
	if unmerged && hasOurMarkers(data) || !unmerged && HasConflictMarkers(string(data)) {
		return nil, &heldFile{conflict: true, why: fmt.Sprintf("was changed on this machine and in the plan repo. Edit %s: keep the right text and remove the lines that start with <<<<<<<, ======= and >>>>>>>. "+
			"The next command then shares it; until then it stays on this machine, and all other files are shared", c.file(name))}, nil
	}
	return data, nil, nil
}

// hasOurMarkers reports whether the conflict that agi wrote into the text is still there, also inside a code
// fence.
func hasOurMarkers(data []byte) bool {
	for _, line := range bytes.Split(data, []byte("\n")) {
		switch string(bytes.TrimSuffix(line, []byte("\r"))) {
		case conflictStart + " " + labelOurs, conflictEnd + " " + labelTheirs:
			return true
		}
	}
	return false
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
	return strings.TrimSpace(out), nil
}
