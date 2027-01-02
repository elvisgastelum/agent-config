package planstore

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/elvisgastelum/agent-config/internal/content"
)

// planFile is one file of a plan folder as git stores it. The zero value is a file that does not exist.
type planFile struct{ mode, sha string }

func (f planFile) exists() bool { return f.sha != "" }

// planFiles is a version of a plan folder by path from the repository root, forward slashes.
type planFiles map[string]planFile

// planChange is a file that the plan commit changes on top of its base; file is zero for a deletion.
type planChange struct {
	path string
	file planFile
}

// mergePlanFiles compares every file three ways: as it is in the user's checkout, in the ancestor
// that the checkout and the base share, and in the base. A file that the checkout did not change
// keeps the base version, also when the base deleted it. A change of the checkout goes on top of a
// base that did not change the file. When both changed it, and not to the same version, the file is
// diverged. Without an ancestor (an empty one) a file that two versions hold must be the same in both.
func mergePlanFiles(local, ancestor, base planFiles) (changes []planChange, diverged []string) {
	seen := map[string]bool{}
	var paths []string
	for _, files := range []planFiles{local, ancestor, base} {
		for path := range files {
			if !seen[path] {
				seen[path] = true
				paths = append(paths, path)
			}
		}
	}
	slices.Sort(paths)
	for _, path := range paths {
		l, a, b := local[path], ancestor[path], base[path]
		switch {
		case l.sha == b.sha, l.sha == a.sha:
		case a.sha == b.sha:
			changes = append(changes, planChange{path, l})
		case !l.exists():
			diverged = append(diverged, path+": deleted here, changed on the base")
		case !b.exists():
			diverged = append(diverged, path+": changed here, deleted on the base")
		default:
			diverged = append(diverged, path+": changed here and on the base")
		}
	}
	return changes, diverged
}

// splitZ splits the NUL separated output of git.
func splitZ(out []byte) []string {
	var parts []string
	for _, s := range strings.Split(string(out), "\x00") {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return parts
}

// rootEnv is for the git calls that read the user's checkout: git takes no lock there that it can do
// without, and a path is never a pattern. Commits do not get it, because hooks would inherit it.
var rootEnv = []string{"GIT_OPTIONAL_LOCKS=0", "GIT_LITERAL_PATHSPECS=1"}

// treeEntries lists the files that a commit or tree holds under paths.
func treeEntries(git gitFunc, tree string, paths ...string) ([]treeEntry, error) {
	out, err := git(rootEnv, nil, append([]string{"ls-tree", "-r", "-z", "--full-tree", tree, "--"}, paths...)...)
	if err != nil {
		return nil, err
	}
	var entries []treeEntry
	for _, line := range splitZ(out) {
		meta, path, ok := strings.Cut(line, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 {
			return nil, errors.New("planstore: publish: unexpected git ls-tree output")
		}
		entries = append(entries, treeEntry{f[0], f[2], path})
	}
	return entries, nil
}

// commitFiles is treeEntries by path, without the files that are never published; no commit ("")
// holds no files.
func commitFiles(git gitFunc, commit string, paths ...string) (planFiles, error) {
	files := planFiles{}
	if commit == "" {
		return files, nil
	}
	entries, err := treeEntries(git, commit, paths...)
	for _, e := range entries {
		if !neverPublished(e.path) {
			files[e.path] = planFile{e.mode, e.sha}
		}
	}
	return files, err
}

// localPlanFiles returns the plan folder rel and .plans/.gitignore as they are on disk in the
// checkout root, committed or not. A file that git calls unchanged has the version of the index;
// the others are written to the object store as git add would, without touching the index. known
// are paths that other commits hold: they are looked up on disk even when git ignores them here, so
// an ignored file never looks deleted. problems are files that cannot be published.
func localPlanFiles(git gitFunc, root, rel string, known ...planFiles) (files planFiles, problems []string, err error) {
	gi := content.PlansDir + "/.gitignore"
	list := func(args ...string) ([]string, error) {
		out, err := git(rootEnv, nil, append(args, "--", rel, gi)...)
		return splitZ(out), err
	}
	staged, err := list("ls-files", "-s", "-z")
	if err != nil {
		return nil, nil, err
	}
	files = planFiles{}
	for _, line := range staged {
		meta, path, ok := strings.Cut(line, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 {
			return nil, nil, errors.New("planstore: publish: unexpected git ls-files output")
		}
		if neverPublished(path) {
			continue
		}
		if f[2] != "0" {
			if p := path + " has an unresolved merge conflict"; !slices.Contains(problems, p) {
				problems = append(problems, p)
			}
			continue
		}
		files[path] = planFile{f[0], f[1]}
	}
	if len(problems) > 0 {
		return nil, problems, nil
	}
	// git diff writes refreshed file times to the index it reads, so it gets a copy.
	index, drop, err := copyIndex(git, root)
	if err != nil {
		return nil, nil, err
	}
	defer drop()
	out, err := git(append([]string{"GIT_INDEX_FILE=" + index}, rootEnv...), nil,
		"diff", "--name-only", "-z", "--no-renames", "--no-ext-diff", "--no-relative", "--", rel, gi)
	if err != nil {
		return nil, nil, err
	}
	modified := splitZ(out)
	untracked, err := list("ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, nil, err
	}
	ignored, err := list("ls-files", "--others", "--ignored", "--exclude-standard", "-z")
	if err != nil {
		return nil, nil, err
	}

	look := map[string]bool{}
	for _, path := range append(modified, untracked...) {
		look[path] = true
	}
	for _, m := range known {
		for path := range m {
			if !files[path].exists() {
				look[path] = true
			}
		}
	}
	for _, path := range ignored {
		if !look[path] && !neverPublished(path) && strings.HasPrefix(filepath.Ext(path), ".json") {
			problems = append(problems, path+" is ignored by git")
		}
	}
	var hash []string
	for path := range look {
		if neverPublished(path) {
			continue
		}
		fi, err := os.Lstat(filepath.Join(root, filepath.FromSlash(path)))
		switch {
		case errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR):
			delete(files, path)
		case err != nil:
			return nil, nil, fmt.Errorf("planstore: publish: %w", err)
		case fi.IsDir() && !strings.HasSuffix(path, "/"):
			delete(files, path) // a folder took its place; its files are listed by themselves
		case !fi.Mode().IsRegular():
			problems = append(problems, strings.TrimSuffix(path, "/")+" is not a regular file")
		case strings.ContainsAny(path, "\n\r\""):
			problems = append(problems, fmt.Sprintf("%q has a line break or a quote in its name", path))
		default:
			hash = append(hash, path)
		}
	}
	for path, f := range files {
		if !look[path] && f.mode != "100644" && f.mode != "100755" {
			problems = append(problems, path+" is not a regular file")
		}
	}
	slices.Sort(problems)
	if len(problems) > 0 || len(hash) == 0 {
		return files, problems, nil
	}
	slices.Sort(hash)
	out, err = git(rootEnv, []byte(strings.Join(hash, "\n")+"\n"), "hash-object", "-w", "--stdin-paths")
	if err != nil {
		return nil, nil, err
	}
	shas := strings.Fields(string(out))
	if len(shas) != len(hash) {
		return nil, nil, errors.New("planstore: publish: unexpected git hash-object output")
	}
	for i, path := range hash {
		mode := files[path].mode
		if mode != "100755" {
			mode = "100644"
		}
		files[path] = planFile{mode, shas[i]}
	}
	return files, nil, nil
}

// copyIndex copies the index of the checkout root to a temporary file, which drop removes. The copy
// keeps the time of the index: git compares it with the times of the files to find one that changed
// right after the index was written. Without an index the copy does not exist, which git reads as empty.
func copyIndex(git gitFunc, root string) (path string, drop func(), err error) {
	out, err := git(nil, nil, "rev-parse", "--git-path", "index")
	if err != nil {
		return "", nil, err
	}
	src := strings.TrimRight(string(out), "\r\n")
	if !filepath.IsAbs(src) {
		src = filepath.Join(root, src)
	}
	tmp, err := os.MkdirTemp("", "agi-publish-index-")
	if err != nil {
		return "", nil, fmt.Errorf("planstore: publish: %w", err)
	}
	path, drop = filepath.Join(tmp, "index"), func() { os.RemoveAll(tmp) }
	err = func() error {
		fi, err := os.Stat(src)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return err
		}
		return os.Chtimes(path, fi.ModTime(), fi.ModTime())
	}()
	if err != nil {
		drop()
		return "", nil, fmt.Errorf("planstore: publish: copy the index: %w", err)
	}
	return path, drop, nil
}

// changedTree writes the tree of the commit base with changes on top. Each change is staged by its
// own path, in a temporary index, so neither the user's index nor another file is involved.
func changedTree(git gitFunc, base string, changes []planChange) (string, error) {
	tmp, err := os.MkdirTemp("", "agi-publish-index-")
	if err != nil {
		return "", fmt.Errorf("planstore: publish: %w", err)
	}
	defer os.RemoveAll(tmp)
	env := append([]string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index")}, rootEnv...)
	if _, err := git(env, nil, "read-tree", base); err != nil {
		return "", err
	}
	// Deletions go first, so a file can take the place of a folder and the other way round.
	var del, add bytes.Buffer
	for _, c := range changes {
		if c.file.exists() {
			fmt.Fprintf(&add, "%s %s\t%s\x00", c.file.mode, c.file.sha, c.path)
		} else {
			fmt.Fprintf(&del, "0 %s\t%s\x00", strings.Repeat("0", len(base)), c.path)
		}
	}
	if len(changes) > 0 {
		if _, err := git(env, append(del.Bytes(), add.Bytes()...), "update-index", "-z", "--index-info"); err != nil {
			return "", err
		}
	}
	out, err := git(env, nil, "write-tree")
	return strings.TrimSpace(string(out)), err
}

// writePlanDir writes the regular files among entries that are under rel into dir, without rel.
func writePlanDir(dir, rel string, entries []treeEntry, blobs [][]byte) error {
	for i, e := range entries {
		name, ok := strings.CutPrefix(e.path, rel+"/")
		if !ok || (e.mode != "100644" && e.mode != "100755") {
			continue
		}
		name = filepath.FromSlash(name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("planstore: publish: %q is not a usable file name here", e.path)
		}
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return fmt.Errorf("planstore: publish: %w", err)
		}
		if err := os.WriteFile(path, blobs[i], 0o600); err != nil {
			return fmt.Errorf("planstore: publish: %w", err)
		}
	}
	return nil
}
