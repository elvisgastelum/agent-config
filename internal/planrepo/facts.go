package planrepo

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Every agi command in a connected repo pays for the git processes of its sync, on Windows about 0.1 seconds each.
// This file saves those whose answer agi can read itself or has already: the refs of the clone, and what one sync
// found out about commits, which never change.

// facts is what one Sync knows about commits. A nil *facts knows nothing.
type facts struct {
	mu       sync.Mutex
	before   map[[2]string]bool // by an older and a newer commit: isAncestor
	checked  map[string]bool    // the commits that checkTree let pass
	parent   map[string]string  // the parent of a commit that agi made itself with only this one
	undelete map[[2]string]bool // by the newest and the oldest commit: the commits between them deleted nothing
}

func newFacts() *facts {
	return &facts{before: map[[2]string]bool{}, checked: map[string]bool{}, parent: map[string]string{}, undelete: map[[2]string]bool{}}
}

func (f *facts) ancestor(old, new string) (is, known bool) {
	if f == nil {
		return false, false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if is, known = f.before[[2]string{old, new}]; known {
		return is, true
	}
	if old != new && f.before[[2]string{new, old}] {
		return false, true
	}
	return false, false
}

func (f *facts) setAncestor(old, new string, is bool) {
	if f != nil {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.before[[2]string{old, new}] = is
	}
}

func (f *facts) passed(commit string) bool {
	if f == nil {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.checked[commit]
}

func (f *facts) setPassed(commit string) {
	if f != nil {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.checked[commit] = true
	}
}

// child notes that agi made commit on top of parent alone.
func (f *facts) child(commit, parent string) {
	if f != nil {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.parent[commit] = parent
		f.before[[2]string{parent, commit}] = true
	}
}

// only reports whether agi made commit on top of parent alone, so that it is all there is between them.
func (f *facts) only(commit, parent string) bool {
	if f == nil || parent == "" {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.parent[commit] == parent
}

func (f *facts) deletedNothing(to, from string) bool {
	if f == nil {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.undelete[[2]string{to, from}]
}

func (f *facts) setDeletedNothing(to, from string) {
	if f != nil {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.undelete[[2]string{to, from}] = true
	}
}

var (
	refValue   = regexp.MustCompile(`^[0-9a-f]{40}\n$`)
	packedLine = regexp.MustCompile(`^([0-9a-f]{40}) (refs/\S+)$`)
)

// readRefs reads the refs of the clone from their files, in the way git does: a loose file wins over packed-refs,
// and is read before it, because git pack-refs writes the one before it removes the other. ok is false for
// anything out of the ordinary, which only git can judge. The config of the clone allows no other format of refs,
// see origin.
func (c *Clone) readRefs() (all map[string]string, ok bool) {
	git := filepath.Join(c.Root, ".git")
	all = map[string]string{}
	err := filepath.WalkDir(filepath.Join(git, "refs"), func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(git, file)
		if err != nil {
			return err
		}
		// A git fetch by hand makes refs/remotes/origin/HEAD, which names another ref. agi has no use for it.
		if rel = filepath.ToSlash(rel); strings.HasSuffix(rel, ".lock") || rel == "refs/remotes/origin/HEAD" {
			return nil
		}
		text, err := readSmall(file)
		if err != nil {
			return err
		}
		if !refValue.Match(text) {
			return errors.New("not a plain ref")
		}
		all[rel] = string(text[:40])
		return nil
	})
	if err != nil {
		return nil, false
	}
	packed, err := os.ReadFile(filepath.Join(git, "packed-refs"))
	if errors.Is(err, fs.ErrNotExist) {
		return all, true
	}
	if err != nil {
		return nil, false
	}
	for _, line := range strings.Split(strings.TrimSuffix(string(packed), "\n"), "\n") {
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, "^") {
			continue // the heading, and the commit of a tag
		}
		m := packedLine.FindStringSubmatch(line)
		if m == nil {
			return nil, false
		}
		if _, loose := all[m[2]]; !loose {
			all[m[2]] = m[1]
		}
	}
	return all, true
}

// allRefs are the refs of the clone by name.
func (c *Clone) allRefs(ctx context.Context) (map[string]string, error) {
	if all, ok := c.readRefs(); ok {
		return all, nil
	}
	out, err := c.run(ctx, local, "for-each-ref", "--format=%(refname) %(objectname)")
	if err != nil {
		return nil, err
	}
	all := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if name, commit, ok := strings.Cut(line, " "); ok {
			all[name] = commit
		}
	}
	return all, nil
}
