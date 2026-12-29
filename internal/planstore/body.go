package planstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/elvisgastelum/agent-config/internal/gitsafe"
)

// A record of a Kind with Body can have a description in Markdown. It is the bytes of a file beside the
// record (tickets/T1.md beside tickets/T1.json), so git merges it line by line, and the column body
// of the engine, which is one of Kind.Extra. No file is NULL and an empty file is ''.
//
// The body files are among the record files (recordFiles, renderRecords), so the hashes that tell
// whether the files or the engine changed cover them. They are never events: a write changes the
// file also with Plan.FieldEvents.
//
// A body file that agi cannot take as text (see bodyProblem), or that has no record, is set aside:
// it is reported, the column reads NULL, and agi never changes or removes it.

const (
	bodyColumn = "body"
	bodyExt    = ".md"
	recordExt  = ".json"
)

// maxBody is the size limit of one body in bytes.
const maxBody = 1 << 20

// What recordFiles holds instead of the content of a body file that it does not read. Each starts
// with a NUL, so none can be taken for the text of a body.
const (
	bodyUnmerged  = "\x00unmerged"
	bodyIrregular = "\x00irregular"
	bodyTooLarge  = "\x00large"
)

// bodyFile is the body file of the record file rel.
func bodyFile(rel string) string { return strings.TrimSuffix(rel, recordExt) + bodyExt }

// bodyOwner is the record file that the body file rel describes.
func bodyOwner(rel string) string { return strings.TrimSuffix(rel, bodyExt) + recordExt }

func isBody(rel string) bool { return strings.HasSuffix(rel, bodyExt) }

// bodyProblem says why data, as recordFiles holds it, cannot be a body; "" when it can.
func bodyProblem(data []byte) string {
	tooLarge := fmt.Sprintf("it is larger than %d bytes", maxBody)
	switch string(data[:min(len(data), 16)]) {
	case bodyUnmerged:
		return "git has a merge conflict on it; resolve it and run git add on it"
	case bodyIrregular:
		return "it is not a regular file"
	case bodyTooLarge:
		return tooLarge
	}
	switch {
	case len(data) > maxBody:
		return tooLarge
	case bytes.IndexByte(data, 0) >= 0:
		return "it holds a NUL byte, so it is not text"
	case !utf8.Valid(data):
		return "it is not valid UTF-8"
	case hasConflictMarkers(string(data)):
		return "it holds the conflict marker <<<<<<<; resolve the conflict, or put an example of one inside a fenced code block"
	}
	return ""
}

const (
	conflictStart = "<<<<<<<"
	conflictEnd   = ">>>>>>>"
)

// hasConflictMarkers reports whether a line of text starts a git conflict. A line of ======= is also a
// Markdown heading and >>>>>>> a quote, so only <<<<<<< counts. Inside a closed code fence it is an
// example, unless its >>>>>>> is not in the same fence: then one side of a conflict holds the fence.
// A real conflict that lies inside a fence is found by git's index (see unmergedBodies).
func hasConflictMarkers(text string) bool {
	if !strings.Contains(text, conflictStart) {
		return false
	}
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	// longest[i] is the longest closing fence of ` and of ~ from line i on. A fence that never closes
	// hides nothing: its lines are looked at like any other.
	longest := make([][2]int, len(lines)+1)
	for i := len(lines) - 1; i >= 0; i-- {
		longest[i] = longest[i+1]
		if mark, info, ok := codeFence(lines[i]); ok && info == "" {
			at := &longest[i][fenceKind(mark)]
			*at = max(*at, len(mark))
		}
	}
	for i := 0; i < len(lines); i++ {
		if isMarker(lines[i], conflictStart) {
			return true
		}
		mark, _, ok := codeFence(lines[i])
		if !ok || longest[i+1][fenceKind(mark)] < len(mark) {
			continue
		}
		open := false
		for j := i + 1; j < len(lines); j++ {
			if end, info, ok := codeFence(lines[j]); ok && info == "" && strings.HasPrefix(end, mark) {
				if open {
					return true
				}
				i = j
				break
			}
			switch {
			case isMarker(lines[j], conflictStart):
				open = true
			case isMarker(lines[j], conflictEnd):
				open = false
			}
		}
	}
	return false
}

// fenceKind is 0 for a fence of ` and 1 for one of ~.
func fenceKind(mark string) int {
	if mark[0] == '~' {
		return 1
	}
	return 0
}

func isMarker(line, marker string) bool {
	rest, ok := strings.CutPrefix(line, marker)
	return ok && (rest == "" || rest[0] == ' ')
}

// codeFence splits a line that opens or closes a fenced code block into its run of ` or ~ and the
// text after it.
func codeFence(line string) (mark, info string, ok bool) {
	s := strings.TrimLeft(line, " ")
	if len(line)-len(s) > 3 || s == "" || (s[0] != '`' && s[0] != '~') {
		return "", "", false
	}
	rest := strings.TrimLeft(s, s[:1])
	mark, info = s[:len(s)-len(rest)], strings.TrimSpace(rest)
	if len(mark) < 3 || (s[0] == '`' && strings.Contains(info, "`")) {
		return "", "", false
	}
	return mark, info, true
}

// addBodyFiles adds the body files of the plan directory to files.
func addBodyFiles(dir string, files map[string][]byte) error {
	var paths []string
	for _, k := range Kinds() {
		if !k.Body {
			continue
		}
		if k.File != "" {
			rel := bodyFile(k.File)
			_, err := os.Lstat(filepath.Join(dir, rel))
			switch {
			case err == nil:
				paths = append(paths, rel)
			case !errors.Is(err, fs.ErrNotExist):
				return fmt.Errorf("planstore: read %s: %w", rel, err)
			}
			continue
		}
		entries, err := os.ReadDir(filepath.Join(dir, k.Table))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("planstore: read %s: %w", k.Table, err)
		}
		for _, e := range entries {
			// ".#T1.md" is the lock of an editor, a link to nothing.
			if isBody(e.Name()) && !strings.HasPrefix(e.Name(), ".#") {
				paths = append(paths, k.Table+"/"+e.Name())
			}
		}
	}
	if len(paths) == 0 {
		return nil
	}
	for _, rel := range paths {
		data, err := readBody(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return fmt.Errorf("planstore: read %s: %w", rel, err)
		}
		files[rel] = data
	}
	unmerged, err := unmergedBodies(dir)
	if err != nil {
		return err
	}
	for _, rel := range unmerged {
		if _, ok := files[rel]; ok {
			files[rel] = []byte(bodyUnmerged)
		}
	}
	return nil
}

// readBody reads a body file, never through a link and never more than maxBody.
func readBody(path string) ([]byte, error) {
	st, err := os.Lstat(path)
	switch {
	case err != nil:
		return nil, err
	case !st.Mode().IsRegular():
		return []byte(bodyIrregular), nil
	case st.Size() > maxBody:
		return []byte(bodyTooLarge), nil
	}
	return os.ReadFile(path)
}

// unmergedBodies lists the body files of the plan directory that git's index holds as unmerged. A folder
// outside a git repository has none.
func unmergedBodies(dir string) ([]string, error) {
	place, err := gitsafe.Folder(dir) // where gitLine runs git, so what its paths are relative to
	if err != nil {
		return nil, fmt.Errorf("planstore: %w", err)
	}
	for root := place; ; root = filepath.Dir(root) {
		if _, err := os.Lstat(filepath.Join(root, ".git")); err == nil {
			break
		}
		if root == filepath.Dir(root) {
			return nil, nil
		}
	}
	real, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("planstore: %w", err)
	}
	if r, err := filepath.EvalSymlinks(real); err == nil {
		real = r
	}
	prefix, err := filepath.Rel(gitsafe.OutsidePlans(real), real)
	if err != nil {
		return nil, fmt.Errorf("planstore: %w", err)
	}
	prefix = filepath.ToSlash(prefix) + "/"
	if prefix == "./" {
		prefix = ""
	}
	out, err := gitLine(context.Background(), dir, "ls-files", "-u", "-z")
	if err != nil {
		return nil, err
	}
	var rels []string
	for _, entry := range strings.Split(out, "\x00") {
		_, path, _ := strings.Cut(entry, "\t")
		if rel, ok := strings.CutPrefix(path, prefix); ok && isBody(rel) {
			rels = append(rels, rel)
		}
	}
	return rels, nil
}

// attachBodies gives each record its body from files, and the plan's own record the body files that
// have no record.
func attachBodies(recs []record, files map[string][]byte) {
	owned := map[string]bool{}
	for i := range recs {
		r := &recs[i]
		if !r.kind.Body {
			continue
		}
		rel, err := r.canonicalPath()
		if err != nil {
			continue // such an id has no file name, and a write refuses it
		}
		rel = bodyFile(rel)
		data, ok := files[rel]
		if !ok {
			continue
		}
		owned[rel] = true
		if why := bodyProblem(data); why != "" {
			r.asideBodies = append(r.asideBodies, SetAside{Table: r.kind.Table, Field: bodyColumn, File: rel, Why: why})
			continue
		}
		text := string(data)
		r.body = &text
	}
	for _, rel := range bodyPaths(files) {
		if owned[rel] {
			continue
		}
		for i := range recs {
			if recs[i].kind.File != "" {
				recs[i].asideBodies = append(recs[i].asideBodies, SetAside{File: rel, Why: "no record has this name; rename it after the id of its record, or remove it"})
			}
		}
	}
}

// bodyPaths lists, sorted, the body files among the maps.
func bodyPaths(maps ...map[string][]byte) []string {
	var out []string
	for _, m := range maps {
		for rel := range m {
			if isBody(rel) {
				out = append(out, rel)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// nextBodies adds the body files of the plan after a write to next, which holds its record files; see
// nextFiles for disk, canon and after. loaded holds the record files whose bodies the store was loaded
// with. A file that the store did not show is kept, and a write that would replace or orphan it is
// refused.
func nextBodies(disk, canon, after, next map[string][]byte, loaded map[string]bool) error {
	for _, rel := range bodyPaths(disk, after) {
		owner := bodyOwner(rel)
		old, onDisk := disk[rel]
		text, set := after[rel]
		_, had := canon[owner]
		_, live := after[owner]
		_, stays := next[owner]
		problem := ""
		if onDisk {
			problem = bodyProblem(old)
		}
		switch {
		case set && onDisk && problem == "" && bytes.Equal(old, text):
			next[rel] = old
		case !onDisk || (loaded[owner] && problem == ""):
			if set {
				if why := bodyProblem(text); why != "" {
					return fmt.Errorf("planstore: %s: the text cannot be a body: %s; nothing was written", rel, why)
				}
				next[rel] = text
			} else if !live && stays {
				next[rel] = old // a tombstone deletes the record and keeps its files
			}
		case set, live != loaded[owner]: // it would be replaced, lose its record, or get one that nobody chose
			why := problem
			switch {
			case why != "":
			case had:
				why = "its record was deleted or left out; move the file away first"
			default:
				why = "it was there before its record; move the file away first"
			}
			return fmt.Errorf("planstore: the write does not fit the body file %s, which agi did not read: %s; nothing was written", rel, why)
		default:
			next[rel] = old
		}
	}
	return nil
}
