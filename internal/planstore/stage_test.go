package planstore

import (
	"bytes"
	"context"
	"maps"
	"os"
	osexec "os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

const stRel = ".plans/p"

// stGit is ExecGit bound to root.
func stGit(root string) gitFunc {
	return func(env []string, stdin []byte, args ...string) ([]byte, error) {
		return ExecGit{}.Git(context.Background(), root, env, stdin, args...)
	}
}

func stWrite(t *testing.T, root, path, body string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func stRemove(t *testing.T, root, path string) {
	t.Helper()
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(path))); err != nil {
		t.Fatal(err)
	}
}

func stCommit(t *testing.T, root string) string {
	t.Helper()
	pgit(t, root, "add", "-A")
	pgit(t, root, "commit", "-q", "-m", "c")
	return pgit(t, root, "rev-parse", "HEAD")
}

// stHash is the blob sha that git gives the file as it is on disk.
func stHash(t *testing.T, root, path string) string {
	t.Helper()
	return pgit(t, root, "hash-object", "--", path)
}

func stIndex(t *testing.T, root string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// stLocal runs localPlanFiles and checks that the index keeps its bytes.
func stLocal(t *testing.T, root string, known ...planFiles) (planFiles, []string) {
	t.Helper()
	before := stIndex(t, root)
	files, problems, err := localPlanFiles(stGit(root), root, stRel, known...)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, stIndex(t, root)) {
		t.Error("localPlanFiles changed .git/index")
	}
	return files, problems
}

// stWant checks the files under stRel: each has the sha of its disk content, and no other is listed.
func stWant(t *testing.T, root string, files planFiles, paths ...string) {
	t.Helper()
	want := planFiles{".plans/.gitignore": {"100644", stHash(t, root, ".plans/.gitignore")}}
	for _, path := range paths {
		want[path] = planFile{"100644", stHash(t, root, path)}
	}
	if !maps.Equal(files, want) {
		t.Errorf("files = %v\nwant %v", files, want)
	}
}

func TestStageMergePlanFiles(t *testing.T) {
	v1, v2, v3 := planFile{"100644", "1"}, planFile{"100644", "2"}, planFile{"100644", "3"}
	var no planFile
	const (
		keep    = ""
		staged  = "staged"
		deleted = ": deleted here, changed on the base"
		gone    = ": changed here, deleted on the base"
		both    = ": changed here and on the base"
	)
	tests := []struct {
		name                  string
		local, ancestor, base planFile
		want                  string
	}{
		{"unchanged everywhere", v1, v1, v1, keep},
		{"unchanged, base changed", v1, v1, v2, keep},
		{"unchanged, base deleted", v1, v1, no, keep},
		{"absent here and in ancestor, base added", no, no, v1, keep},
		{"changed here", v2, v1, v1, staged},
		{"added here", v1, no, no, staged},
		{"deleted here", no, v1, v1, staged},
		{"same change", v2, v1, v2, keep},
		{"same addition", v1, no, v1, keep},
		{"deleted on both", no, v1, no, keep},
		{"only in ancestor, local equals base", no, v3, no, keep},
		{"changed differently", v2, v1, v3, both},
		{"added differently", v1, no, v2, both},
		{"deleted here, base changed", no, v1, v2, deleted},
		{"changed here, base deleted", v2, v1, no, gone},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			files := func(f planFile) planFiles {
				if !f.exists() {
					return planFiles{}
				}
				return planFiles{"f": f}
			}
			changes, diverged := mergePlanFiles(files(tc.local), files(tc.ancestor), files(tc.base))
			var wantChanges []planChange
			var wantDiverged []string
			switch tc.want {
			case keep:
			case staged:
				wantChanges = []planChange{{"f", tc.local}}
			default:
				wantDiverged = []string{"f" + tc.want}
			}
			if !slices.Equal(changes, wantChanges) || !slices.Equal(diverged, wantDiverged) {
				t.Errorf("got %v, %q; want %v, %q", changes, diverged, wantChanges, wantDiverged)
			}
		})
	}
}

func TestStageMergePlanFilesSorted(t *testing.T) {
	v1, v2 := planFile{"100644", "1"}, planFile{"100644", "2"}
	changes, diverged := mergePlanFiles(
		planFiles{"d": v1, "b": v1, "z": v1, "a": v1}, nil, planFiles{"z": v2, "a": v2, "c": v1})
	if want := []planChange{{"b", v1}, {"d", v1}}; !slices.Equal(changes, want) {
		t.Errorf("changes = %v, want %v", changes, want)
	}
	if want := []string{"a: changed here and on the base", "z: changed here and on the base"}; !slices.Equal(diverged, want) {
		t.Errorf("diverged = %q, want %q", diverged, want)
	}
}

func TestStageLocalStates(t *testing.T) {
	root, _ := pubRepo(t, false)
	for _, name := range []string{"same", "mod", "staged", "both", "del", "rm"} {
		stWrite(t, root, stRel+"/"+name+".json", name+" v1\n")
	}
	stCommit(t, root)
	stWrite(t, root, stRel+"/mod.json", "mod v2\n")
	stWrite(t, root, stRel+"/staged.json", "staged v2\n")
	stWrite(t, root, stRel+"/both.json", "both v2\n")
	stWrite(t, root, stRel+"/added.json", "added\n")
	pgit(t, root, "add", stRel+"/staged.json", stRel+"/both.json", stRel+"/added.json")
	stWrite(t, root, stRel+"/both.json", "both v3 on disk\n")
	stWrite(t, root, stRel+"/new.json", "new\n")
	stWrite(t, root, stRel+"/intent.json", "intent\n")
	pgit(t, root, "add", "-N", stRel+"/intent.json")
	stRemove(t, root, stRel+"/del.json")
	pgit(t, root, "rm", "-q", stRel+"/rm.json")
	stWrite(t, root, "outside.json", "outside\n")

	files, problems := stLocal(t, root)
	if len(problems) != 0 {
		t.Fatalf("problems = %q", problems)
	}
	var paths []string
	for _, name := range []string{"same", "mod", "staged", "both", "added", "new", "intent"} {
		paths = append(paths, stRel+"/"+name+".json")
	}
	stWant(t, root, files, paths...)
	// The changed files are in the object store, as git add would leave them.
	for _, path := range paths {
		pgit(t, root, "cat-file", "-e", files[path].sha)
	}
}

func TestStageLocalNeverPublished(t *testing.T) {
	root, _ := pubRepo(t, false)
	stWrite(t, root, stRel+"/a.json", "a\n")
	stWrite(t, root, stRel+"/plan.sqlite", "db\n")
	stWrite(t, root, stRel+"/settings.local.json", "{}\n")
	pgit(t, root, "add", "-f", stRel)
	stWrite(t, root, stRel+"/untracked.sqlite-wal", "wal\n")
	known := planFiles{stRel + "/plan.sqlite": {"100644", "1"}}

	files, problems := stLocal(t, root, known)
	if len(problems) != 0 {
		t.Fatalf("problems = %q", problems)
	}
	stWant(t, root, files, stRel+"/a.json")
}

func TestStageLocalIgnored(t *testing.T) {
	root, _ := pubRepo(t, false)
	stWrite(t, root, ".git/info/exclude", "known.*\nhidden.*\n")
	stWrite(t, root, stRel+"/known.json", "known\n")
	stWrite(t, root, stRel+"/hidden.txt", "hidden\n")
	known := planFiles{stRel + "/known.json": {"100644", "1"}}

	files, problems := stLocal(t, root, known)
	if len(problems) != 0 {
		t.Fatalf("problems = %q", problems)
	}
	stWant(t, root, files, stRel+"/known.json")

	stWrite(t, root, stRel+"/hidden.json", "hidden\n")
	_, problems = stLocal(t, root, known)
	if want := []string{stRel + "/hidden.json is ignored by git"}; !slices.Equal(problems, want) {
		t.Errorf("problems = %q, want %q", problems, want)
	}
}

func TestStageLocalSymlink(t *testing.T) {
	for _, committed := range []bool{false, true} {
		root, _ := pubRepo(t, false)
		stWrite(t, root, stRel+"/a.json", "a\n")
		if err := os.Symlink("a.json", filepath.Join(root, filepath.FromSlash(stRel), "link.json")); err != nil {
			t.Skipf("no symlinks: %v", err)
		}
		if committed {
			stCommit(t, root)
		}
		_, problems := stLocal(t, root)
		if want := []string{stRel + "/link.json is not a regular file"}; !slices.Equal(problems, want) {
			t.Errorf("committed %v: problems = %q, want %q", committed, problems, want)
		}
	}
}

func TestStageLocalConflict(t *testing.T) {
	root, _ := pubRepo(t, false)
	path := stRel + "/a.json"
	stWrite(t, root, path, "base\n")
	stCommit(t, root)
	pgit(t, root, "checkout", "-q", "-b", "other")
	stWrite(t, root, path, "other\n")
	stCommit(t, root)
	pgit(t, root, "checkout", "-q", "main")
	stWrite(t, root, path, "main\n")
	stCommit(t, root)
	cmd := osexec.Command("git", "merge", "-q", "other")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("merge did not conflict: %s", out)
	}

	_, problems := stLocal(t, root)
	if want := []string{path + " has an unresolved merge conflict"}; !slices.Equal(problems, want) {
		t.Errorf("problems = %q, want %q", problems, want)
	}
}

func TestStageLocalSkipWorktree(t *testing.T) {
	root, _ := pubRepo(t, false)
	path := stRel + "/a.json"
	stWrite(t, root, path, "a\n")
	stCommit(t, root)
	want := planFile{"100644", stHash(t, root, path)}
	pgit(t, root, "update-index", "--skip-worktree", path)
	stRemove(t, root, path)

	files, problems := stLocal(t, root, planFiles{path: want})
	if len(problems) != 0 || files[path] != want {
		t.Errorf("file = %v, problems = %q; want %v", files[path], problems, want)
	}
}

func TestStageLocalNames(t *testing.T) {
	root, _ := pubRepo(t, false)
	names := []string{"with space.md", "ñandú é.md", "a[1].md", "a1.md", "-dash.md"}
	if runtime.GOOS != "windows" {
		names = append(names, "st*r.md")
	}
	var paths []string
	for _, name := range names {
		paths = append(paths, stRel+"/"+name)
	}
	for _, path := range paths {
		stWrite(t, root, path, path+"\n")
	}
	files, problems := stLocal(t, root)
	if len(problems) != 0 {
		t.Fatalf("untracked: problems = %q", problems)
	}
	stWant(t, root, files, paths...)

	stCommit(t, root)
	for _, path := range paths {
		stWrite(t, root, path, path+" changed\n")
	}
	files, problems = stLocal(t, root)
	if len(problems) != 0 {
		t.Fatalf("modified: problems = %q", problems)
	}
	stWant(t, root, files, paths...)
}

func TestStageLocalTouchedKeepsIndex(t *testing.T) {
	root, _ := pubRepo(t, false)
	path := stRel + "/a.json"
	stWrite(t, root, path, "a\n")
	stCommit(t, root)
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(filepath.Join(root, filepath.FromSlash(path)), old, old); err != nil {
		t.Fatal(err)
	}
	files, problems := stLocal(t, root)
	if len(problems) != 0 {
		t.Fatalf("problems = %q", problems)
	}
	stWant(t, root, files, path)
}

func TestStageLocalAutoCRLF(t *testing.T) {
	root, _ := pubRepo(t, false)
	path := stRel + "/a.json"
	stWrite(t, root, path, "one\ntwo\n")
	stCommit(t, root)
	want := planFile{"100644", pgit(t, root, "rev-parse", "HEAD:"+path)}
	pgit(t, root, "config", "core.autocrlf", "true")
	stWrite(t, root, path, "one\r\ntwo\r\n")

	files, problems := stLocal(t, root)
	if len(problems) != 0 || files[path] != want {
		t.Errorf("file = %v, problems = %q; want %v", files[path], problems, want)
	}
}

func TestStageChangedTree(t *testing.T) {
	root, _ := pubRepo(t, false)
	for _, path := range []string{"keep", stRel + "/keep", stRel + "/mod", stRel + "/del", stRel + "/x", stRel + "/y/in", stRel + "/a[1]", stRel + "/a1"} {
		stWrite(t, root, path, path+"\n")
	}
	base := stCommit(t, root)
	// A dirty index and checkout that must not reach the tree.
	stWrite(t, root, "staged", "staged\n")
	pgit(t, root, "add", "staged")
	stWrite(t, root, "keep", "dirty\n")
	index := stIndex(t, root)

	blob := func(body string) planFile {
		stWrite(t, root, "blob.tmp", body)
		return planFile{"100644", pgit(t, root, "hash-object", "-w", "--", "blob.tmp")}
	}
	list := func(tree string) planFiles {
		files, err := commitFiles(stGit(root), tree)
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	changes := []planChange{
		{stRel + "/a[1]", planFile{}},
		{stRel + "/add", blob("add\n")},
		{stRel + "/del", planFile{}},
		{stRel + "/mod", blob("mod 2\n")},
		{stRel + "/x", planFile{}},
		{stRel + "/x/child", blob("child\n")},
		{stRel + "/y", blob("y\n")},
		{stRel + "/y/in", planFile{}},
	}
	tree, err := changedTree(stGit(root), base, changes)
	if err != nil {
		t.Fatal(err)
	}
	want := list(base)
	for _, c := range changes {
		if c.file.exists() {
			want[c.path] = c.file
		} else {
			delete(want, c.path)
		}
	}
	if got := list(tree); !maps.Equal(got, want) {
		t.Errorf("tree = %v\nwant %v", got, want)
	}

	same, err := changedTree(stGit(root), base, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := pgit(t, root, "rev-parse", base+"^{tree}"); same != want {
		t.Errorf("tree without changes = %s, want %s", same, want)
	}
	if !bytes.Equal(index, stIndex(t, root)) {
		t.Error("changedTree changed .git/index")
	}
}

func TestStageWritePlanDir(t *testing.T) {
	dir := t.TempDir()
	entries := []treeEntry{
		{"100644", "1", stRel + "/a.json"},
		{"100755", "2", stRel + "/sub/run"},
		{"120000", "3", stRel + "/link"},
		{"160000", "4", stRel + "/module"},
		{"100644", "5", ".plans/.gitignore"},
		{"100644", "6", stRel + "x/other"},
	}
	blobs := [][]byte{[]byte("a"), []byte("run"), []byte("a.json"), nil, []byte("gi"), []byte("other")}
	if err := writePlanDir(dir, stRel, entries, blobs); err != nil {
		t.Fatal(err)
	}
	var got []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		got = append(got, filepath.ToSlash(name)+"="+string(data))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a.json=a", "sub/run=run"}; !slices.Equal(got, want) {
		t.Errorf("written = %q, want %q", got, want)
	}
}

func TestStageWritePlanDirNotLocal(t *testing.T) {
	for _, name := range []string{"../escape", "sub/../../escape", "/escape"} {
		parent := t.TempDir()
		dir := filepath.Join(parent, "dir")
		err := writePlanDir(dir, stRel, []treeEntry{{"100644", "1", stRel + "/" + name}}, [][]byte{[]byte("x")})
		if err == nil || !strings.Contains(err.Error(), "is not a usable file name") {
			t.Errorf("%s: error = %v", name, err)
		}
		if left, err := os.ReadDir(parent); err != nil || len(left) != 0 {
			t.Errorf("%s: wrote %v (%v)", name, left, err)
		}
	}
}
