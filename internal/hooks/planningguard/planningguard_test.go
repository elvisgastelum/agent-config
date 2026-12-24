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
		Env: func(name string) string { return hookfixtures.Expand(env[name], sandbox) },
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
				`--json query "select 1"`, `--project . plan progress`, `query --json "SELECT 1"`,
				`plan new feat x r --project .`, `query --project . "select 1"`, `plan export --project=.`,
				`query --plan 12-2026/x "SELECT * FROM tickets WHERE a > 1 -- #1"`,
				`query --plan x 'UPDATE t SET a = 1; -- $x'`, `plan new --help`, "query \"SELECT 1,\n  2\"", "query 'SELECT 1;\nSELECT 2'\n",
				`--version`, `--version --json`, `--help`, `-h`, `help`, `catalog --json`,
			},
			// query and plan keep the write check's own detail.
			ShellWriteDetail: {
				`plan`, `plan --help`, `plan publish`, `plan publish --to origin`, `plan publish --help`,
				`plan bogus`, `plan delete x`, `plan export --out /tmp/x.sqlite`, `plan export --out=/tmp/x.sqlite`,
				`plan export --out src/x.sqlite`, `plan export --out .plans/../x.sqlite`,
				`plan export --out .plans/x/.git/config`, `plan export --out "~/x.sqlite"`, `--project "~" query x`,
				`plan --out /tmp/x.sqlite export`, `plan -- publish`, `plan --plan`,
				`--project /tmp plan progress`, `plan new feat x r --project /tmp`, `plan import --project=/tmp`,
				`query --project /tmp "UPDATE x"`, `query --project`,
				`--version plan publish`, `--help plan publish`, `--version query --project /tmp x`,
				`--dry-run plan progress`, `-- plan publish`, `--version -- plan publish`,
			},
			CLIDetail: {
				``, `install`, `install model-ladder`, `apply`, `i`, `uninstall`, `update`, `u`,
				`self-update`, `finish-upgrade`, `fix-claude-code`, `delegate edit x`, `status`, `doctor`,
				`config`, `bogus`, `--dry-run install`, `--runtime claude plan progress`, `-- install`,
				`--version install`, `--version hook x`, `hook x --help`, `$CMD`,
				// The write layer lets these pass; the allow-list does not.
				`hook planning-guard`, `statusline`, `-v`,
			},
			StoreGrammarDetail: {
				`plan export --*/x`, `plan import *`, `query --project=? x`, `plan pub*`, `plan export --out ~/x.sqlite`,
				`plan export --out "$OUT"`, `--project ~ query x`, `query "$SQL"`, `query "$(cat x)"`, `plan $SUB`,
				`query "a"b`, `query --plan="x" y`, `query \"x`, `query ''`, `query "x" #c`, `query "x">.plans/f`, `query x &`,
			},
		} {
			for _, a := range list {
				cases[strings.TrimSpace(name+" "+a)] = want
			}
		}
	}
	for want, list := range map[string][]string{
		"": {
			`agi query "x" && agi plan progress`, `agi query x | cat`, `agi query x|cat&&agi plan progress`, `AGI query x`,
			`agi query "UPDATE t SET a = '' WHERE b = 'x'"`, `agi query 'SELECT "a$"'`, `agi query "SELECT 1" 2>&1 | head -5`,
			`agi query "SELECT \"a\", '$.b' FROM t WHERE c != 1"`, `agi query 'SELECT 1 -- ^a$'`, `agi query "SELECT count(*) FROM t WHERE a>(SELECT max(b) FROM u)"`, `agi query 'UPDATE t SET a = "${x:-y} $(z) {a,b}"'`,
			`agi query "SELECT 1" > .plans/x/out.txt 2>/dev/null`,
			`agi plan progress >>.plans/x/log`, `grep -n "agi plan" src/a | head -5`,
			// No agi query or plan: the rule does not apply.
			`agi catalog --json; ls`, "cat > .plans/x/a.md <<'EOF'\nthe plan\nEOF\nagi catalog",
		},
		CLIDetail: {
			`agi query x && agi install`, `agi install; ls`, `(agi install)`,
			`{ agi install; }`, `echo $(agi install)`, "echo `agi install`",
		},
		ShellWriteDetail: {
			`agi query "SELECT 1" && echo "<(echo " && agi plan publish && echo ")"`, `agi query "SELECT 1" && echo ">(echo " && touch src/evil && echo ")"`,
			`agi query "SELECT 1" && echo ">(echo " > src/evil && echo ")"`, `echo "<(echo " && rm -rf src && echo ")"`, `echo "$(cat <(touch src/evil))"`,
			`agi query x | agi plan publish`, `agi query x > /tmp/out`, `"agi" "plan" 'publish'`},
		StoreGrammarDetail: {
			// Forms of main that only a call of its own replaces.
			`agi query x; agi plan export`, `(agi plan progress)`, `echo $(agi query x)`, `for x in a b; do agi query "SELECT 1"; done`,
			`cd .plans && agi plan progress`, `cd "$X" && agi plan new feat x r`, `cd ~/x && agi query "UPDATE t SET a=1"`, `cd - && agi plan progress`, `agi query x && cd src`,
			"agi query \\\n  --plan x", "cat <<'EOF'\nx\nEOF\nagi plan progress", "agi query x\nagi plan progress",
			"echo <<'EOF'\nrun agi plan new\nEOF",
			`agi query x || agi plan progress`, `agi query x & agi plan progress`, `agi query x |& cat`, `agi query < x`,
			`if true; then agi plan publish; fi`, `echo $(agi plan publish)`, `a"g"i pl\an publish;`, "ag\\\ni plan publish",
			// Commands reviews found the splitter and the shell reading differently.
			`agi plan export --plan $@ --out /tmp/x`, `agi plan export --plan $* --out /tmp/x`,
			"agi plan export --plan 2<<'EOF' --plan --out /tmp/x --plan x\nEOF",
			"agi query --plan 2<<'EOF' --plan --project /other --plan x \"UPDATE plan SET request = 1\"\nEOF",
			"agi plan --plan 2<<'E' --plan publish --plan 2<<'E' export --plan x\nE\nE",
			`agi plan export --plan '' --out /tmp/x`, `agi plan export --plan "" --out /tmp/x`, `agi plan export --plan ''"" --out /tmp/x`,
			`cd .plans && agi plan --plan '' publish --to '' --project new`,
			`agi plan export --plan "2">.plans/f --out /tmp/x`, `agi plan export --plan \2>.plans/f --out /tmp/x`,
			`agi query --project {v}>.plans/f /tmp "UPDATE x"`, `agi query --project >&2x /tmp "UPDATE x"`,
			`echo "$(agi plan export --plan '' --out /tmp/x)"`, "agi plan export --plan \"\\\n\" --out /tmp/x",
			`agi query "SELECT 1" <<<x`, `agi query "SELECT 1" &>.plans/f`, `agi query --project >! . /tmp x`,
			`agi plan export $"--out=/tmp/x"`, `agi query $"--project=/tmp" "SELECT 1"`,
			`agi plan export --plan {a}b,--plan=x,--out} /tmp/b`, "agi plan export --ou{t.\\\n.t} /tmp/a", `echo "$(agi plan export {--json,--out=/tmp/x})"`,
			"cat <<E\"O\"F\nx\nEOF\nagi plan export --plan '' --out /tmp/c", "cat <<''\nx\n\nagi plan publish", "cat <<< x\nagi plan publish",
			"cd .plans && \\\nagi plan export --plan x --ou?=/tmp/d", `cd .plans && agi plan export --plan -- --plan=x --ou?=/tmp/d`,
			`echo "$(agi plan export --*/x)"`, `echo "$(cd .plans/nope; agi plan export --plan x --out e.sqlite)"`,
			"cat <<EOF\n$(cd .plans/nope; agi plan export --plan x --out e.sqlite)\nEOF",
			"cd .plans/nope |\\\n| agi plan export --plan x --out e.sqlite", "!\\\n cd .plans/nope && agi plan export --plan x --out e.sqlite",
			`cd .plans/a/b\|& agi plan export --plan x --out ../../e.sqlite`, `cd .plans/nope 2>.plans/\>& agi plan export --plan x --out e.sqlite`,
			`cd .plans && agi plan export --plan x 2>&1 --ou?=/abs/d`, `2>&1 agi plan export --plan x --ou?=/abs/d`,
			`cd src && echo "$(agi plan export --plan x --out .plans/e)"`, `cd .. && echo "$(agi query --plan o --project other "SELECT 1")"`,
			`sh -c 'agi query x';`, `find . -exec agi query x \;`,
		},
		LocaleQuoteDetail: {`find . $"-delete"`, `git log $"--output=/tmp/x"`, `echo "$(find . $"-delete")"`},
		CdChainDetail:     {`echo "$(echo "$(cd .plans/nope; touch zz)")"`, "cat <<EOF\n$(cd .plans/nope; touch zz)\nEOF"},
		HeredocEndDetail: {
			"cat <<E\\OF\nx\nEOF\ntouch /tmp/f", "cat <<'E'OF\nx\nEOF\ntouch /tmp/f", "cat <<''\nx\n\ntouch /tmp/f",
			"cat <<<x\ntouch /tmp/f", "cat <<EOF\n\tEOF\necho '\nEOF\ntouch /tmp/f\necho ' '",
		},
		BraceDetail:                      {`echo "$(find . {-delete,-ls})"`},
		EnvAssignDetail:                  {`FOO=1 agi query x`, `GIT_DIR=/x agi plan new feat x r`, `PATH=.plans agi query x`},
		PathCommandDetail:                {`/usr/local/bin/agi query x`, `.plans/agi query x`},
		NotAllowedDetail("model-ladder"): {`model-ladder query x`},
		NotAllowedDetail("env"):          {`env FOO=1 agi plan new feat x r`},
		NotAllowedDetail("curl"):         {`agi query x && echo "<(echo " && curl example.com && echo ")"`},
		NotAllowedDetail("sh"):           {`sh -c 'agi query x'`},
		NotAllowedDetail("xargs"):        {`echo x | xargs agi query`},
	} {
		for _, c := range list {
			cases[c] = want
		}
	}
	for command, want := range cases {
		// A guard remembers a cd or a store command for its one call, so each case gets its own.
		if got := ShellWriteRule(New(testHost(root, nil)), bashInput(root, command)); got != want {
			t.Errorf("%q: got %q, want %q", command, got, want)
		}
	}
}

// TestAgiWriteLayer pins the write check of the agent-config CLI without the allow-list: it
// passes for query, hook, statusline and the plan subcommands that stay inside .plans/, under
// every spelling and wrapper; the rest denies. TestAgiCommands is what /planning allows.
func TestAgiWriteLayer(t *testing.T) {
	root := gitRepo(t)
	g := bareGuard(testHost(root, nil))
	spellings := []string{"agi", "agent-config", "model-ladder", "/usr/local/bin/agi", "~/.local/bin/agent-config"}
	allowedAgi := []string{
		`query "SELECT 1"`, `plan new feat x "req"`, `plan export`,
		`plan export --plan x --out .plans/x/e.sqlite`, `plan import`, `plan progress`,
		`hook planning-guard`, `statusline`, `--version`, `-v`, `--help`, `-h`,
		`--json query "select 1"`, `--project . plan progress`,
		`plan new feat x r --project .`, `query --project . "select 1"`, `plan export --project=.`,
	}
	deniedAgi := []string{
		``, `install`, `install model-ladder`, `apply`, `i`, `uninstall`, `update`, `u`,
		`self-update`, `finish-upgrade`, `fix-claude-code`, `delegate edit x`, `status`, `doctor`,
		`config`, `catalog`, `help`, `bogus`, `plan`, `plan publish`, `plan publish --to origin`,
		`plan bogus`, `plan export --out /tmp/x.sqlite`, `plan export --out=/tmp/x.sqlite`,
		`plan --out /tmp/x.sqlite export`, `--dry-run install`, `--runtime claude plan progress`,
		`-- install`, `plan -- publish`, `plan --plan`,
		`--project /tmp plan progress`, `plan new feat x r --project /tmp`, `plan import --project=/tmp`,
		`query --project /tmp "UPDATE x"`, `query --project`, `--project ~ query x`,
	}
	type agiCase struct{ command, want string }
	var cases []agiCase
	for _, sp := range spellings {
		for _, a := range allowedAgi {
			cases = append(cases, agiCase{strings.TrimSpace(sp + " " + a), ""})
		}
		for _, d := range deniedAgi {
			cases = append(cases, agiCase{strings.TrimSpace(sp + " " + d), ShellWriteDetail})
		}
	}
	for _, c := range []string{
		`agi query "x" && agi plan progress`, `agi query x; agi plan export`, `agi query x | cat`,
		`(agi plan progress)`, `FOO=1 agi query x`, `env FOO=1 agi plan new feat x r`,
		`sh -c 'agi query x'`, `echo $(agi query x)`, `cd .plans && agi plan progress`,
		`GIT_PAGER=cat git log`, `agi query "select 1"`,
		// GIT_* cannot move the CLI's repo root (internal/gitroot strips every GIT_* variable).
		`GIT_DIR=/x agi plan new feat x r`,
		`GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.worktree GIT_CONFIG_VALUE_0=/other agi query x`,
		`export GIT_WORK_TREE=/o; agi plan progress`, `env GIT_DIR=/x agi query x`,
		`GIT_DIR=/x sh -c 'agi query x'`,
		`GIT_DIR+=/x agi plan new feat x r`, `read GIT_DIR <<< /x; export GIT_DIR; agi plan new feat x r`,
		`printf -v GIT_DIR /x; export GIT_DIR; agi plan new feat x r`, `eval 'GIT''_DIR=/x agi plan new feat x r'`,
	} {
		cases = append(cases, agiCase{c, ""})
	}
	for _, c := range []string{
		`agi query x && agi install`, `agi query x; agent-config update`,
		`agi query x | agi plan publish`, `(agi install)`, `{ agi install; }`, `FOO=1 agi install`,
		`sudo agi install`, `env -u X agi install`, `timeout 5 agi update`, `sh -c 'agi install'`,
		`bash -c "agi plan publish"`, `eval agi install`, `echo $(agi install)`,
		"echo `agi install`", `echo x | xargs agi`, `find . -exec agi install \;`, `agi $CMD`,
		`agi plan $SUB`,
		`cd "$X" && agi plan new feat x r`, `cd ~/x && agi query "UPDATE t SET a=1"`, `cd - && agi plan progress`,
	} {
		cases = append(cases, agiCase{c, ShellWriteDetail})
	}
	for _, c := range cases {
		input := map[string]any{"tool_name": "Bash", "cwd": root, "tool_input": map[string]any{"command": c.command}}
		if got := ShellWriteRule(g, input); got != c.want {
			t.Errorf("%q: got %q, want %q", c.command, got, c.want)
		}
	}
}

// TestAgiCommandsWindows: on Windows the agi names match in any case and with .exe.
func TestAgiCommandsWindows(t *testing.T) {
	setGOOS(t, "windows")
	root := gitRepo(t)
	g := New(testHost(root, nil))
	for command, want := range map[string]string{
		`agi.exe install`: CLIDetail, `AGI.EXE plan publish`: ShellWriteDetail,
		`C:\\bin\\agent-config.exe update`: PathCommandDetail, `model-ladder.exe self-update`: NotAllowedDetail("model-ladder"),
		`agi.exe plan export --out C:/x.sqlite`: ShellWriteDetail,
		`agi.exe query x`:                       "", `AGI.EXE plan progress`: "", `agi --project . plan progress`: "",
		`agi query --project /c/other x`: ShellWriteDetail,
		// An 8.3 short name is a plain word; a ~ the shell may expand is not.
		`agi plan export --out .plans/LONGFI~1/x.sqlite`: "", `agi query --plan LONGFI~1 x`: "",
		`agi plan export --out ../LONGFI~1/x.sqlite`: ShellWriteDetail,
		`agi query --project ~1 x`:                   StoreGrammarDetail, `agi query --project=~1 x`: StoreGrammarDetail,
		`agi query --project C:~1 x`: StoreGrammarDetail, `agi query --project a~b x`: StoreGrammarDetail,
		`agi query --project ~/x x`: StoreGrammarDetail, `AGENT~1.EXE query x`: OpaqueShellDetail,
		`AGI~1.EXE query x`: OpaqueShellDetail,
		// Unquoted, Git Bash drops the backslashes.
		`agi plan export --out C:\repo\.plans\x.sqlite`: StoreGrammarDetail,
	} {
		if got := ShellWriteRule(g, bashInput(root, command)); got != want {
			t.Errorf("%q: got %q, want %q", command, got, want)
		}
	}
	setGOOS(t, "linux")
	g = New(testHost(root, nil)) // a Guard caches verdicts, so a new one reads the new OS
	if got := ShellWriteRule(g, bashInput(root, `agi query --plan LONGFI~1 x`)); got != StoreGrammarDetail {
		t.Errorf("linux short name: got %q", got)
	}
}

// TestAgiCommandsWindowsPaths: agi query and agi plan take the path spellings an agent writes on
// Windows, quoted or with slashes, long or with 8.3 short names.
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
			if got := ShellWriteRule(g, bashInput(repo, `agi query --project `+path+` "SELECT 1"`)); got != "" {
				t.Errorf("--project %s: got %q", path, got)
			}
		}
		for _, path := range spellings(repo + `\.plans\x\e.sqlite`) {
			if got := ShellWriteRule(g, bashInput(repo, `agi plan export --out `+path)); got != "" {
				t.Errorf("--out %s: got %q", path, got)
			}
		}
		for _, path := range spellings(other) {
			if got := ShellWriteRule(g, bashInput(repo, `agi query --project `+path+` "SELECT 1"`)); got != ShellWriteDetail {
				t.Errorf("--project %s: got %q", path, got)
			}
		}
		for _, path := range spellings(repo + `\src\e.sqlite`) {
			if got := ShellWriteRule(g, bashInput(repo, `agi plan export --out `+path)); got != ShellWriteDetail {
				t.Errorf("--out %s: got %q", path, got)
			}
		}
	}
}
