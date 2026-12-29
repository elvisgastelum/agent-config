package planrepo

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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
	if r.remote == "" || r.remote == r.local {
		return nil
	}
	forward := r.local == ""
	if !forward {
		have, err := c.isAncestor(ctx, r.remote, r.local)
		if err != nil || have {
			return err
		}
		if forward, err = c.isAncestor(ctx, r.local, r.remote); err != nil {
			return err
		}
	}
	// Fetch checked it, but somebody may have run git fetch in the clone since, which moves the same ref.
	if err := c.checkTree(ctx, r.remote); err != nil {
		return err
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
	if err := c.blobs(ctx, []string{id}, func(_ int, data []byte) error { return s.checkSettings(data) }); err != nil {
		return err
	}
	if forward {
		return s.change(ctx, r, r.remote, r.remote)
	}

	base, err := c.Git(ctx, "merge-base", r.local, r.remote)
	if err != nil {
		if exitCode(err) == 1 {
			return &StopError{Key: c.Key, Problem: "the commits on this machine and in the plan repo have nothing in common",
				Next: "Move the folder " + c.Home + " away and connect again; the folder still holds what was not pushed"}
		}
		return err
	}
	base = strings.TrimSpace(base)
	ours, err := c.diff(ctx, base, r.local)
	if err != nil {
		return err
	}
	theirs, err := c.diff(ctx, base, r.remote)
	if err != nil {
		return err
	}
	at := map[string]string{}
	for _, ch := range theirs {
		at[ch.name] = ch.to
	}
	var merged []CommitFile // texts that nobody has seen before
	var open []CommitFile   // texts with a conflict: the commit has the version of the remote
	var lines strings.Builder
	for _, ch := range ours {
		their, both := at[ch.name]
		if !both {
			lines.WriteString(indexLines(ch.name, ch.to))
			continue
		}
		if their == ch.to {
			continue
		}
		if their == "" || ch.to == "" {
			// A text is not lost because somebody deleted the file: git log shows who did.
			keep := their + ch.to
			lines.WriteString(indexLines(ch.name, keep))
			s.notes = appendNew(s.notes, fmt.Sprintf("plan repo %s: %s was deleted on one side and changed on the other; agi kept the changed file", c.Key, ch.name))
			continue
		}
		data, conflict, err := s.mergeFile(ctx, r.branch, ch.name, ch.from, ch.to, their)
		if err != nil {
			return err
		}
		if conflict {
			open = append(open, CommitFile{Path: ch.name, Data: data})
			continue
		}
		merged = append(merged, CommitFile{Path: ch.name, Data: data})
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
	touched := map[string]bool{}
	for _, ch := range ours {
		touched[ch.name] = true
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

// mergeFile merges one file that changed on both sides. A body merges line by line. Of a page a person
// decides every difference: conflict is true and data holds both versions, with markers around each place
// where they differ. Everything else that git cannot merge into a file that agi can read stops the sync.
func (s *Sync) mergeFile(ctx context.Context, branch, name, base, ours, theirs string) (data []byte, conflict bool, err error) {
	c := s.c
	stop := func(problem string) ([]byte, bool, error) {
		return nil, false, &StopError{Key: c.Key, Path: name, Problem: problem,
			Next: fmt.Sprintf("In %s run git rebase origin/%s, settle the file, then git add %s and git rebase --continue", c.Root, branch, name)}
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
	if kind == bodyText || kind == pageFile {
		if notText(texts[0]) != "" || notText(texts[1]) != "" {
			return stop("was changed on this machine and in the plan repo, and agi cannot show both versions in it")
		}
	}
	if kind == pageFile {
		texts[2] = nil // against nothing, every line that is not the same on both sides is a conflict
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
			data = slices.Concat([]byte(conflictStart+" "+labelOurs+"\n"), endLine(texts[0]), []byte("=======\n"), endLine(texts[1]), []byte(conflictEnd+" "+labelTheirs+"\n"))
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

// endLine is text with a line end after its last line.
func endLine(text []byte) []byte {
	if len(text) == 0 || text[len(text)-1] == '\n' {
		return text
	}
	return append(slices.Clone(text), '\n')
}

// mergeText merges two versions of a text. With a conflict the text holds both, marked with labelOurs and
// labelTheirs.
func (s *Sync) mergeText(ctx context.Context, ours, base, theirs []byte) (data []byte, conflict bool, err error) {
	args := []string{"merge-file", "-p", "-q", "--marker-size=7", "-L", labelOurs, "-L", "before", "-L", labelTheirs}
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
