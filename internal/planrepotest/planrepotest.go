// Package planrepotest gives a test one bare git remote and two clones of it, each on its own
// pretend machine, for tests of work that is shared through git.
package planrepotest

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/paths"
)

// Repo is a bare remote and its two clones.
type Repo struct {
	Remote string // path of the bare repository
	A, B   *Clone
}

// Clone is one pretend machine and its clone of the remote. Its methods stop the test that called
// New when they fail, so call them from that test only, not from a subtest or another goroutine.
// Env and TryGit stop no test and may be called anywhere.
type Clone struct {
	Name, Dir, Home string // Name is also the git user.name

	t *testing.T
}

// New makes the remote and both clones, and skips the test when git is not installed. It changes
// the process environment and folder, so tests using it cannot run in parallel. The test starts
// on machine A. The remote starts with one empty commit on main.
func New(t *testing.T) *Repo {
	t.Helper()
	return Prepared(t, "new", func(*Repo) {})
}

// Prepared is New, and prepare has then done more with the two machines. The first test of a process that asks for
// name runs git for all of it; the others get a copy of the files, which takes a fraction of the time.
func Prepared(t *testing.T, name string, prepare func(r *Repo)) *Repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	// Resolve links and short names, so paths match what git reports.
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	isolate(t, base)
	bare := filepath.Join(base, "remote.git")
	r := &Repo{Remote: bare, A: machine(t, base, "ana", bare), B: machine(t, base, "ben", bare)}
	if s := snapshots[name]; s != nil {
		s.restore(t, base)
		r.A.Use()
		return r
	}
	r.A.Git("init", "-q", "--bare", "-b", "main", r.Remote)
	r.A.Git("clone", "-q", r.URL(), ".") // into the still empty clone folder
	r.A.Git("commit", "-q", "--allow-empty", "-m", "start")
	r.A.Git("push", "-q", "-u", "origin", "main")
	r.B.Git("clone", "-q", r.URL(), ".")
	r.A.Use()
	prepare(r)
	r.A.Use()
	snapshots[name] = capture(t, base)
	return r
}

// URL is the file URL of the remote, which the clones use as origin.
func (r *Repo) URL() string { return fileURL(r.Remote) }

func fileURL(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path // a Windows drive letter
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

// isolate removes the settings of the real machine for the rest of the test.
func isolate(t *testing.T, base string) {
	t.Helper()
	for _, kv := range paths.FromOS().Environ() {
		name, _, _ := strings.Cut(kv, "=")
		upper := strings.ToUpper(name)
		if name == "" || !(strings.HasPrefix(upper, "GIT_") || strings.HasPrefix(upper, "AGENT_CONFIG_") ||
			strings.HasPrefix(upper, paths.LegacySettingPrefix) || upper == "EMAIL" || upper == "SSH_ASKPASS" ||
			slices.Contains(paths.PathEnvVars, upper)) {
			continue
		}
		t.Setenv(name, "") // restores it after the test
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_ATTR_NOSYSTEM", "1")
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file") // no https or ssh, so git reaches no network
	t.Setenv("GIT_CEILING_DIRECTORIES", base)
	t.Setenv("LC_ALL", "C") // git's messages in English
	t.Setenv("LANGUAGE", "")
}

// gitConfig is the global config of a machine. longpaths is for the deep temp folders of Windows. gc and
// maintenance are off: background work would race the removal of the temp folder. The last section leads
// PlanRemote to the bare remote.
const gitConfig = "[user]\n\tname = %s\n\temail = %s@example.com\n" +
	"[core]\n\tautocrlf = false\n\tlongpaths = true\n[init]\n\tdefaultBranch = main\n" +
	"[commit]\n\tgpgsign = false\n[tag]\n\tgpgsign = false\n" +
	"[gc]\n\tauto = 0\n[maintenance]\n\tauto = false\n" +
	"[url \"%s\"]\n\tinsteadOf = " + PlanRemote + "\n"

// machine makes the folders and git config of one pretend machine.
func machine(t *testing.T, base, name, bare string) *Clone {
	t.Helper()
	root := filepath.Join(base, name)
	c := &Clone{Name: name, Dir: filepath.Join(root, "plans"), Home: filepath.Join(root, "home"), t: t}
	for _, dir := range []string{c.Dir, c.Home} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	config := fmt.Sprintf(gitConfig, name, name, fileURL(bare))
	if err := os.WriteFile(filepath.Join(c.Home, ".gitconfig"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	return c
}

// vars are the environment variables that differ between the machines.
func (c *Clone) vars() [][2]string {
	return [][2]string{
		{"HOME", c.Home}, {"USERPROFILE", c.Home},
		{"GIT_CONFIG_GLOBAL", filepath.Join(c.Home, ".gitconfig")},
	}
}

// Use makes the test process act on this machine.
func (c *Clone) Use() {
	c.t.Helper()
	for _, v := range c.vars() {
		c.t.Setenv(v[0], v[1])
	}
	c.t.Chdir(c.Dir)
}

// Env is the environment of this machine for a child process, whichever machine is in use.
func (c *Clone) Env() []string {
	vars := c.vars()
	env := slices.DeleteFunc(paths.FromOS().Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.ContainsFunc(vars, func(v [2]string) bool { return strings.EqualFold(v[0], name) })
	})
	for _, v := range vars {
		env = append(env, v[0]+"="+v[1])
	}
	return env
}

// TryGit runs git in the clone and returns its output.
func (c *Clone) TryGit(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = c.Dir, c.Env()
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		err = fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, text)
	}
	return text, err
}

// Git is TryGit, but stops the test when git fails.
func (c *Clone) Git(args ...string) string {
	c.t.Helper()
	out, err := c.TryGit(args...)
	if err != nil {
		c.t.Fatalf("%s: %v", c.Name, err)
	}
	return out
}

// path is the file name, a slash path, inside the clone.
func (c *Clone) path(name string) string {
	c.t.Helper()
	local := filepath.FromSlash(name)
	if !filepath.IsLocal(local) {
		c.t.Fatalf("%q leaves the clone", name)
	}
	return filepath.Join(c.Dir, local)
}

// Write writes a file in the clone and makes its folders.
func (c *Clone) Write(name, text string) {
	c.t.Helper()
	path := c.path(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		c.t.Fatal(err)
	}
}

// Read returns the text of a file in the clone.
func (c *Clone) Read(name string) string {
	c.t.Helper()
	data, err := os.ReadFile(c.path(name))
	if err != nil {
		c.t.Fatal(err)
	}
	return string(data)
}

// Commit commits every change in the clone.
func (c *Clone) Commit(message string) {
	c.t.Helper()
	c.Git("add", "-A")
	c.Git("commit", "-q", "-m", message)
}
