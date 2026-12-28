package planrepotest

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/paths"
)

func TestPushFromOneCloneReadsInTheOther(t *testing.T) {
	r := New(t)
	for _, dir := range []struct {
		from, to *Clone
		name     string
	}{{r.A, r.B, "plans/a.md"}, {r.B, r.A, "plans/b.md"}} {
		text := "from " + dir.from.Name + "\n"
		dir.from.Write(dir.name, text)
		dir.from.Commit("add " + dir.name)
		dir.from.Git("push", "-q")
		dir.to.Git("pull", "-q")
		if got := dir.to.Read(dir.name); got != text {
			t.Errorf("%s reads %q, want %q", dir.to.Name, got, text)
		}
	}
}

func TestClonesDriveInAnyOrder(t *testing.T) {
	r := New(t)
	r.A.Write("a.md", "a\n")
	r.A.Commit("a")
	r.B.Write("b.md", "b\n")
	r.B.Commit("b")
	r.B.Git("push", "-q")
	if out, err := r.A.TryGit("push"); err == nil {
		t.Fatalf("push behind the remote succeeded: %s", out)
	}
	r.A.Git("pull", "-q", "--rebase")
	r.A.Git("push", "-q")
	r.B.Git("pull", "-q")

	main := r.A.Git("--git-dir="+r.Remote, "rev-parse", "main")
	for _, c := range []*Clone{r.A, r.B} {
		if head := c.Git("rev-parse", "HEAD"); head != main {
			t.Errorf("%s HEAD = %s, remote main = %s", c.Name, head, main)
		}
		if c.Read("a.md") != "a\n" || c.Read("b.md") != "b\n" {
			t.Errorf("%s lacks a file", c.Name)
		}
	}
	authors := strings.Split(r.A.Git("log", "--format=%an"), "\n")
	if !slices.Contains(authors, "ana") || !slices.Contains(authors, "ben") {
		t.Errorf("authors = %v", authors)
	}
}

func TestUseActsOnOneMachine(t *testing.T) {
	r := New(t)
	for _, c := range []*Clone{r.A, r.B, r.A} {
		c.Use()
		wd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		got, err := filepath.EvalSymlinks(wd)
		if err != nil {
			t.Fatal(err)
		}
		want, err := filepath.EvalSymlinks(c.Dir)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s: folder = %s, want %s", c.Name, got, want)
		}
		if home := paths.FromOS().Home(); home != c.Home {
			t.Errorf("%s: home = %s, want %s", c.Name, home, c.Home)
		}
		out, err := exec.Command("git", "config", "user.name").Output()
		if err != nil || strings.TrimSpace(string(out)) != c.Name {
			t.Errorf("%s: user.name = %q, %v", c.Name, out, err)
		}
	}
}

func TestMachineSettingsDoNotLeak(t *testing.T) {
	host := t.TempDir()
	config := filepath.Join(host, ".gitconfig")
	if err := os.WriteFile(config, []byte("[user]\n\tname = host\n[core]\n\tautocrlf = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"HOME": host, "USERPROFILE": host, "GIT_CONFIG_GLOBAL": config,
		"GIT_DIR": filepath.Join(host, "missing"), "GIT_AUTHOR_NAME": "host",
		"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "core.autocrlf", "GIT_CONFIG_VALUE_0": "true",
		"XDG_CONFIG_HOME": host, "AGENT_CONFIG_X": "1",
		"LC_ALL": "de_DE.UTF-8", "LANGUAGE": "de",
	} {
		t.Setenv(name, value)
	}

	r := New(t)
	text := "one\ntwo\n"
	r.A.Write("a.md", text)
	r.A.Commit("a")
	if author := r.A.Git("log", "-1", "--format=%an"); author != "ana" {
		t.Errorf("author = %q", author)
	}
	r.A.Git("push", "-q")
	r.B.Git("pull", "-q")
	if got := r.B.Read("a.md"); got != text {
		t.Errorf("B reads %q, want %q", got, text)
	}
	if got := r.A.Git("config", "core.autocrlf"); got != "false" {
		t.Errorf("core.autocrlf = %q", got)
	}
	for _, kv := range r.A.Env() {
		name, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(name) {
		case "XDG_CONFIG_HOME", "AGENT_CONFIG_X", "GIT_DIR":
			t.Errorf("Env has %s", kv)
		case "LC_ALL":
			if kv != "LC_ALL=C" {
				t.Errorf("Env has %s", kv)
			}
		}
	}
}

func TestNoNetworkThroughGit(t *testing.T) {
	r := New(t)
	for _, remote := range []string{"https://example.invalid/x.git", "ssh://example.invalid/x.git"} {
		out, err := r.A.TryGit("ls-remote", remote)
		if err == nil || !strings.Contains(out, "not allowed") {
			t.Errorf("ls-remote %s: err = %v, output %q", remote, err, out)
		}
	}
}

func TestStaysInTheTempFolder(t *testing.T) {
	r := New(t)
	r.A.Git("init", "-q", filepath.Dir(r.Remote)) // a repository around both machines
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	cmd.Dir, cmd.Env = filepath.Dir(r.A.Dir), r.A.Env()
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Errorf("repository found outside the clone: %s", out)
	}
	top, err := os.Stat(r.A.Git("rev-parse", "--show-toplevel"))
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.Stat(r.A.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(top, dir) {
		t.Errorf("toplevel is not %s", r.A.Dir)
	}
}

func TestFileURL(t *testing.T) {
	for path, want := range map[string]string{"/tmp/a b": "file:///tmp/a%20b", "C:/x": "file:///C:/x"} {
		if got := fileURL(path); got != want {
			t.Errorf("fileURL(%q) = %q, want %q", path, got, want)
		}
	}
}

// importsThisPackage parses the imports of src and reports whether this package is one of them.
func importsThisPackage(filename string, src any) (bool, error) {
	f, err := parser.ParseFile(token.NewFileSet(), filename, src, parser.ImportsOnly)
	if err != nil {
		return false, err
	}
	for _, imp := range f.Imports {
		if path, err := strconv.Unquote(imp.Path.Value); err == nil && path == "github.com/elvisgastelum/agent-config/internal/planrepotest" {
			return true, nil
		}
	}
	return false, nil
}

func TestOnlyTestsImportThisPackage(t *testing.T) {
	bad := "package x\n\nimport p \"github.com/elvisgastelum/agent-config/internal/planrepotest\"\n"
	if hit, err := importsThisPackage("bad.go", bad); err != nil || !hit {
		t.Errorf("bad source: hit = %v, err = %v", hit, err)
	}

	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(root)
		if parent == root {
			t.Fatal("go.mod not found")
		}
		root = parent
	}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if name == "testdata" || (path != root && strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		hit, err := importsThisPackage(path, nil)
		if hit {
			t.Errorf("non-test file imports planrepotest: %s", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
