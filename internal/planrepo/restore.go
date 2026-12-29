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
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/text/cases"
)

// openRefs hold the text of every conflict that nobody has settled yet, with both versions. The commit has only
// the one of the remote, so without them the other would be gone when somebody deletes the file.
const openRefs = "refs/agi/open/"

// openRef is the name of that ref for the file name, whose version in the commit is theirs.
func openRef(name, theirs string) string {
	h := sha1.Sum([]byte(name))
	return openRefs + hex.EncodeToString(h[:]) + "-" + orZero(theirs)
}

// dropOpen forgets the texts of the conflicts that are settled, which is every one that commit does not hold.
func (s *Sync) dropOpen(ctx context.Context, r refs) error {
	if len(r.open) == 0 {
		return nil
	}
	held := map[string]bool{}
	for name := range s.held {
		held[openRef(name, "")[:len(openRefs)+2*sha1.Size]] = true
	}
	var lines strings.Builder
	for _, ref := range sortedKeys(r.open) {
		if len(ref) < len(openRefs)+2*sha1.Size || !held[ref[:len(openRefs)+2*sha1.Size]] {
			fmt.Fprintf(&lines, "delete %s %s\n", ref, r.open[ref])
		}
	}
	if lines.Len() == 0 {
		return nil
	}
	_, err := s.c.runWith(ctx, local, nil, strings.NewReader(lines.String()), "update-ref", "--stdin")
	return err
}

// bringBack writes the files names again, whose blobs are given. agi never deletes a record, so one that is gone
// was removed by a slip, and with it the body it had. The bodies come back first: a missing body beside its
// record means that somebody deleted the body, so when agi is stopped in between, the record must still be gone.
func (s *Sync) bringBack(ctx context.Context, r refs, names []string, blobs map[string]string) error {
	order := slices.Clone(names)
	slices.SortStableFunc(order, func(a, b string) int {
		return cmp.Compare(kindOf(b), kindOf(a)) // bodyText is after recordFile
	})
	ids := make([]string, len(order))
	for i, name := range order {
		ids[i] = blobs[name]
		if open := r.open[openRef(name, ids[i])]; open != "" {
			ids[i] = open
		}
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
	s.saidBack(names)
	return nil
}

func (s *Sync) saidBack(names []string) {
	more := ""
	if n := len(names) - 1; n > 0 {
		more = fmt.Sprintf(" and %d more", n)
	}
	s.notes = appendNew(s.notes, fmt.Sprintf("plan repo %s: %s%s had been deleted on this machine; agi never deletes a record and brought it back. "+
		"To put a plan away, set its state to archived or cancelled", s.c.Key, plainPath(names[0]), more))
}

// settingsBack brings back plan-repo.json, without which the clone is no plan repo, when only the file is gone.
func (s *Sync) settingsBack(ctx context.Context) error {
	if _, there, err := s.c.readFile(SettingsFile); err != nil || there {
		return nil // usable says what is wrong with it
	}
	r, err := s.c.refs(ctx)
	if err != nil {
		return err
	}
	ids, err := s.c.blobIDs(ctx, r.local, []string{SettingsFile})
	if err != nil || ids[SettingsFile] == "" {
		return err
	}
	return s.bringBack(ctx, r, []string{SettingsFile}, ids)
}

// restore brings back the records, with their bodies, that commits made by hand on this machine deleted. It has
// to run before these commits are merged or made one for the push: a text that nobody else has yet is only in
// them. Like a merge it makes a commit and then the files, so a crash leaves nothing half done. again is true when
// it changed something.
func (s *Sync) restore(ctx context.Context, r refs) (again bool, err error) {
	c := s.c
	lost, err := s.lost(ctx, r)
	if err != nil || len(lost) == 0 {
		return false, err
	}
	shared := map[string]string{} // the versions that everybody has
	if r.remote != "" {
		if base, err := c.mergeBase(ctx, r.local, r.remote); err != nil {
			return false, err
		} else if shared, err = c.blobIDs(ctx, base, sortedKeys(lost)); err != nil {
			return false, err
		}
	}
	var commit, work strings.Builder
	for _, name := range sortedKeys(lost) {
		v := lost[name]
		if open := r.open[openRef(name, v.commit)]; open != "" {
			v.work = open
		}
		if v.work, err = s.withFile(ctx, name, shared[name], v.work); err != nil {
			return false, err
		}
		delete(s.held, name) // what is there is in v.work now
		commit.WriteString(indexLines(name, v.commit))
		if v.work != v.commit {
			work.WriteString(indexLines(name, v.work))
		}
	}
	tree, err := s.tree(ctx, r.local, commit.String())
	if err != nil {
		return false, err
	}
	// git drops a file from the index without a word when another one needs its name for a folder.
	changes, err := c.diff(ctx, r.local, tree)
	if err != nil {
		return false, err
	}
	for _, ch := range changes {
		if _, ok := lost[ch.name]; !ok {
			return false, &StopError{Key: c.Key, Path: ch.name, Problem: "has the place of a record that a commit on this machine deleted",
				Next: "Rename it in " + c.Root + " and run the command again"}
		}
	}
	to, err := c.commitTree(ctx, tree, fmt.Sprintf("agi: bring back %d %s", len(lost), plural(len(lost), "file")), r.local)
	if err != nil {
		return false, err
	}
	if err := c.checkOwnTree(ctx, to); err != nil {
		return false, err
	}
	files := to
	if work.Len() > 0 {
		if files, err = s.tree(ctx, to, work.String()); err != nil {
			return false, err
		}
	}
	if err := s.change(ctx, r, to, files); err != nil {
		return false, err
	}
	s.saidBack(sortedKeys(lost))
	return true, nil
}

// withFile merges the version id of the file name with the one that somebody has written in its place since, and
// writes the result there. It returns the blob of the result, which is id when there is no file.
func (s *Sync) withFile(ctx context.Context, name, shared, id string) (string, error) {
	c := s.c
	now, there, err := c.readFile(name)
	if err != nil && !errors.Is(err, errTooLarge) || !there || blobID(now) == id {
		return id, err
	}
	if kindOf(name) != bodyText || err != nil || notText(now) != "" {
		return "", &StopError{Key: c.Key, Path: name, Problem: "was deleted by a commit on this machine, and agi cannot merge what is in " + c.file(name) + " now with the version it brings back",
			Next: "Move that file out of the clone and run the command again"}
	}
	if hasOurMarkers(now) {
		return c.storeText(ctx, now) // both versions are in it already
	}
	ids := []string{id}
	if shared != "" {
		ids = append(ids, shared)
	}
	texts := make([][]byte, 2)
	if err := c.blobs(ctx, ids, func(i int, data []byte) error { texts[i] = data; return nil }); err != nil {
		return "", err
	}
	text, _, err := s.mergeText(ctx, now, texts[1], texts[0])
	if err != nil {
		return "", err
	}
	if !bytes.Equal(text, now) {
		if again, still, err := c.readFile(name); err != nil {
			return "", err
		} else if !still || !bytes.Equal(again, now) {
			return "", errMoved
		}
		if err := s.writeFile(name, text); err != nil {
			return "", err
		}
	}
	return c.storeText(ctx, text)
}

// lostFile are the blobs of a file that comes back: the one for the commit, and the one for the working tree,
// which differs when it holds a conflict.
type lostFile struct{ commit, work string }

// deletion is one version of a file that ended: the commit in deleted what its parent before still had.
type deletion struct{ in, before, blob string }

// lost finds the records that are gone although a commit of this machine that is not pushed had them, and the
// bodies that such a record had.
func (s *Sync) lost(ctx context.Context, r refs) (map[string]lostFile, error) {
	c := s.c
	if r.local == "" || r.local == r.remote {
		return nil, nil
	}
	list := []string{"rev-list", "--topo-order", "--parents", r.local}
	if r.remote != "" {
		list = append(list, "^"+r.remote)
	}
	out, err := c.Git(ctx, list...)
	if err != nil {
		return nil, err
	}
	parents := map[string][]string{}
	var steps [][2]string // every commit with each of its parents
	var in strings.Builder
	for _, line := range strings.Split(out, "\n") {
		commits := strings.Fields(line)
		for i, p := range commits {
			if i > 0 {
				parents[commits[0]] = append(parents[commits[0]], p)
				steps = append(steps, [2]string{commits[0], p})
				in.WriteString(commits[0] + " " + p + "\n")
			}
		}
	}
	if len(steps) == 0 {
		return nil, nil
	}
	// --always names also a commit that deleted nothing, so the answers can be counted.
	out, err = c.runWith(ctx, local, nil, strings.NewReader(in.String()), "diff-tree", "--stdin", "--always", "-r", "-z", "--raw", "--no-renames", "--no-abbrev", "--diff-filter=D")
	if err != nil {
		return nil, err
	}
	ended := map[string][]deletion{}
	step := -1
	parts := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	for i := 0; i < len(parts); i++ {
		if !strings.HasPrefix(parts[i], ":") {
			step++
			if step >= len(steps) || strings.TrimSpace(parts[i]) != steps[step][0] {
				return nil, fmt.Errorf("git diff-tree in the plan repo: cannot read %q", parts[i])
			}
			continue
		}
		meta := strings.Fields(parts[i])
		if i++; step < 0 || i >= len(parts) || len(meta) != 5 {
			return nil, errors.New("git diff-tree in the plan repo: cannot read its answer")
		}
		name := parts[i]
		if kind := kindOf(name); kind == recordFile || kind == bodyText || name == SettingsFile {
			ended[name] = append(ended[name], deletion{steps[step][0], steps[step][1], meta[2]})
		}
	}
	if step != len(steps)-1 {
		return nil, errors.New("git diff-tree in the plan repo: an answer is missing")
	}
	if len(ended) == 0 {
		return nil, nil
	}

	// A file that has another case now was renamed. The two could not be side by side on every disk.
	if out, err = c.Git(ctx, "ls-tree", "-r", "-z", "--name-only", r.local); err != nil {
		return nil, err
	}
	fold := cases.Fold()
	have := map[string]bool{}
	for _, name := range strings.Split(out, "\x00") {
		have[foldPath(fold, name)] = true
	}
	gone := func(name string) bool { return len(ended[name]) > 0 && !have[foldPath(fold, name)] }
	lost := map[string]lostFile{}
	for _, name := range sortedKeys(ended) {
		record, isBody := BodyRecord(strings.TrimPrefix(name, PlansDir+"/"))
		if !gone(name) || isBody && !gone(path.Join(PlansDir, record)) {
			continue // it is there, or somebody deleted the body and kept its record
		}
		v, err := s.lastVersion(ctx, name, ended[name], parents)
		if err != nil {
			return nil, err
		}
		lost[name] = v
	}
	return lost, nil
}

// lastVersion is what the file name held before it was deleted. Two branches that were merged by hand may each
// have had a version of their own; then it is the merge of them.
func (s *Sync) lastVersion(ctx context.Context, name string, ended []deletion, parents map[string][]string) (v lostFile, err error) {
	c := s.c
	contains := func(from, commit string) bool { // whether commit is from or one before it
		seen, next := map[string]bool{}, []string{from}
		for len(next) > 0 {
			at := next[len(next)-1]
			next = next[:len(next)-1]
			if at == commit {
				return true
			}
			if !seen[at] {
				seen[at] = true
				next = append(next, parents[at]...)
			}
		}
		return false
	}
	var last []deletion
	for _, d := range ended {
		// Not when the file was there again later, and nor twice.
		if !slices.ContainsFunc(ended, func(o deletion) bool { return contains(o.before, d.in) }) &&
			!slices.ContainsFunc(last, func(o deletion) bool { return o.blob == d.blob }) {
			last = append(last, d)
		}
	}
	base := ""
	if len(last) > 1 {
		commits := []string{"--octopus"}
		for _, d := range last {
			commits = append(commits, d.before)
		}
		from, err := c.mergeBase(ctx, commits...)
		if err != nil {
			return v, err
		}
		ids, err := c.blobIDs(ctx, from, []string{name})
		if err != nil {
			return v, err
		}
		base = ids[name]
		last = slices.DeleteFunc(last, func(d deletion) bool { return d.blob == base })
	}
	v = lostFile{last[0].blob, last[0].blob}
	for _, d := range last[1:] {
		ids := []string{v.work, d.blob}
		if base != "" {
			ids = append(ids, base)
		}
		texts := make([][]byte, 3)
		if err := c.blobs(ctx, ids, func(i int, data []byte) error { texts[i] = data; return nil }); err != nil {
			return v, err
		}
		conflict, data := true, []byte(nil)
		isText := kindOf(name) == bodyText
		if !isText || notText(texts[0]) == "" && notText(texts[1]) == "" {
			if data, conflict, err = s.mergeText(ctx, texts[0], texts[2], texts[1]); err != nil {
				return v, err
			}
		}
		if data == nil || !isText && (conflict || !json.Valid(data)) || len(data) > maxBody {
			return v, &StopError{Key: c.Key, Path: name, Problem: "was deleted by a commit on this machine and had two versions before, which agi cannot merge",
				Next: fmt.Sprintf("Bring back the right one with git -C %s checkout %.12s -- %s, or %.12s instead", c.Root, last[0].before, name, d.before)}
		}
		if v.work, err = c.storeText(ctx, data); err != nil {
			return v, err
		}
		if conflict || v.commit != v.work && hasOurMarkers(data) {
			v.commit = d.blob
		} else {
			v.commit = v.work
		}
	}
	return v, nil
}

// mergeBase is the newest commit that all commits come from, "" when there is none.
func (c *Clone) mergeBase(ctx context.Context, commits ...string) (string, error) {
	out, err := c.Git(ctx, append([]string{"merge-base"}, commits...)...)
	if exitCode(err) == 1 {
		return "", nil
	}
	return strings.TrimSpace(out), err
}

// staleOpenLocks are the lock files of the refs in openRefs.
func (c *Clone) staleOpenLocks() []string {
	files, _ := filepath.Glob(filepath.Join(c.Root, ".git", filepath.FromSlash(openRefs), "*.lock"))
	return files
}
