package planrepo

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestNameProblem(t *testing.T) {
	for _, name := range []string{
		"plan-repo.json", "T1.md", ".gitattributes", ".github", "git", "git~", "console.md", "com.md", "COM10",
		"nul-1.md", "équipe", "計画.md", " leading", "a b.md", "auxiliary", ".hidden",
	} {
		if problem := nameProblem(name); problem != "" {
			t.Errorf("%q %s", name, problem)
		}
	}
	for _, name := range []string{
		"", ".", "..", ".git", ".GIT", ".gIt", "git~1", "GIT~2", ".gitignore", ".GitIgnore", ".git ", ".git.", ".g\u200cit", "\ufeff.git", ".git::$INDEX_ALLOCATION",
		"a:b", `a\b`, `..\x`, "C:", "a*", "a?", "a|b", "a<b", "a>b", `a"b`, "a\nb", "a\x1b[31m", "a\x7f", "a\u202eb", "a\u2028b",
		"con", "CON", "Nul.md", "aux.tar.gz", "com1", "LPT9.txt", "com¹", "prn .md", "CONIN$", "conout$.md", "trailing.", "trailing ", "\xff",
		strings.Repeat("a", 256),
	} {
		if nameProblem(name) == "" {
			t.Errorf("%q is accepted", name)
		}
	}
}

func TestTreeCheck(t *testing.T) {
	file := func(size int64) []string { return []string{"100644", "blob", "id", strconv.FormatInt(size, 10)} }
	folder := []string{"040000", "tree", "id", "-"}
	type entry struct {
		meta []string
		path string
	}
	for name, c := range map[string]struct {
		entries []entry
		want    string // of the last entry
	}{
		"plain":                {[]entry{{folder, "a"}, {file(1), "a/b"}, {folder, "b"}, {file(1), "b/b"}}, ""},
		"program":              {[]entry{{[]string{"100755", "blob", "id", "1"}, "run.sh"}}, ""},
		"link":                 {[]entry{{[]string{"120000", "blob", "id", "1"}, "a"}}, "symbolic link"},
		"submodule":            {[]entry{{[]string{"160000", "commit", "id", "-"}, "a"}}, "submodule"},
		"mode":                 {[]entry{{[]string{"100600", "blob", "id", "1"}, "a"}}, "file mode"},
		"short line":           {[]entry{{nil, "a"}}, "cannot read"},
		"folders in two cases": {[]entry{{folder, "Plans"}, {file(1), "Plans/a"}, {folder, "plans"}}, `same name as "Plans"`},
		"twice":                {[]entry{{file(1), "a"}, {file(1), "a"}}, "same name"},
		"accent in two forms":  {[]entry{{file(1), "\u00e9"}, {file(1), "e\u0301"}}, "same name"},
		"long s":               {[]entry{{file(1), "s"}, {file(1), "\u017f"}}, "same name"},
		"large":                {[]entry{{file(maxFileSize), "a"}, {file(maxFileSize + 1), "b"}}, "larger than 10 MiB"},
		"no size":              {[]entry{{[]string{"100644", "blob", "id", "-"}, "a"}}, "no size"},
		"deep":                 {[]entry{{file(1), strings.Repeat("a/", 200) + "a"}}, "longer than 400"},
		"slash in a name":      {[]entry{{file(1), "../x"}}, "does not have"},
		"last part":            {[]entry{{folder, "a"}, {file(1), "a/.."}}, "leaves its folder"},
	} {
		t.Run(name, func(t *testing.T) {
			tree := newTreeCheck()
			for i, e := range c.entries {
				got := tree.add(e.meta, e.path)
				if i < len(c.entries)-1 {
					if got != "" {
						t.Fatalf("%q %s", e.path, got)
					}
				} else if got != "" != (c.want != "") || !strings.Contains(got, c.want) {
					t.Errorf("%q %q, want %q", e.path, got, c.want)
				}
			}
		})
	}
	total, names := newTreeCheck(), newTreeCheck()
	var totalProblem, namesProblem string
	for i := range maxTreeNames + 1 {
		path := fmt.Sprintf("%06d", i)
		if totalProblem == "" {
			totalProblem = total.add(file(maxFileSize), path)
		}
		namesProblem = names.add(file(0), path)
	}
	if !strings.Contains(totalProblem, "all files together") || !strings.Contains(namesProblem, "number of files") {
		t.Errorf("%q, %q", totalProblem, namesProblem)
	}
}

func testClone(t *testing.T) *Clone {
	t.Helper()
	c, err := locate(t.TempDir(), "https://git.example.com/team/plans.git", "app")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(c.Root, ".git", "objects", "info"), 0o755); err != nil {
		t.Fatal(err)
	}
	return c
}

const goodConfig = "[core]\n\trepositoryformatversion = 0\n\tfilemode = true\n\tbare = false\n\tlogallrefupdates = true\n\tignorecase = true\n\tprecomposeunicode = true\n" +
	"[user]\n\tname = Ana B.\n[remote \"origin\"]\n\turl = git@git.example.com:team/plans.git\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n" +
	"[branch \"team/main\"]\n\tremote = origin\n\tmerge = refs/heads/team/main\n"

func TestOrigin(t *testing.T) {
	c := testClone(t)
	file := filepath.Join(c.Root, ".git", "config")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(goodConfig)
	if o, err := c.origin(); err != nil || o.url != "git@git.example.com:team/plans.git" || o.branch != "team/main" {
		t.Fatalf("%+v, %v", o, err)
	}
	if err := c.Check(); err != nil {
		t.Fatal(err)
	}
	for name, added := range map[string]string{
		"ssh command":        "[core]\n\tsshCommand = secret-program\n",
		"fsmonitor":          "[core]\n\tfsmonitor = secret-program\n",
		"git proxy":          "[core]\n\tgitProxy = secret-program\n",
		"hooks path":         "[core]\n\thooksPath = /secret-program\n",
		"work tree":          "[core]\n\tworktree = /\n",
		"attributes file":    "[core]\n\tattributesFile = /secret-program\n",
		"editor":             "[core]\n\teditor = secret-program\n",
		"include":            "[include]\n\tpath = /secret-program\n",
		"conditional":        "[includeIf \"gitdir:/\"]\n\tpath = /secret-program\n",
		"http proxy":         "[http]\n\tproxy = http://secret-program\n",
		"credential helper":  "[credential]\n\thelper = secret-program\n",
		"rewrite":            "[url \"ext::sh\"]\n\tinsteadOf = https://\n",
		"filter":             "[filter \"x\"]\n\tsmudge = secret-program\n",
		"merge driver":       "[merge \"x\"]\n\tdriver = secret-program\n",
		"hook":               "[hook \"x\"]\n\tcommand = secret-program\n",
		"gpg":                "[gpg]\n\tprogram = secret-program\n",
		"alias":              "[alias]\n\tstatus = !secret-program\n",
		"protocol":           "[protocol]\n\tallow = always\n",
		"extension":          "[extensions]\n\tworktreeConfig = true\n",
		"second URL":         "[remote \"origin\"]\n\turl = https://git.example.com/team/plans\n",
		"push URL":           "[remote \"origin\"]\n\tpushurl = https://secret-program/x\n",
		"upload pack":        "[remote \"origin\"]\n\tuploadpack = secret-program\n",
		"remote helper":      "[remote \"origin\"]\n\tvcs = ext\n",
		"other remote":       "[remote \"other\"]\n\turl = https://secret-program/x\n",
		"merge options":      "[branch \"team/main\"]\n\tmergeOptions = -s secret-program\n",
		"second branch":      "[branch \"x\"]\n\tmerge = refs/heads/x\n",
		"branch name":        "[branch \"--x\"]\n",
		"key on the header":  "[core] sshCommand = secret-program\n",
		"key without value":  "[core]\n\tbare\n",
		"continued line":     "[user]\n\temail = x\\\n",
		"quoted value":       "[user]\n\temail = \"x\"\n",
		"comment":            "# secret-program\n",
		"carriage return":    "[core]\r\n\tsshCommand = secret-program\r\n",
		"case of the header": "[CORE]\n\tsshCommand = secret-program\n",
	} {
		write(goodConfig + added)
		if err := c.Check(); err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), "secret-program") {
			t.Errorf("%s: the error repeats the value: %v", name, err)
		}
	}
	for _, url := range []string{
		"file:///tmp/x", "/tmp/x", "../x", "C:/x", "ext::sh -c x", "http://git.example.com/team/plans.git", "git://git.example.com/team/plans.git",
		"https://user:pass@git.example.com/team/plans.git", "https://git.example.com/team/other.git", "https://evil.example.com/team/plans.git", "-x:team/plans",
	} {
		write(strings.Replace(goodConfig, "git@git.example.com:team/plans.git", url, 1))
		if err := c.Check(); err == nil {
			t.Errorf("remote %s: accepted", url)
		} else if strings.Contains(err.Error(), "pass") {
			t.Errorf("the error repeats a password: %v", err)
		}
	}
	write("")
	if c.Check() == nil {
		t.Error("an empty config was accepted")
	}

	write(goodConfig)
	for _, name := range elsewhere {
		path := filepath.Join(c.Root, ".git", filepath.FromSlash(name))
		if err := os.WriteFile(path, []byte("/elsewhere\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := c.Check(); err == nil || !strings.Contains(err.Error(), "out of the clone") {
			t.Errorf("%s: %v", name, err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Check(); err != nil {
		t.Error(err)
	}
}

func TestCheckFiles(t *testing.T) {
	c := testClone(t)
	put := func(name string) string {
		t.Helper()
		path := filepath.Join(c.Root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	put("plans/12-2026/x/plan.json")
	if err := c.checkFiles(); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Dir(put("plans/12-2026/x/.git/config"))
	if err := c.checkFiles(); err == nil || !strings.Contains(err.Error(), "git repository inside") {
		t.Errorf("a repository inside: %v", err)
	}
	if err := os.RemoveAll(inner); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(c.Plans, "12-2026", "x", "tickets")); err != nil {
		t.Skip("no symlinks here")
	}
	if err := c.checkFiles(); err == nil || !strings.Contains(err.Error(), "tickets is a link") {
		t.Errorf("a link: %v", err)
	}
}

func TestGitEnv(t *testing.T) {
	c := testClone(t)
	environ := []string{
		"HOME=/h", "GIT_SSH_COMMAND=ssh -i k", "GIT_CONFIG_GLOBAL=/g", "GIT_CONFIG_COUNT=1", "GIT_AUTHOR_NAME=a",
		"GIT_DIR=/other", "git_work_tree=/other", "GIT_INDEX_FILE=/other", "GIT_CONFIG_PARAMETERS='a.b=c'", "GIT_CONFIG=/x", "GIT_EXTERNAL_DIFF=x",
		"GIT_TEMPLATE_DIR=/x", "GIT_EDITOR=vi", "GIT_ATTR_SOURCE=x", "GIT_PROTOCOL_FROM_USER=1", "GIT_TERMINAL_PROMPT=1",
	}
	get := func(env []string, name string) (values []string) {
		for _, kv := range env {
			if k, v, _ := strings.Cut(kv, "="); strings.EqualFold(k, name) {
				values = append(values, v)
			}
		}
		return values
	}
	want := func(what string, env []string, name string, values ...string) {
		t.Helper()
		if got := get(env, name); !slices.Equal(got, values) {
			t.Errorf("%s: %s = %q, want %q", what, name, got, values)
		}
	}
	env := c.gitEnv(environ, remote)
	want("remote", env, "GIT_ALLOW_PROTOCOL", "https:ssh")
	want("remote", env, "GIT_TERMINAL_PROMPT", "0")
	want("remote", env, "GIT_DIR", filepath.Join(c.Root, ".git"))
	want("remote", env, "GIT_WORK_TREE", c.Root)
	want("remote", env, "GIT_EDITOR", ":")
	for _, kept := range []string{"HOME=/h", "GIT_SSH_COMMAND=ssh -i k", "GIT_CONFIG_GLOBAL=/g", "GIT_CONFIG_COUNT=1", "GIT_AUTHOR_NAME=a"} {
		if !slices.Contains(env, kept) {
			t.Errorf("%s is lost", kept)
		}
	}
	for _, name := range []string{"GIT_INDEX_FILE", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG", "GIT_EXTERNAL_DIFF", "GIT_TEMPLATE_DIR", "GIT_ATTR_SOURCE", "GIT_PROTOCOL_FROM_USER"} {
		want("remote", env, name)
	}
	want("local", c.gitEnv(environ, local), "GIT_ALLOW_PROTOCOL", "")
	want("asking", c.gitEnv(environ, remoteAsking), "GIT_TERMINAL_PROMPT", "1")
	want("making", c.gitEnv(environ, making), "GIT_DIR")
	want("less allowed", c.gitEnv([]string{"GIT_ALLOW_PROTOCOL=file:ssh"}, remote), "GIT_ALLOW_PROTOCOL", "ssh")
}

func TestGitTooOld(t *testing.T) {
	for version, old := range map[string]bool{
		"git version 2.56.1\n": false, "git version 2.39.5 (Apple Git-154)": false, "git version 2.45.1.windows.1": false,
		"git version 2.34.1": false, "git version 3.0.0": false, "git version 2.33.9": true, "git version 1.99": true, "": true, "hub": true,
	} {
		if err := gitTooOld(version); (err != nil) != old {
			t.Errorf("%q: %v", version, err)
		}
	}
}

func TestEndpoint(t *testing.T) {
	const plain = "git.example.com/team/plans"
	for remote, want := range map[string]string{
		"https://git.example.com/team/plans.git": plain, "git@git.example.com:team/plans.git": plain, "ssh://git@git.example.com/team/plans": plain,
		"https://git.example.com:443/team/plans": plain, "ssh://git@git.example.com:22/team/plans": plain,
		"https://git.example.com:8443/team/plans": "git.example.com:8443/team/plans", "ssh://git@git.example.com:443/team/plans": "git.example.com:443/team/plans",
	} {
		if got := endpoint(remote); got != want {
			t.Errorf("endpoint(%s) = %s, want %s", remote, got, want)
		}
	}
}

func TestAsk(t *testing.T) {
	for answer, want := range map[string]bool{"y\n": true, "YES\r\n": true, "yes": true, "\n": false, "": false, "n\n": false, "yep\n": false} {
		var out strings.Builder
		if got, err := askOn(strings.NewReader(answer), &out)("Use it?"); err != nil || got != want || !strings.Contains(out.String(), "Use it? [y/N]") {
			t.Errorf("%q: %v, %v, %q", answer, got, err, out.String())
		}
	}
	if !inAgentShell([]string{"A=1", "CLAUDECODE=1"}) || inAgentShell([]string{"A=1", "CLAUDECODE="}) {
		t.Error("the shell of an agent is not told apart")
	}
	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if AskInTerminal(in, in, nil) != nil {
		t.Error("asks without a terminal")
	}
}
