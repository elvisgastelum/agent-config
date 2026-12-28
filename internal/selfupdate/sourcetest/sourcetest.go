// Package sourcetest makes a small git repository that builds like agent-config, so that tests can
// build agi from a branch without the network. Tests only.
package sourcetest

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/paths"
)

// Branch is the branch a new Repo has beside main.
const Branch = "feat/x"

// files is an agi that knows --version and install. install writes its arguments to $HOME/ran.
var files = map[string]string{
	"go.mod": "module github.com/elvisgastelum/agent-config\n\ngo 1.21\n",
	"internal/version/version.go": `package version

var Version, Line = "unset", "unset"

func ReleaseLine() string {
	return Line
}
`,
	"cmd/agi/main.go": `package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/version"
)

func main() {
	args := strings.Join(os.Args[1:], " ")
	if args == "--version" {
		fmt.Println(version.Version)
		return
	}
	home := os.Getenv("HOME")
	if err := os.WriteFile(filepath.Join(home, "ran"), []byte(version.Version+" "+version.Line+" "+args), 0o644); err != nil {
		panic(err)
	}
}
`,
}

// Repo is a git repository with v0.34.0 tagged on main and one more commit on Branch, which is
// checked out.
type Repo struct {
	Dir string
	env []string
}

// New makes a Repo in a temporary folder.
func New(t testing.TB) Repo {
	t.Helper()
	dir := t.TempDir()
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	r := Repo{Dir: dir}
	for k, v := range Env(t, dir) {
		r.env = append(r.env, k+"="+v)
	}
	r.Git(t, "init", "--quiet", "--initial-branch=main")
	for name, content := range files {
		r.Write(t, name, content)
	}
	r.Save(t)
	r.Git(t, "tag", "v0.34.0")
	r.Git(t, "switch", "--quiet", "--create", Branch)
	r.Write(t, "README.md", "one\n")
	r.Save(t)
	return r
}

// Write writes a file of the working tree.
func (r Repo) Write(t testing.TB, name, content string) {
	t.Helper()
	path := filepath.Join(r.Dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Save commits the whole working tree and returns the hash.
func (r Repo) Save(t testing.TB) string {
	t.Helper()
	r.Git(t, "add", "--all")
	r.Git(t, "commit", "--quiet", "--allow-empty", "--message=change")
	return r.Head(t)
}

// Head is the hash of the checked out commit.
func (r Repo) Head(t testing.TB) string {
	t.Helper()
	return r.Git(t, "rev-parse", "HEAD")
}

// Git runs git in the repository and returns its trimmed output.
func (r Repo) Git(t testing.TB, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = r.Dir, r.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// Env is this process's environment with home as the home folder, no user or system git settings and
// no variable that points git or agent-config elsewhere. Go keeps its real caches and does not
// download anything.
func Env(t testing.TB, home string) map[string]string {
	t.Helper()
	out, err := exec.Command("go", "env", "-json", "GOROOT", "GOCACHE", "GOMODCACHE", "GOPATH").Output()
	if err != nil {
		t.Fatalf("go env: %v", err)
	}
	var goEnv map[string]string
	if err := json.Unmarshal(out, &goEnv); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for _, kv := range paths.FromOS().Environ() {
		k, v, _ := strings.Cut(kv, "=")
		upper := strings.ToUpper(k)
		skip := k == ""
		for _, prefix := range []string{"GIT_", "XDG_", "AGENT_CONFIG_", "AGI_", "MODEL_LADDER_", "CLAUDE", "CODEX_", "OPENCODE_", "PI_"} {
			skip = skip || strings.HasPrefix(upper, prefix)
		}
		if !skip {
			env[k] = v
		}
	}
	for k, v := range goEnv {
		if k != "GOROOT" {
			env[k] = v
		}
	}
	env["GOPROXY"], env["GOTOOLCHAIN"] = "off", "local"
	env["HOME"], env["USERPROFILE"] = home, home
	// As in selfupdatetest: go counts nothing in home, which the test deletes.
	env["TEST_TELEMETRY_DIR"] = filepath.Join(os.Args[0], "none")
	env["GIT_CONFIG_GLOBAL"], env["GIT_CONFIG_NOSYSTEM"] = os.DevNull, "1"
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		env["GIT_"+who+"_NAME"], env["GIT_"+who+"_EMAIL"] = "Test", "test@example.com"
	}
	return env
}

// GoBinary is the real go command, never a version manager's shim, which would set itself up again in
// a temporary home.
func GoBinary(t testing.TB) string {
	t.Helper()
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatalf("go env GOROOT: %v", err)
	}
	path, err := exec.LookPath(filepath.Join(strings.TrimSpace(string(out)), "bin", "go"))
	if err != nil {
		t.Fatal(err)
	}
	return path
}
