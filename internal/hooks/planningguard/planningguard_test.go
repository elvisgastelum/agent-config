package planningguard

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/hookfixtures"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

// hostOf is the host a recorded run had: its environment (sandbox placeholder expanded) plus
// this process's PATH, which the recording leaves out and git needs, and the process cwd.
func hostOf(env map[string]string, sandbox string) Host {
	return Host{
		Environ: func() []string {
			return append(hookfixtures.ExpandEnv(env, sandbox), "PATH="+paths.FromOS().Var("PATH"))
		},
		Getwd: os.Getwd,
	}
}

// decodeArgs decodes a recorded argument list after replacing the sandbox placeholder.
func decodeArgs(t *testing.T, raw json.RawMessage, sandbox string) []json.RawMessage {
	t.Helper()
	var args []json.RawMessage
	// The sandbox is a temp path, so it needs no JSON escaping.
	if err := json.Unmarshal([]byte(hookfixtures.Expand(string(raw), sandbox)), &args); err != nil {
		t.Fatal(err)
	}
	return args
}

func decodeString(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func decodeInput(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	v, ok := parseJSON(raw)
	if !ok {
		t.Fatalf("input %s is not JSON", raw)
	}
	return v
}

// denyAll is the test's own rule: it denies every call.
func denyAll(*Guard, any) string { return "this call is denied." }

// TestRecordedCases replays every case of tests/planning-guard.test.ts recorded in
// testdata/hooks/planning-guard.json: each exported call against its Go function, and each hook
// run (every spawn and plain-JSON decide) through Run.
func TestRecordedCases(t *testing.T) {
	dir, err := hookfixtures.Dir()
	if err != nil {
		t.Fatal(err)
	}
	suite, err := hookfixtures.Load(dir, Name)
	if err != nil {
		t.Fatal(err)
	}
	src, err := hookfixtures.LoadSource(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(suite.Cases) != src.Cases[Name] || len(suite.Cases) != 317 {
		t.Fatalf("%d cases, source.json says %d, the ticket 317", len(suite.Cases), src.Cases[Name])
	}
	over, err := hookfixtures.LoadOverrides(dir, Name)
	if err != nil {
		t.Fatal(err)
	}
	hooks, used := 0, map[string]bool{}
	for _, c := range suite.Cases {
		t.Run(c.Name, func(t *testing.T) {
			sandbox := hookfixtures.Sandbox(t, dir, c.Tree)
			o, overridden := over[c.Name]
			used[c.Name] = overridden
			detail := ""
			if overridden {
				detail = o.Detail
			}
			if c.Kind == hookfixtures.KindCall {
				checkCall(t, c, sandbox, detail)
			}
			if c.Hook != nil {
				hooks++
				checkHook(t, c.Hook, sandbox, detail)
			}
		})
	}
	if hooks != 248 {
		t.Errorf("%d hook runs replayed, want 248", hooks)
	}
	for name := range over {
		if _, exists := used[name]; !exists {
			t.Errorf("override names the case %q, which does not exist", name)
		}
	}
}

// denyOutput is what the hook prints to deny with BlockMessage(detail).
func denyOutput(detail string) string {
	var out bytes.Buffer
	WriteDeny(&out, BlockMessage(detail))
	return out.String()
}

func checkCall(t *testing.T, c hookfixtures.Case, sandbox, override string) {
	t.Helper()
	t.Chdir(hookfixtures.Expand(c.Cwd, sandbox))
	g := New(hostOf(c.Env, sandbox))
	args := decodeArgs(t, c.Args, sandbox)
	var got string
	switch c.Func {
	case "blockMessage":
		got = BlockMessage(decodeString(t, args[0]))
	case "writerAgentDetail":
		got = WriterAgentDetail(decodeString(t, args[0]))
	case "t3LaunchDetail":
		got = T3LaunchDetail(decodeString(t, args[0]))
	case "repoRoot":
		got = g.RepoRoot(decodeString(t, args[0]))
	case "fileWriteRule":
		got = FileWriteRule(g, decodeInput(t, args[0]))
	case "writerAgentRule":
		got = WriterAgentRule(g, decodeInput(t, args[0]))
	case "decide":
		rules := Rules
		if len(args) > 1 {
			var fns []map[string]string
			if json.Unmarshal(args[1], &fns) != nil || len(fns) != 1 || fns[0]["$function"] != "denyAll" {
				t.Fatalf("unknown rules %s", args[1])
			}
			rules = []Rule{denyAll}
		}
		got, _ = g.Decide(decodeInput(t, args[0]), rules)
	default:
		t.Fatalf("no Go port for call %s", c.Func)
	}
	if c.Throws != "" {
		t.Fatalf("%s: recorded throw %q", c.Src, c.Throws)
	}
	want := ""
	if !c.IsUndefined() {
		s, ok := c.ResultString()
		if !ok {
			t.Fatalf("%s: result %s is not a string", c.Src, c.Result)
		}
		want = hookfixtures.Expand(s, sandbox)
	}
	if override != "" {
		if c.Func != "decide" {
			t.Fatalf("override on %s: only decide calls can change", c.Func)
		}
		if want == BlockMessage(override) {
			t.Fatalf("override %q: the recorded result already is that", override)
		}
		want = BlockMessage(override)
	}
	if got != want {
		t.Errorf("%s: %s\ngot  %q\nwant %q", c.Src, c.Assert, got, want)
	}
}

func checkHook(t *testing.T, h *hookfixtures.HookRun, sandbox, override string) {
	t.Helper()
	t.Chdir(hookfixtures.Expand(h.Cwd, sandbox))
	var out bytes.Buffer
	code := Run(strings.NewReader(hookfixtures.Expand(h.Stdin, sandbox)), &out, hostOf(h.Env, sandbox))
	want := hookfixtures.Expand(h.Stdout, sandbox)
	if override != "" {
		if want == denyOutput(override) {
			t.Fatalf("override %q: the recorded output already is that", override)
		}
		want = denyOutput(override)
	}
	if code != h.ExitCode || out.String() != want || h.Stderr != "" {
		t.Errorf("hook run: code %d stdout %q\nwant code %d stdout %q stderr %q", code, out.String(), h.ExitCode, want, h.Stderr)
	}
}

// TestAgiCommands: while /planning runs, agi and agent-config pass for query, plan new, import,
// export and progress inside the current checkout, and for the read-only forms of the
// allow-list; the rest denies, as do wrappers, assignments and commands run by path.
func TestAgiCommands(t *testing.T) {
	root := gitRepo(t)
	cases := map[string]string{}
	for _, name := range []string{"agi", "agent-config"} {
		for want, list := range map[string][]string{
			"": {
				`query "SELECT 1"`, `plan new feat x "req"`, `plan export`,
				`plan export --plan x --out .plans/x/e.sqlite`, `plan import`, `plan progress`,
				`--json run query "select 1"`, `query --json "SELECT 1"`,
				`plan new feat x r --project .`, `query --project . "select 1"`, `plan export --project=.`,
				`query --plan 12-2026/x "SELECT * FROM tickets WHERE a > 1 -- #1"`,
				`query --plan x 'UPDATE t SET a = 1; -- $x'`, `plan new --help`, "query \"SELECT 1,\n  2\"", "query 'SELECT 1;\nSELECT 2'\n",
				`--version`, `--version --json`, `--help`, `-h`, `catalog`, `catalog --json`, `run --help`,
				`--project . run plan progress`, `run --project . plan progress`, `run --json query x`, `run plan --plan x progress`,
				`run plan progress --help`, `run plan new feat x "a -- b" --project=.`, `run plan new feat x r --prefix RAG`,
				`run find RAG-7K2MX`, `run find RAG-7K2MX --json`, `run inbox`, `inbox`, `run inbox --help`, `run plan progress --plan x --project .`, `plan --plan run progress`,
				`guide`, `guide run query`, `guide plan new`, `guide list`, `guide planning`,
			},
			// query and plan keep the write check's own detail.
			ShellWriteDetail: {
				`plan`, `plan --help`, `plan publish`, `plan publish --to origin`, `plan publish --help`,
				`plan bogus`, `plan delete x`, `plan export --out /tmp/x.sqlite`, `plan export --out=/tmp/x.sqlite`,
				`plan export --out src/x.sqlite`, `plan export --out .plans/../x.sqlite`,
				`plan export --out .plans/x/.git/config`, `plan export --out "~/x.sqlite"`, `--project "~" run query x`,
				`plan --out /tmp/x.sqlite export`, `plan -- publish`, `plan --plan`,
				`--project /tmp run plan progress`, `plan new feat x r --project /tmp`, `plan import --project=/tmp`,
				`query --project /tmp "UPDATE x"`, `query --project`,
				`--version run plan publish`, `--help run plan publish`, `--version run query --project /tmp x`,
				`--dry-run run plan progress`, `-- run plan publish`, `--version -- run plan publish`,
				`run -- plan progress`, `-- run plan progress`, `run --project /tmp plan progress`, `run --project=.plans/x query x`,
				`--project /tmp run query x`, `run --yes plan progress`, `run --version plan publish`, `run plan --plan new publish`,
				`run plan run publish`, `run plan New feat x r`, `run "plan" "publish"`,
				`run claim IPT-1`, `claim IPT-1`, `run claim --help`, `run mcp`, `run mcp --help`,
				`run plan compact`, `run plan move`, `run plan repo`, `run plan repo create`, `run plan repo connect`, `run plan repo allow-secret x`,
				`run plan --plan x repo create`, `run plan repo --help`, `--project . run plan repo create`,
				// inbox and progress only read, and only with their own options.
				`run inbox --bogus`, `run inbox --project /tmp`, `--project /tmp run inbox`, `run inbox -- x`, `run -- inbox`,
				`run inbox x`, `inbox x y`, `run inbox run`, `--json run inbox`, `run plan progress x`, `run plan --plan x progress y`,
				`run plan progress --out .plans/x`, `run plan progress --bogus`, `run plan --json progress`, `run plan --json new publish`, `run plan -h new publish`, `run plan --help new publish`, `run plan progress -- x`,
			},
			CLIDetail: {
				``, `install`, `install model-ladder`, `apply`, `i`, `uninstall`, `update`, `u`,
				`self-update`, `finish-upgrade`, `run fix-claude-code`, `status`, `doctor`,
				`config`, `bogus`, `--dry-run install`, `--runtime claude run plan progress`, `-- install`,
				`--version install`, `--version run hook x`, `run hook x --help`,
				`help`, `version`, `run`, `run install`, `run catalog --json`, `run run query x`, `run run plan publish`, `run -- hook x`,
				`run products add x`, `run products list --json --yes`, `run products list x`, `run sprint next`, `run company show --json`,
				`run sprint new`, `run sprint new 2026-01-05`, `run sprint roadmap`, `run sprint take 2026-07 T1`, `run sprint drop T1`, `run sprint remove 2026-07`,
				`run delegate edit x`, `run delegate --help`, `run hook planning-guard`, `run statusline`, `run fix-claude-code diagnose`,
				`run find RAG-7K2MX --project /tmp`, `--project /tmp run find RAG-7K2MX`, `catalog --yes`, `catalog --json=false`, `catalog x`, `status --json`, `doctor --json`, `config --json`, `run "query x"`,
				`run --runtime claude plan progress`, `"run plan progress"`,
				`guide --json`, `run guide`, `--project /tmp guide`, `guide --serve`, `guide --epub`, `guide --epub=x.epub`,
				// The write layer lets these pass; the allow-list does not.
				`-v`,
			},
			refused: {
				`$CMD`, `plan export --*/x`, `plan import *`, `query --project=? x`, `plan pub*`, `plan export --out ~/x.sqlite`,
				`plan export --out "$OUT"`, `--project ~ run query x`, `query "$SQL"`, `query "$(cat x)"`, `plan $SUB`,
				`query "a"b`, `query --plan="x" y`, `query \"x`, `query ''`, `query "x" #c`, `query "x">.plans/f`, `query x &`,
			},
		} {
			for _, a := range list {
				cases[strings.TrimSpace(name+" "+a)] = want
				if strings.HasPrefix(a, "plan") || strings.HasPrefix(a, "query") {
					cases[name+" run "+a] = want
				}
			}
		}
	}
	for want, list := range map[string][]string{
		"": {
			`agi run query "x" && agi run plan progress`, `agi run products list --json | head -5`, `agi run prd check a.md`,
			`agi run query x | cat`, `agi run query x|cat&&agi run plan progress`, `AGI run query x`,
			`agi run query "UPDATE t SET a = '' WHERE b = 'x'"`, `agi run query 'SELECT "a$"'`, `agi run query "SELECT 1" 2>&1 | head -5`,
			`agi run query "SELECT \"a\", '$.b' FROM t WHERE c != 1"`, `agi run query 'SELECT 1 -- ^a$'`, `agi run query "SELECT count(*) FROM t WHERE a>(SELECT max(b) FROM u)"`, `agi run query 'UPDATE t SET a = "${x:-y} $(z) {a,b}"'`,
			`agi run query "SELECT 1" > .plans/x/out.txt 2>/dev/null`,
			`agi run plan progress >>.plans/x/log`, `grep -n "agi run plan" src/a | head -5`,
			`agi guide run query | head -5`,
		},
		CLIDetail: {
			`agi run query x && agi install`, `agi run query x && agi run products add x`, `agi run catalog | cat`,
			`agi run prd new web pay`, `agi run prd remove PRD-WEB-001`,
		},
		ShellWriteDetail: {
			`agi run query "SELECT 1" && echo "<(echo " && agi run plan publish && echo ")"`, `agi run query "SELECT 1" && echo ">(echo " && touch src/evil && echo ")"`,
			`agi run query "SELECT 1" && echo ">(echo " > src/evil && echo ")"`, `echo "<(echo " && rm -rf src && echo ")"`,
			`agi run query x | agi run plan publish`, `agi run query x > /tmp/out`, `"agi" "run" "plan" 'publish'`, `agi guide > src/evil`},
		refused: {
			`agi install; ls`, `(agi install)`, `{ agi install; }`, `echo $(agi install)`, "echo `agi install`", `echo "$(cat <(touch src/evil))"`, "cat > .plans/x/a.md <<'EOF'\nthe plan\nEOF\nagi catalog", `agi catalog --json; ls`,
			`agi run query x; agi run plan export`, `(agi run plan progress)`, `echo $(agi run query x)`, `for x in a b; do agi run query "SELECT 1"; done`,
			`cd "$X" && agi run plan new feat x r`, `cd ~/x && agi run query "UPDATE t SET a=1"`,
			"agi run query \\\n  --plan x", "cat <<'EOF'\nx\nEOF\nagi run plan progress", "agi run query x\nagi run plan progress",
			"echo <<'EOF'\nrun agi run plan new\nEOF",
			`agi run query x || agi run plan progress`, `agi run query x & agi run plan progress`, `agi run query x |& cat`, `agi run query < x`,
			`if true; then agi run plan publish; fi`, `echo $(agi run plan publish)`, `a"g"i run pl\an publish;`, "ag\\\ni run plan publish",
			// Commands reviews found the splitter and the shell reading differently.
			`agi run plan export --plan $@ --out /tmp/x`, `agi run plan export --plan $* --out /tmp/x`,
			"agi run plan export --plan 2<<'EOF' --plan --out /tmp/x --plan x\nEOF",
			"agi run query --plan 2<<'EOF' --plan --project /other --plan x \"UPDATE plan SET request = 1\"\nEOF",
			"agi run plan --plan 2<<'E' --plan publish --plan 2<<'E' export --plan x\nE\nE",
			`agi run plan export --plan '' --out /tmp/x`, `agi run plan export --plan "" --out /tmp/x`, `agi run plan export --plan ''"" --out /tmp/x`,
			`cd .plans && agi run plan --plan '' publish --to '' --project new`,
			`agi run plan export --plan "2">.plans/f --out /tmp/x`, `agi run plan export --plan \2>.plans/f --out /tmp/x`,
			`agi run query --project {v}>.plans/f /tmp "UPDATE x"`, `agi run query --project >&2x /tmp "UPDATE x"`,
			`echo "$(agi run plan export --plan '' --out /tmp/x)"`, "agi run plan export --plan \"\\\n\" --out /tmp/x",
			`agi run query "SELECT 1" <<<x`, `agi run query "SELECT 1" &>.plans/f`, `agi run query --project >! . /tmp x`,
			`agi run plan export $"--out=/tmp/x"`, `agi run query $"--project=/tmp" "SELECT 1"`,
			`agi run plan export --plan {a}b,--plan=x,--out} /tmp/b`, "agi run plan export --ou{t.\\\n.t} /tmp/a", `echo "$(agi run plan export {--json,--out=/tmp/x})"`,
			"cat <<E\"O\"F\nx\nEOF\nagi run plan export --plan '' --out /tmp/c", "cat <<''\nx\n\nagi run plan publish", "cat <<< x\nagi run plan publish",
			"cd .plans && \\\nagi run plan export --plan x --ou?=/tmp/d", `cd .plans && agi run plan export --plan -- --plan=x --ou?=/tmp/d`,
			`echo "$(agi run plan export --*/x)"`, `echo "$(cd .plans/nope; agi run plan export --plan x --out e.sqlite)"`,
			"cat <<EOF\n$(cd .plans/nope; agi run plan export --plan x --out e.sqlite)\nEOF",
			"cd .plans/nope |\\\n| agi run plan export --plan x --out e.sqlite", "!\\\n cd .plans/nope && agi run plan export --plan x --out e.sqlite",
			`cd .plans/a/b\|& agi run plan export --plan x --out ../../e.sqlite`, `cd .plans/nope 2>.plans/\>& agi run plan export --plan x --out e.sqlite`,
			`cd .plans && agi run plan export --plan x 2>&1 --ou?=/abs/d`, `2>&1 agi run plan export --plan x --ou?=/abs/d`,
			`cd src && echo "$(agi run plan export --plan x --out .plans/e)"`, `cd .. && echo "$(agi run query --plan o --project other "SELECT 1")"`,
			`sh -c 'agi run query x';`, `find . -exec agi run query x \;`,
			`find . $"-delete"`, `git log $"--output=/tmp/x"`, `echo "$(find . $"-delete")"`,
			`echo "$(echo "$(cd .plans/nope; touch zz)")"`, "cat <<EOF\n$(cd .plans/nope; touch zz)\nEOF",
			"cat <<E\\OF\nx\nEOF\ntouch /tmp/f", "cat <<'E'OF\nx\nEOF\ntouch /tmp/f", "cat <<''\nx\n\ntouch /tmp/f",
			"cat <<<x\ntouch /tmp/f", "cat <<EOF\n\tEOF\necho '\nEOF\ntouch /tmp/f\necho ' '",
			`echo "$(find . {-delete,-ls})"`,
		},
		AgiCdDetail:                      {`cd .plans && agi run plan progress`, `agi run query x && cd src`, `cd src && agi run query x`, `agi run plan progress && cd src`},
		CdDetail:                         {`cd - && agi run plan progress`},
		EnvAssignDetail:                  {`FOO=1 agi run query x`, `GIT_DIR=/x agi run plan new feat x r`, `PATH=.plans agi run query x`},
		PathCommandDetail:                {`/usr/local/bin/agi run query x`, `.plans/agi run query x`, `./agi run plan progress`},
		NotAllowedDetail("model-ladder"): {`model-ladder run query x`},
		NotAllowedDetail("env"):          {`env FOO=1 agi run plan new feat x r`, `env agi run query x`},
		NotAllowedDetail("curl"):         {`agi run query x && echo "<(echo " && curl example.com && echo ")"`},
		NotAllowedDetail("sh"):           {`sh -c 'agi run query x'`},
		NotAllowedDetail("xargs"):        {`echo x | xargs agi run query`},
	} {
		for _, c := range list {
			cases[c] = want
		}
	}
	for command, want := range cases {
		// A guard remembers a cd or an agi call for its one command, so each case gets its own.
		if got := ShellWriteRule(New(testHost(root, nil)), bashInput(root, command)); got != want && (want != refused || !isRefused(got)) {
			t.Errorf("%q: got %q, want %q", command, got, want)
		}
	}
}

// TestAgiCommandsWindows: on Windows the agi names match in any case and with .exe.
func TestAgiCommandsWindows(t *testing.T) {
	setGOOS(t, "windows")
	root := gitRepo(t)
	g := New(testHost(root, nil))
	for command, want := range map[string]string{
		`agi.exe install`: CLIDetail, `AGI.EXE run plan publish`: ShellWriteDetail,
		`C:/bin/agent-config.exe update`: PathCommandDetail, `model-ladder.exe self-update`: NotAllowedDetail("model-ladder"),
		`agi.exe run plan export --out C:/x.sqlite`: ShellWriteDetail,
		`agi.exe run query x`:                       "", `AGI.EXE run plan progress`: "", `agi --project . run plan progress`: "",
		`agi run query --project /c/other x`: ShellWriteDetail,
		// An 8.3 short name is a plain word; a ~ the shell may expand is not.
		`agi run plan export --out .plans/LONGFI~1/x.sqlite`: "", `agi run query --plan LONGFI~1 x`: "",
		`agi run plan export --out ../LONGFI~1/x.sqlite`: ShellWriteDetail,
		`agi run query --project ~1 x`:                   refused, `agi run query --project=~1 x`: refused,
		`agi run query --project C:~1 x`: refused, `agi run query --project a~b x`: refused,
		`agi run query --project ~/x x`: refused, `AGENT~1.EXE run query x`: OpaqueShellDetail,
		`AGI~1.EXE run query x`: OpaqueShellDetail,
		// Unquoted, Git Bash drops the backslashes.
		`agi run plan export --out C:\repo\.plans\x.sqlite`: refused,
	} {
		if got := ShellWriteRule(g, bashInput(root, command)); got != want && (want != refused || !isRefused(got)) {
			t.Errorf("%q: got %q, want %q", command, got, want)
		}
	}
	setGOOS(t, "linux")
	g = New(testHost(root, nil)) // a Guard caches verdicts, so a new one reads the new OS
	if got := ShellWriteRule(g, bashInput(root, `agi run query --plan LONGFI~1 x`)); !isRefused(got) {
		t.Errorf("linux short name: got %q", got)
	}
}

// TestAgiCommandsWindowsPaths: agi run query and agi run plan take the path spellings an agent
// writes on Windows, quoted or with slashes, long or with 8.3 short names.
func TestAgiCommandsWindowsPaths(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip(windowsOnly)
	}
	root, other := gitRepo(t), gitRepo(t)
	g := New(testHost(root, nil))
	spellings := func(path string) []string {
		slashed := filepath.ToSlash(path)
		return []string{`'` + path + `'`, `"` + path + `"`, slashed, `"` + slashed + `"`, "/" + strings.ToLower(path[:1]) + slashed[2:]}
	}
	// t.TempDir names its folder as TEMP does, on GitHub's runners with a short name (RUNNER~1).
	short := t.TempDir()
	t.Logf("short name spelling: %s", short)
	if out, err := exec.Command("git", "-c", "init.templateDir=", "init", "-q", short).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	for _, repo := range []string{root, short} {
		for _, path := range spellings(repo) {
			if got := ShellWriteRule(g, bashInput(repo, `agi run query --project `+path+` "SELECT 1"`)); got != "" {
				t.Errorf("--project %s: got %q", path, got)
			}
		}
		for _, path := range spellings(repo + `\.plans\x\e.sqlite`) {
			if got := ShellWriteRule(g, bashInput(repo, `agi run plan export --out `+path)); got != "" {
				t.Errorf("--out %s: got %q", path, got)
			}
		}
		for _, path := range spellings(other) {
			if got := ShellWriteRule(g, bashInput(repo, `agi run query --project `+path+` "SELECT 1"`)); got != ShellWriteDetail {
				t.Errorf("--project %s: got %q", path, got)
			}
		}
		for _, path := range spellings(repo + `\src\e.sqlite`) {
			if got := ShellWriteRule(g, bashInput(repo, `agi run plan export --out `+path)); got != ShellWriteDetail {
				t.Errorf("--out %s: got %q", path, got)
			}
		}
	}
}
