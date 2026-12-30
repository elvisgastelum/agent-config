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
	"strconv"
	"strings"

	"golang.org/x/text/cases"
)

// agi never deletes a record, but for the events that a snapshot folded (see foldedAway). Any other one that is gone
// was removed by a slip, with git or without, and with it the body it had. The rules for bringing them back, which hold for every state that a person can leave behind:
//
//  1. There is one way back. A deletion becomes a commit of this machine first, whoever made it, and so does a
//     text that was only staged. From then on everything that was there is in the commits that are not pushed.
//     restore looks nowhere else, and runs before these commits are merged or made one.
//  2. What comes back is the newest version that agi could have committed itself (see unfit), under a name that
//     agi finds and that the tree has room for. A newer version that is not fit stays deleted.
//  3. agi never commits or pushes a text with an open conflict. The commit gets the version that everybody has,
//     or none, and the file gets the conflict. Its marker lines alone say that it is one (see ourMarker).
//  4. No text goes away unnamed: a note names each deleted version that was not shared and does not come back,
//     also of a body or a page, whose deletion counts as meant. notesFile keeps the notes until they were
//     shown, so a crash does not lose them either. The same goes for commits that a person dropped.
//  5. A restore changes the clone through change, so the next command finishes one that was cut off.
//  6. It ends. What came back is in the commit, so the next sync finds nothing to bring back. Where a person must
//     help, doing what the message says is enough.

// restoreSubject begins the message of the commit of a restore.
const restoreSubject = "agi: bring back "

// openRefs hold the text of every conflict that nobody has settled yet, with both versions. The commit has only
// the one of the remote, so without them the other would be gone when somebody deletes the file.
const openRefs = "refs/agi/open/"

// openRef is the name of that ref for the file name, whose version in the commit is theirs.
func openRef(name, theirs string) string { return openPrefix(name) + orZero(theirs) }

func openPrefix(name string) string {
	h := sha1.Sum([]byte(name))
	return openRefs + hex.EncodeToString(h[:]) + "-"
}

// dropOpen forgets the texts of the conflicts that are over, and names one whose lines are gone when nobody chose so.
//
// It runs first before agi commits, on the files that are there: a text that git knows already did not settle the
// conflict, a git reset or checkout only took it away. A new text did, but only once it is committed: agi may refuse
// to share it, and then s.typed has its refs. Then, with last, once restore has brought back what is gone.
func (s *Sync) dropOpen(ctx context.Context, r refs, last bool) error {
	if !last {
		s.typed = map[string]string{}
	}
	if len(r.open) == 0 {
		return nil
	}
	c := s.c
	names := map[string]string{}
	for _, commit := range []string{r.local, r.remote, r.last} {
		if commit == "" {
			continue
		}
		files, err := c.list(ctx, commit)
		if err != nil {
			return err
		}
		for _, f := range files.files {
			names[openPrefix(f.name)] = f.name
		}
	}
	files, err := c.Git(ctx, "ls-files", "-z", "--cached", "--others")
	if err != nil {
		return err
	}
	for _, name := range strings.Split(files, "\x00") {
		names[openPrefix(name)] = name // perhaps no commit has it, because everything of it is in the conflict
	}
	kept := r.last == ""
	if !last && !kept && r.local != "" {
		var err error
		if kept, err = c.isAncestor(ctx, r.last, r.local); err != nil {
			return err
		}
	}
	texts := map[string]bool{} // of the conflicts that are there, perhaps under another name than before
	for name := range s.held {
		names[openPrefix(name)] = name
		if data, there, err := c.readFile(name); err == nil && there {
			texts[blobID(data)] = true
		}
	}
	var lines strings.Builder
	var notes []string
	for _, ref := range sortedKeys(r.open) {
		name := names[ref[:strings.LastIndex(ref, "-")+1]]
		var data []byte
		there := false
		if name != "" {
			var err error
			if data, there, err = c.readFile(name); err != nil && !errors.Is(err, errTooLarge) {
				return err
			} else if err != nil || hasMarkers(data) || there && blobID(data) == r.open[ref] {
				continue
			}
		}
		if !there && !last {
			continue
		}
		gone := !texts[r.open[ref]]
		if there {
			if err := c.blobs(ctx, []string{r.open[ref]}, func(_ int, text []byte) error { gone = gone && moreLines(text, data); return nil }); err != nil {
				return err
			}
		}
		if there && gone && !last && kept { // else the commit with the conflict is gone too, whatever came after that
			var err error
			if gone, err = s.wasCommitted(ctx, r, name, data); err != nil {
				return err
			}
		}
		remove := fmt.Sprintf("delete %s %s\n", ref, r.open[ref])
		if there && last && s.typed[name] != "" {
			continue
		}
		if gone {
			notes = append(notes, s.goneConflict(name, r.open[ref]))
		} else if there && !last {
			ids, err := c.blobIDs(ctx, r.local, []string{name})
			if err != nil {
				return err
			}
			if ids[name] != blobID(data) {
				s.typed[name] += remove
				continue
			}
		}
		lines.WriteString(remove)
	}
	if lines.Len() == 0 {
		return nil
	}
	if err := s.keep(notes); err != nil {
		return err
	}
	_, err = c.runWith(ctx, local, nil, strings.NewReader(lines.String()), "update-ref", "--stdin")
	return err
}

// wasCommitted reports whether the file name had the text data in a commit that agi has seen or that git fetched.
func (s *Sync) wasCommitted(ctx context.Context, r refs, name string, data []byte) (bool, error) {
	id, err := s.c.storeText(ctx, data) // git log refuses to look for what it does not have
	if err != nil {
		return false, err
	}
	return s.inCommits(ctx, []string{r.remote, r.last, r.fetched}, name, id) // the last, because a person may have merged it
}

// inCommits reports whether the file name had the blob id in one of the commits or before it.
func (s *Sync) inCommits(ctx context.Context, commits []string, name, id string) (bool, error) {
	args := []string{"log", "-1", "--root", "-m", "--full-history", "--format=%H", "--find-object=" + id}
	commits = slices.DeleteFunc(commits, func(commit string) bool { return commit == "" })
	if len(commits) == 0 {
		return false, nil // git log would take HEAD
	}
	args = append(args, commits...)
	out, err := s.c.Git(ctx, append(args, "--", ":(literal)"+name)...)
	return out != "", err
}

// nameStages names the texts that only git has, of files that have a conflict of git, as after git stash pop, and
// that are gone. The commit ends that conflict.
func (s *Sync) nameStages(ctx context.Context, r refs, gone []string) error {
	if len(gone) == 0 {
		return nil
	}
	out, err := s.c.Git(ctx, "ls-files", "-u", "-z")
	if err != nil {
		return err
	}
	var notes []string
	for _, entry := range strings.Split(out, "\x00") {
		meta, name, _ := strings.Cut(entry, "\t")
		f := strings.Fields(meta)
		if len(f) != 3 || f[2] == "1" || f[0] == "160000" || !slices.Contains(gone, name) {
			continue
		}
		if known, err := s.inCommits(ctx, []string{r.local, r.remote, r.last}, name, f[1]); err != nil {
			return err
		} else if !known {
			notes = append(notes, fmt.Sprintf("%s had a conflict of git and is gone, and one of the texts was never shared. git -C %s cat-file -p %s shows it", plainPath(name), s.c.Root, f[1]))
		}
	}
	return s.keep(notes)
}

func (s *Sync) goneConflict(name, text string) string {
	return fmt.Sprintf("%s had a conflict, and the text of this machine was never shared and is not in it now. git -C %s cat-file -p %s shows both versions",
		cmp.Or(plainPath(name), "a file that is gone"), s.c.Root, text)
}

// replaceOpen returns the lines for git update-ref that make a ref for the conflict text of the file name, whose
// version in the commit is theirs. It takes the place of an earlier conflict, whose lines are named if they are
// gone: a restore can bring back another conflict than the one that somebody deleted.
func (s *Sync) replaceOpen(ctx context.Context, r refs, name, theirs, text string) (lines string, err error) {
	ref := openRef(name, theirs)
	for _, old := range sortedKeys(r.open) {
		if !strings.HasPrefix(old, openPrefix(name)) {
			continue
		}
		if r.open[old] != text {
			var texts [2][]byte
			if err := s.c.blobs(ctx, []string{r.open[old], text}, func(i int, data []byte) error { texts[i] = bytes.Clone(data); return nil }); err != nil {
				return "", err
			}
			if moreLines(texts[0], texts[1]) {
				if err := s.keep([]string{s.goneConflict(name, r.open[old])}); err != nil {
					return "", err
				}
			}
		}
		if old != ref {
			lines += fmt.Sprintf("delete %s %s\n", old, r.open[old])
		}
	}
	return lines + fmt.Sprintf("update %s %s\n", ref, text), nil
}

// moreLines reports whether text has a line that none of the others has. Empty lines and markers do not count.
func moreLines(text []byte, others ...[]byte) bool {
	known := map[string]bool{"": true, "=======": true}
	for _, other := range others {
		for line := range bytes.Lines(other) {
			known[string(bytes.TrimSpace(line))] = true
		}
	}
	for line := range bytes.Lines(text) {
		if line := bytes.TrimSpace(line); !known[string(line)] && !ourMarker.Match(line) {
			return true
		}
	}
	return false
}

// commitGone commits that the files names are gone, see rule 1. The commit before it keeps what git had staged of
// them. Neither ever leaves this machine: toPush makes one commit without them.
func (s *Sync) commitGone(ctx context.Context, r refs, names []string, committed map[string]string) error {
	c := s.c
	out, err := c.Git(ctx, "ls-files", "-s", "-z")
	if err != nil {
		return err
	}
	steps, _, err := c.touches(ctx, r)
	if err != nil {
		return err
	}
	known := map[string]bool{} // by name and blob
	for _, st := range steps {
		known[st.name+"\x00"+st.blob] = true
	}
	var staged, gone strings.Builder
	for _, name := range names {
		gone.WriteString(indexLines(name, ""))
	}
	for _, entry := range strings.Split(out, "\x00") {
		meta, name, _ := strings.Cut(entry, "\t")
		if f := strings.Fields(meta); len(f) == 3 && f[2] == "0" && f[0] != "160000" && f[1] != committed[name] && slices.Contains(names, name) {
			if !known[name+"\x00"+f[1]] { // else the index is only behind, as when agi was killed after a commit
				fmt.Fprintf(&staged, "%s %s\t%s\x00", f[0], f[1], name)
			}
		}
	}
	from := r.local
	for _, step := range []struct{ message, lines string }{
		{"agi: what was staged of files that are gone", staged.String()},
		{"agi: files that are gone on this machine", gone.String()},
	} {
		if step.lines == "" {
			continue
		}
		tree, err := s.tree(ctx, from, step.lines)
		if err != nil {
			return err
		}
		if from, err = c.commitTree(ctx, tree, step.message, from); err != nil {
			return err
		}
	}
	if err := s.moveBranch(ctx, r, from, "commit"); err != nil {
		return err
	}
	if err := at("gone", ""); err != nil {
		return err
	}
	_, err = c.runWith(ctx, local, nil, strings.NewReader(gone.String()), "update-index", "-z", "--index-info")
	return err
}

// unfit says why agi does not commit data as the file name, "" when it does.
func (s *Sync) unfit(name string, data []byte) string {
	switch kind := kindOf(name); {
	case len(data) > maxFileSize:
		return fmt.Sprintf("is larger than %d MiB", maxFileSize>>20)
	case name == SettingsFile && s.checkSettings(data) != nil:
		return "is not a settings file that this agi can use"
	case kind == recordFile && !json.Valid(data):
		return "is not valid JSON"
	case kind == bodyText:
		return notText(data)
	}
	return ""
}

// old is what the file name held until the commit in changed or deleted it; before is the parent of in.
type old struct{ name, in, before, mode, blob string }

// past is what the commits of this machine that are not pushed did to the files. A key is a folded path, because
// two names that differ only in case cannot be side by side on every disk.
type past struct {
	r        refs
	fold     cases.Caser
	parents  map[string][]string
	versions map[string][]old  // the versions of each file that is gone
	shared   map[string]string // the blobs of these files that everybody has
	have     map[string]string // the names of all files in r.local
	dirs     map[string]string // and of their folders too
	blobs    map[string]bool   // the blobs in r.local
	all      []listed          // the files in r.local

	deleted []old               // every version that a commit deleted
	added   map[string][]string // by blob, the commits that added a file with it
	used    map[string]bool     // the blobs that are in a file that comes back, or in a note
	notes   []string
	done    []string // the commits of earlier restores, see settled
}

func (p *past) key(name string) string { return foldPath(p.fold, name) }

// restore brings back what is gone, by the rules above. again is true when it changed something.
func (s *Sync) restore(ctx context.Context, r refs) (again bool, err error) {
	c := s.c
	p, err := s.past(ctx, r)
	if err != nil || p == nil {
		return false, err
	}
	p.used[""] = true
	back := map[string]bool{} // by key
	var names []string
	var commit, work strings.Builder
	bring := func(name string) error {
		key := p.key(name)
		v, err := s.last(ctx, p, name)
		if err != nil {
			return err
		}
		text := v.blob
		if open := r.open[openRef(name, v.blob)]; open != "" {
			text = open
		} else if open := r.open[openRef(v.name, v.blob)]; open != "" {
			text = open
		}
		if text == "" {
			return nil
		}
		p.used[text] = true
		name = p.place(name)
		if text, err = s.withFile(ctx, p, name, p.shared[key], text); err != nil {
			return err
		}
		inCommit := text
		if text != p.shared[key] && kindOf(name) == bodyText {
			if err := c.blobs(ctx, []string{text}, func(_ int, data []byte) error {
				if hasMarkers(data) {
					inCommit = p.shared[key]
				}
				return nil
			}); err != nil {
				return err
			}
		}
		if inCommit != "" {
			commit.WriteString(indexLines(name, inCommit))
		}
		if inCommit != text {
			work.WriteString(indexLines(name, text))
		}
		back[key] = true
		names = append(names, name)
		delete(s.held, name) // what is there is in text now
		return nil
	}
	// A commit may also have changed the case of a name that agi knows, which hides the file on most machines.
	taken := map[string]bool{}
	for _, f := range p.all {
		taken[f.name] = true
	}
	for _, f := range p.all { // not by key, because one commit may have a file in both spellings
		if name := knownName(f.name); name != f.name && !f.link && !taken[name] {
			if large, err := c.tooLarge(ctx, f.blob); err != nil {
				return false, err
			} else if large {
				continue // checkOwnTree refuses it
			}
			taken[name] = true
			commit.WriteString(indexLines(f.name, "") + indexLines(name, f.blob))
			for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
				p.dirs[p.key(dir)] = dir
			}
			back[p.key(name)] = true
			names = append(names, name)
		}
	}
	if n := len(names); n > 0 {
		p.note("%s has a name in which a commit on this machine changed the case, and agi does not find it so; it has its old name again%s", plainPath(names[0]), more(n))
	}
	renamed := len(names)
	for _, key := range sortedKeys(p.versions) {
		name := p.record(key)
		if name == "" {
			continue
		}
		body := bodyOf(name)
		if p.have[key] == "" {
			if err := bring(name); err != nil {
				return false, err
			}
		} else if !p.wentWith(p.key(body), key) {
			continue
		}
		if (back[key] || p.have[key] != "") && body != "" && p.have[p.key(body)] == "" {
			if err := bring(body); err != nil {
				return false, err
			}
		}
	}
	if err := s.nameLeft(ctx, p); err != nil {
		return false, err
	}
	notes := s.said(p)
	if n := len(names) - renamed; n > 0 {
		notes = append([]string{fmt.Sprintf("%s%s had been deleted on this machine, and agi brought it back. %s",
			plainPath(names[renamed]), more(n), insteadOf(names[renamed:]))}, notes...)
	}
	if err := s.keep(notes); err != nil {
		return false, err
	}
	if len(names) == 0 {
		return false, nil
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
		if !back[p.key(ch.name)] {
			return false, &StopError{Key: c.Key, Path: ch.name, Problem: "has the place of a record that is gone, which agi brings back",
				Next: "Remove or rename it in " + c.Root + ", commit that there with git, and run the command again"}
		}
	}
	to, err := c.commitTree(ctx, tree, fmt.Sprintf("%s%d %s", restoreSubject, len(names), plural(len(names), "file")), r.local)
	if err != nil {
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
	return true, nil
}

// oldAndNew is one file that a commit changed: the version before, and the blob after, "" where there is none.
type oldAndNew struct {
	old
	to string
}

// touches are the changes in the commits that are not pushed, the newest first, against each parent.
func (c *Clone) touches(ctx context.Context, r refs) (touched []oldAndNew, parents map[string][]string, err error) {
	parents = map[string][]string{}
	if r.local == "" || r.local == r.remote {
		return nil, parents, nil
	}
	if behind, _ := c.facts.ancestor(r.local, r.remote); behind {
		return nil, parents, nil
	}
	out := r.local + " " + r.remote
	if !c.facts.only(r.local, r.remote) {
		list := []string{"rev-list", "--topo-order", "--parents", r.local}
		if r.remote != "" {
			list = append(list, "^"+r.remote)
		}
		if out, err = c.Git(ctx, list...); err != nil {
			return nil, nil, err
		}
	}
	var pairs [][2]string // every commit with each of its parents
	var in strings.Builder
	for _, line := range strings.Split(out, "\n") {
		commits := strings.Fields(line)
		for i, parent := range commits {
			if i > 0 {
				parents[commits[0]] = append(parents[commits[0]], parent)
				pairs = append(pairs, [2]string{commits[0], parent})
				in.WriteString(commits[0] + " " + parent + "\n")
			}
		}
	}
	if len(pairs) == 0 {
		return nil, parents, nil
	}
	// --always names also a commit that changed nothing, so the answers can be counted.
	if out, err = c.runWith(ctx, local, nil, strings.NewReader(in.String()), "diff-tree", "--stdin", "--always", "-r", "-z", "--raw", "--no-renames", "--no-abbrev"); err != nil {
		return nil, nil, err
	}
	at := -1
	parts := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	for i := 0; i < len(parts); i++ {
		if !strings.HasPrefix(parts[i], ":") {
			if at++; at >= len(pairs) || strings.TrimSpace(parts[i]) != pairs[at][0] {
				return nil, nil, fmt.Errorf("git diff-tree in the plan repo: cannot read %q", parts[i])
			}
			continue
		}
		meta := strings.Fields(parts[i][1:])
		if i++; at < 0 || i >= len(parts) || len(meta) != 5 {
			return nil, nil, errors.New("git diff-tree in the plan repo: cannot read its answer")
		}
		blob := func(id string) string {
			if id == zeroID {
				return ""
			}
			return id
		}
		touched = append(touched, oldAndNew{old{parts[i], pairs[at][0], pairs[at][1], meta[0], blob(meta[2])}, blob(meta[3])})
	}
	if at != len(pairs)-1 {
		return nil, nil, errors.New("git diff-tree in the plan repo: an answer is missing")
	}
	return touched, parents, nil
}

// past reads the commits that are not pushed. It is nil when they deleted nothing.
func (s *Sync) past(ctx context.Context, r refs) (*past, error) {
	c := s.c
	if r.local == "" || r.local == r.remote || c.facts.deletedNothing(r.local, r.remote) {
		return nil, nil
	}
	steps, parents, err := c.touches(ctx, r)
	if err != nil {
		return nil, err
	}
	p := &past{r: r, fold: cases.Fold(), parents: parents, versions: map[string][]old{}, shared: map[string]string{},
		have: map[string]string{}, blobs: map[string]bool{},
		added: map[string][]string{}, used: map[string]bool{}}
	gone := map[string]bool{}
	for _, st := range steps {
		if st.blob == "" {
			p.added[st.to] = append(p.added[st.to], st.in)
		} else if st.mode != "160000" {
			key := p.key(st.name)
			p.versions[key] = append(p.versions[key], st.old)
			if st.to == "" {
				if folded, err := s.foldedAway(ctx, r.local, st.name, st.blob); err != nil {
					return nil, err
				} else if folded {
					continue
				}
				gone[key] = true
				p.deleted = append(p.deleted, st.old)
			}
		}
	}
	if len(p.deleted) == 0 {
		c.facts.setDeletedNothing(r.local, r.remote)
		return nil, nil
	}
	list := []string{"rev-list", "--grep=^" + restoreSubject, r.local}
	if r.remote != "" {
		list = append(list, "^"+r.remote)
	}
	out, err := c.Git(ctx, list...)
	if err != nil {
		return nil, err
	}
	// Nor was it this machine when a person merged a commit of the remote that agi has not fetched yet.
	p.done = append(strings.Fields(out), r.fetched)
	have, err := c.list(ctx, r.local)
	if err != nil {
		return nil, err
	}
	p.all, p.dirs = have.all, have.names
	for key, f := range have.files {
		p.have[key], p.blobs[f.blob] = f.name, true
	}
	var names []string
	for key, versions := range p.versions {
		if !gone[key] {
			delete(p.versions, key)
			continue
		}
		for _, v := range versions {
			names = append(names, v.name)
		}
	}
	if r.remote == "" {
		return p, nil
	}
	base, err := c.mergeBase(ctx, r.local, r.remote)
	if err != nil {
		return nil, err
	}
	ids, err := c.blobIDs(ctx, base, names)
	for name, id := range ids {
		p.shared[p.key(name)] = id
	}
	return p, err
}

// record is the name of the record that the file key was, or of the settings file, in its newest spelling; ""
// when it was neither.
func (p *past) record(key string) string {
	for _, v := range p.versions[key] { // the newest is first
		if name := knownName(v.name); name == SettingsFile || kindOf(name) == recordFile {
			return name
		}
	}
	return ""
}

func more(n int) string {
	if n > 1 {
		return fmt.Sprintf(" and %d more", n-1)
	}
	return ""
}

// recordOf is the record of a body, "" for another file.
func recordOf(body string) string {
	if of, ok := BodyRecord(strings.TrimPrefix(body, PlansDir+"/")); ok {
		return PlansDir + "/" + of
	}
	return ""
}

// bodyOf is the body that a record can have, "" for one without.
func bodyOf(record string) string {
	body := strings.TrimSuffix(record, ".json") + ".md"
	if recordOf(body) == record {
		return body
	}
	return ""
}

// place is name in the folders as they are spelled now.
func (p *past) place(name string) string {
	placed := path.Base(name)
	for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
		key := p.key(dir)
		if p.dirs[key] == "" {
			p.dirs[key] = dir
		}
		placed = path.Base(p.dirs[key]) + "/" + placed
	}
	return placed
}

// settled reports whether an earlier restore, which v was deleted before, has brought it back or named it.
func (p *past) settled(v old) bool {
	return slices.ContainsFunc(p.done, func(commit string) bool { return p.contains(commit, v.in) })
}

// wentWith reports whether the body went away in one commit with its record. Then nobody deleted the body as such,
// also when the record is there again, as when a person commits while a restore is only half done.
func (p *past) wentWith(body, record string) bool {
	return slices.ContainsFunc(p.newest(p.versions[body]), func(b old) bool {
		return !p.settled(b) && slices.ContainsFunc(p.deleted, func(o old) bool { return o.in == b.in && p.key(o.name) == record })
	})
}

// contains reports whether commit is from or, as far as the commits that are not pushed go, one before it.
func (p *past) contains(from, commit string) bool {
	seen, next := map[string]bool{}, []string{from}
	for len(next) > 0 {
		at := next[len(next)-1]
		next = next[:len(next)-1]
		if at == commit {
			return true
		}
		if !seen[at] {
			seen[at] = true
			next = append(next, p.parents[at]...)
		}
	}
	return false
}

// newest are the different versions that no later one replaced. There can be several after a merge by hand.
func (p *past) newest(versions []old) (last []old) {
	for _, v := range versions {
		if !slices.ContainsFunc(versions, func(o old) bool { return p.contains(o.before, v.in) }) &&
			!slices.ContainsFunc(last, func(o old) bool { return o.blob == v.blob }) {
			last = append(last, v)
		}
	}
	return last
}

// last is the newest fit version of the file name, without a blob when there is none. Of several it is the
// merge, which can have a conflict.
func (s *Sync) last(ctx context.Context, p *past, name string) (v old, err error) {
	c, key := s.c, p.key(name)
	versions := slices.Clone(p.versions[key])
	var last []old
	for {
		last = p.newest(versions)
		bad := map[string]bool{}
		for _, v := range last {
			why, err := s.unfitVersion(ctx, name, v, p.shared[key])
			if err != nil {
				return v, err
			}
			if why != "" {
				bad[v.blob+v.mode] = true
				s.leave(p, v, why)
			}
		}
		if len(bad) == 0 {
			break
		}
		versions = slices.DeleteFunc(versions, func(v old) bool { return bad[v.blob+v.mode] })
	}
	if len(last) == 0 {
		return old{}, nil
	}
	base := ""
	if len(last) > 1 {
		commits := []string{"--octopus"}
		for _, v := range last {
			commits = append(commits, v.before)
		}
		from, err := c.mergeBase(ctx, commits...)
		if err != nil {
			return v, err
		}
		ids, err := c.blobIDs(ctx, from, []string{last[0].name})
		if err != nil {
			return v, err
		}
		base = ids[last[0].name]
		last = slices.DeleteFunc(last, func(v old) bool { return v.blob == base })
	}
	for _, v := range last {
		p.used[v.blob] = true
	}
	v = last[0]
	for _, o := range last[1:] {
		text, err := s.mergeBlobs(ctx, v.blob, base, o.blob)
		if err != nil {
			return v, err
		}
		if why := s.unfit(name, text); why != "" || kindOf(name) != bodyText && hasMarkers(text) {
			return v, &StopError{Key: c.Key, Path: v.name, Problem: "is gone on this machine and had two versions before, which agi cannot merge",
				Next: fmt.Sprintf("Bring back the right one with git -C %s checkout %.12s -- %s, or %.12s instead, and run the command again", c.Root, last[0].before, v.name, o.before)}
		}
		if v.blob, err = c.storeText(ctx, text); err != nil {
			return v, err
		}
	}
	return v, nil
}

// unfitVersion is unfit for a version that a commit has. What everybody has is fit: it changes nothing.
func (s *Sync) unfitVersion(ctx context.Context, name string, v old, shared string) (string, error) {
	if v.mode != "100644" && v.mode != "100755" {
		return "is a link", nil
	}
	if v.blob == shared {
		return "", nil
	}
	if large, err := s.c.tooLarge(ctx, v.blob); err != nil || large {
		return fmt.Sprintf("is larger than %d MiB", maxFileSize>>20), err
	}
	why := ""
	var text []byte
	err := s.c.blobs(ctx, []string{v.blob}, func(_ int, data []byte) error {
		if why = s.unfit(name, data); why == "" && isSnapshot(name) {
			text = data
		}
		return nil
	})
	if err != nil || text == nil {
		return why, err
	}
	return s.unfitSnapshot(ctx, shared, text)
}

// tooLarge reports whether blobs refuses to read the blob id.
func (c *Clone) tooLarge(ctx context.Context, id string) (bool, error) {
	out, err := c.Git(ctx, "cat-file", "-s", id)
	if err != nil {
		return false, err
	}
	size, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	return size > maxFileSize, err
}

// mergeBlobs merges two versions of a text. "" is the empty text.
func (s *Sync) mergeBlobs(ctx context.Context, ours, base, theirs string) ([]byte, error) {
	texts := map[string][]byte{}
	var ids []string
	for _, id := range []string{ours, base, theirs} {
		if id != "" {
			ids = append(ids, id)
		}
	}
	if err := s.c.blobs(ctx, ids, func(i int, data []byte) error { texts[ids[i]] = data; return nil }); err != nil {
		return nil, err
	}
	text, _, err := s.mergeText(ctx, texts[ours], texts[base], texts[theirs])
	return text, err
}

// withFile merges the version id of the file name with the one that somebody has written in its place since, and
// writes the result there. It returns the blob of the result, which is id when there is no file.
func (s *Sync) withFile(ctx context.Context, p *past, name, shared, id string) (string, error) {
	c := s.c
	now, there, err := c.readFile(name)
	if err != nil && !errors.Is(err, errTooLarge) || !there || blobID(now) == id {
		return id, err
	}
	blocked := &StopError{Key: c.Key, Path: name, Problem: "is gone in a commit on this machine, and agi cannot merge what is in " + c.file(name) + " now with the version it brings back",
		Next: "Move that file out of the clone and run the command again"}
	if kindOf(name) != bodyText || err != nil || notText(now) != "" {
		return "", blocked
	}
	mine, err := c.storeText(ctx, now)
	if err != nil {
		return "", err
	}
	if hasMarkers(now) { // it is an open conflict already
		if id != shared {
			p.note("%s has a conflict to settle, and there is one more version of it, which git -C %s cat-file -p %s shows", plainPath(name), c.Root, id)
		}
		return mine, nil
	}
	text, err := s.mergeBlobs(ctx, mine, shared, id)
	if err != nil {
		return "", err
	}
	if s.unfit(name, text) != "" {
		return "", blocked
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

// nameLeft names the texts that a commit deleted and that are nowhere else now, see rule 4.
func (s *Sync) nameLeft(ctx context.Context, p *past) error {
	for _, v := range p.deleted {
		if p.settled(v) || s.held[v.name].conflict {
			continue
		}
		again := slices.ContainsFunc(p.added[v.blob], func(commit string) bool { return !p.contains(v.before, commit) })
		if again || p.used[v.blob] || p.blobs[v.blob] || v.blob == p.shared[p.key(v.name)] {
			continue
		}
		if was, err := s.wasShared(ctx, p, v); err != nil {
			return err
		} else if !was {
			s.leave(p, v, "was never shared")
		}
	}
	return nil
}

// wasShared reports whether the remote had v before somebody else deleted it there. A merge by hand brings such a
// deletion to this machine.
func (s *Sync) wasShared(ctx context.Context, p *past, v old) (bool, error) {
	if p.r.remote == "" {
		return false, nil
	}
	base, err := s.c.mergeBase(ctx, v.before, p.r.remote)
	if err != nil || base == "" {
		return false, err
	}
	out, err := s.c.Git(ctx, "ls-tree", "-z", base, "--", ":(literal)"+v.name)
	return strings.Contains(out, " "+v.blob+"\t"), err
}

// leave names a version that stays deleted.
func (s *Sync) leave(p *past, v old, why string) {
	p.used[v.blob] = true
	p.note("%s was deleted on this machine, and its version in commit %.12s %s, so it stays deleted. git -C %s show %.12s:%s still shows it",
		plainPath(v.name), v.before, why, s.c.Root, v.before, plainPath(v.name))
}

func (p *past) note(format string, args ...any) {
	p.notes = append(p.notes, fmt.Sprintf(format, args...))
}

// said are the notes of p, not more than fit into a message.
func (s *Sync) said(p *past) []string {
	notes := p.notes
	if n := len(notes) - 2*notesShown; n > 0 {
		notes = append(slices.Clone(notes[:2*notesShown]), fmt.Sprintf("%d more texts were deleted and are only in the commits up to %.12s, which git -C %s log -p %.12s shows", n, p.r.local, s.c.Root, p.r.local))
	}
	return notes
}

func hasMarkers(text []byte) bool { return HasConflictMarkers(string(text)) }

// nameDropped names the texts of commits that agi used and that the branch no longer has, as after a git reset or
// commit --amend. They do not come back: that is how a person undoes a commit that agi refused.
//
// Of a text that is still in its file s.onDisk has the note. It is not shown when agi commits the file, but until
// then lastRef stays: a step may refuse the commit.
func (s *Sync) nameDropped(ctx context.Context, r refs) error {
	c := s.c
	s.onDisk = map[string][]string{}
	if r.last == r.local {
		return nil
	}
	if r.last != "" {
		kept := false
		if r.local != "" {
			var err error
			if kept, err = c.isAncestor(ctx, r.last, r.local); err != nil {
				return err
			}
		}
		if !kept {
			if err := s.dropped(ctx, r); err != nil {
				return err
			}
		}
	}
	if len(s.onDisk) > 0 {
		return nil
	}
	if r.local == "" {
		_, err := c.Git(ctx, "update-ref", "-d", lastRef)
		return err
	}
	_, err := c.Git(ctx, "update-ref", lastRef, r.local)
	return err
}

func (s *Sync) dropped(ctx context.Context, r refs) error {
	c := s.c
	// What is new in r.last: since the newest commit that is still used.
	commits := []string{r.last}
	for _, commit := range []string{r.local, r.remote} {
		if commit != "" {
			commits = append(commits, commit)
		}
	}
	base := ""
	if len(commits) > 1 {
		var err error
		if base, err = c.mergeBase(ctx, commits...); err != nil {
			return err
		}
	}
	if base != "" {
		commits = append(commits, base)
	}
	changes, err := c.diff(ctx, base, r.last)
	if err != nil {
		return err
	}
	var lists []listing
	for _, commit := range commits {
		l, err := c.list(ctx, commit)
		if err != nil {
			return err
		}
		lists = append(lists, l)
	}
	was, used := lists[0], lists[1:]
	have := map[string]bool{"": true}
	for _, l := range used {
		for _, f := range l.files {
			have[f.blob] = true
		}
	}
	p := &past{r: refs{local: r.last}}
	// look names the version blob of the file name, which commit has, when some line of it is nowhere else.
	look := func(name, blob, commit string) error {
		if have[blob] {
			return nil
		}
		have[blob] = true // once is enough
		onDisk := false
		large, err := c.tooLarge(ctx, blob)
		if err != nil {
			return err
		}
		if !large {
			var known [][]byte // where a line may be still
			ids := []string{blob}
			for _, l := range used {
				if f := l.files[l.key(name)]; f.blob != "" && !f.link {
					if large, err := c.tooLarge(ctx, f.blob); err != nil {
						return err
					} else if !large {
						ids = append(ids, f.blob)
					}
				}
			}
			var text []byte
			if err := c.blobs(ctx, ids, func(i int, data []byte) error {
				if i == 0 {
					text = bytes.Clone(data)
				} else {
					known = append(known, bytes.Clone(data))
				}
				return nil
			}); err != nil {
				return err
			}
			if !moreLines(text, known...) {
				return nil
			}
			if data, _, err := c.readFile(name); err == nil && !moreLines(text, append(known, data)...) {
				keeps, open, err := s.keepsFile(ctx, r, name, r.local == "" || used[0].files[used[0].key(name)].name == "")
				if err != nil || open {
					return err
				}
				onDisk = keeps
			}
		}
		note := fmt.Sprintf("%s has a text that was never shared, in commit %.12s, which this machine no longer uses. git -C %s show %.12s:%s shows it",
			plainPath(name), commit, c.Root, commit, plainPath(name))
		if onDisk {
			s.onDisk[name] = append(s.onDisk[name], note)
		} else {
			p.note("%s", note)
		}
		return nil
	}
	for _, ch := range changes {
		if !was.files[was.key(ch.name)].link {
			if err := look(ch.name, ch.to, r.last); err != nil {
				return err
			}
		}
	}
	// What these commits had deleted, when agi was killed before it could bring it back or name it.
	before, err := s.past(ctx, refs{local: r.last, remote: base})
	if err != nil {
		return err
	}
	if before != nil {
		for _, v := range before.deleted {
			if strings.HasPrefix(v.mode, "100") && !before.settled(v) {
				if err := look(v.name, v.blob, v.before); err != nil {
					return err
				}
			}
		}
	}
	return s.keep(s.said(p))
}

// keepsFile reports whether agi is going to commit what the file name holds now, and whether it knows it as an open
// conflict. When neither, the text is gone once somebody deletes the file. fresh means that the branch does not
// have the file.
func (s *Sync) keepsFile(ctx context.Context, r refs, name string, fresh bool) (keeps, open bool, err error) {
	staged, err := s.c.Git(ctx, "ls-files", "-s", "--", ":(literal)"+name)
	if err != nil {
		return false, false, err
	}
	_, held, err := s.load(ctx, r, name, staged == "", fresh, strings.Contains(staged, "\n") && !strings.Contains(staged, " 0\t"))
	if held == nil || held.lost || err != nil {
		return err == nil, false, err
	}
	for ref := range r.open {
		open = open || held.conflict && strings.HasPrefix(ref, openPrefix(name))
	}
	return false, open, nil
}

// keepOnDisk shows the notes of nameDropped after all, because lastRef leaves the commits with these texts.
func (s *Sync) keepOnDisk() error {
	var notes []string
	for _, name := range sortedKeys(s.onDisk) {
		notes = append(notes, s.onDisk[name]...)
	}
	return s.keep(notes)
}

// keep adds notes, and writes all of them down until Notes shows them.
func (s *Sync) keep(notes []string) error {
	if len(notes) == 0 {
		return nil
	}
	for _, note := range notes {
		s.note(note)
	}
	return writeWhole(filepath.Join(s.c.Home, notesFile), []byte(strings.Join(s.notes, "\n")))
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
