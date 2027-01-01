package all_test

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	mdast "github.com/yuin/goldmark/v2/ast"
	mdparser "github.com/yuin/goldmark/v2/parser"

	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/commandtext"
)

// The one table of old names, which TestOldNamesTable checks against the command table.
const (
	oldNamesFile    = "docs/upgrading.md"
	oldNamesHeading = "## Commands under agi run"
)

// oldNameException excuses the old names on the lines of file that contain text, or in the
// whole file when text is empty.
type oldNameException struct{ file, text, reason string }

const (
	quotesTypeScript = "the difference from TypeScript 0.26, which names its own command"
	quotesOldName    = "the difference is what the old name does"
	judgesOld        = "kept on purpose: shows how the guard judges an old name"
	recorded         = "recorded from TypeScript 0.26"
	recordedInput    = "given to TypeScript 0.26 to record the expected output"
	namesReplaced    = "names the old entry being replaced"
)

var oldNameExceptions = []oldNameException{
	{"docs/golden.md", "Command-name rule (IPT-45)", "the rule says what the frozen goldens hold"},
	{"docs/differences/brief.md", "instead of agent-config delegate.", quotesTypeScript},
	{"docs/differences/continue.md", "instead of agent-config delegate.", quotesTypeScript},
	{"docs/differences/design-rename.md", "instead of agent-config delegate.", quotesTypeScript},
	{"docs/differences/loop.md", "instead of agent-config delegate.", quotesTypeScript},
	{"docs/differences/t3.md", "instead of agent-config delegate.", quotesTypeScript},
	{"docs/differences/run-delegate.md", "where 0.26 named `agent-config delegate`", quotesTypeScript},
	{"docs/differences/run-delegate.md", "The old name `agent-config delegate`", quotesOldName},
	{"docs/differences/run-delegate.md", "The old name `agent-config fix-claude-code`", quotesOldName},

	{"docs/planning-guard.md", "a pattern for `find -name`", "the find of the shell"},

	// Files whose job is the old names.
	{"internal/cli/oldnames_test.go", "", "tests the refusal of the old names"},
	{"internal/commandtext/commandtext_test.go", "", "made-up cases of the command scanner"},
	{"internal/guide/card/card_test.go", "", "made-up cases of the card check"},
	{"internal/hookentry/hookentry.go", "", "recognizes the settings entries that have an old name"},
	{"internal/hookentry/hookentry_test.go", "", "tests the recognition of old settings entries"},
	{"internal/golden/normalize.go", "", "maps the new names back to 0.26's"},
	{"internal/golden/normalize_test.go", "", "tests the mapping of the new names back to 0.26's"},
	{"internal/items/all/commanddocs_test.go", "", "this check, its exceptions and its made-up cases"},
	{"internal/items/all/commandtexts_test.go", "", "made-up cases of the command check"},
	{"internal/ops/oldhook_test.go", "", "builds old settings entries to see them replaced"},
	{"internal/hookcmd/doctor_test.go", "", "builds old settings entries to see doctor report them"},

	// What TypeScript 0.26 recorded.
	{"internal/items/brief/testdata/brief.json", "", recorded},
	{"internal/items/continue/testdata/continue.json", "", recorded},
	{"internal/items/loop/testdata/loop.json", "", recorded},
	{"internal/items/t3/testdata/t3.json", "", recorded},
	{"internal/manifest/testdata/keys.json", "", recorded},
	{"internal/manifest/testdata/manifest-0.26.json", "", recordedInput},
	{"internal/manifest/testdata/manifest-0.26.saved.json", "", recorded},
	{"internal/migrate/testdata/expected.json", "", recorded},
	{"internal/migrate/testdata/scenarios.json", "", recordedInput},
	{"testdata/hooks/_blobs/d80bf547e7f4d57524c56e99ab163d40110ddc32a197ffcfe902ddcb0cfe2d7b", "agent-config delegate explore|research", "a line of the brief skill that 0.26 installed"},
	{"testdata/hooks/read-guard.json", `"test": "Read > guards the orchestrator subagent and points it at agent-config delegate"`, "the name of a TypeScript test"},

	// Production code that names the old entry it found.
	{"internal/hookcmd/doctor.go", `add("agi hook "+name, item)`, "names the old entry doctor found"},
	{"internal/ops/jsonhook.go", "replaces the old `agi hook ", namesReplaced},
	{"internal/ops/jsonhook.go", "could not remove the old `agi hook %s` entry", namesReplaced},

	// Tests of what an old entry or an old name gets.
	{"internal/cli/selfupdate_reapply_test.go", `"args":["hook","commit-guard"]`, "a teammate's old entry, which install rewrites"},
	{"internal/cli/selfupdate_reapply_test.go", `(agi hook commit-guard)`, "what doctor says of the old entry"},
	{"internal/cli/hook_planningguard_test.go", "{`agi query \"SELECT 1\"`, false},", judgesOld},
	{"internal/cli/hook_planningguard_test.go", "{`agi plan publish`, true},", judgesOld},
	{"testdata/hooks/planning-guard-allowlist.json", `"name": "old name: agi query",`, judgesOld},
	{"testdata/hooks/planning-guard-allowlist.json", `"command": "agi query --plan 12-2026/x \"SELECT 1\"",`, judgesOld},
	{"testdata/hooks/planning-guard-allowlist.json", `"name": "old name: agi plan publish",`, judgesOld},
	{"testdata/hooks/planning-guard-allowlist.json", `"command": "agi plan publish",`, judgesOld},
	{"testdata/hooks/prd-guard.json", `"name": "old name: agent-config products list",`, judgesOld},
	{"testdata/hooks/prd-guard.json", `"command": "agent-config products list --json"`, judgesOld},
	{"testdata/hooks/prd-guard.json", `"name": "old name: agent-config products add",`, judgesOld},
	{"testdata/hooks/prd-guard.json", `"command": "agent-config products add x"`, judgesOld},
	{"testdata/hooks/sprint-guard.json", `"command": "agent-config sprint tally --json"`, judgesOld},
	{"testdata/hooks/sprint-guard.json", `"name": "old name: agent-config products add",`, judgesOld},
	{"testdata/hooks/sprint-guard.json", `"command": "agent-config products add x"`, judgesOld},

	// Differences that quote what 0.26 named or what an old name does.
	{"testdata/differences/brief.yaml", "instead of agent-config delegate.", quotesTypeScript},
	{"testdata/differences/continue.yaml", "instead of agent-config delegate.", quotesTypeScript},
	{"testdata/differences/design-rename.yaml", "instead of agent-config delegate.", quotesTypeScript},
	{"testdata/differences/loop.yaml", "instead of agent-config delegate.", quotesTypeScript},
	{"testdata/differences/t3.yaml", "instead of agent-config delegate.", quotesTypeScript},
	{"testdata/differences/run-delegate.yaml", "where 0.26 named `agent-config delegate`", quotesTypeScript},
	{"testdata/differences/run-delegate.yaml", "The old name `agent-config delegate`", quotesOldName},
	{"testdata/differences/run-delegate.yaml", "The old name `agent-config fix-claude-code`", quotesOldName},
}

// oldNameRows returns the rows of the table of old names in text, by line number. The header
// and the line under it name no command, so they are no rows.
func oldNameRows(text string) map[int]string {
	rows := map[int]string{}
	inside := false
	for n, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "## ") {
			inside = line == oldNamesHeading
		} else if inside && strings.HasPrefix(line, "| `") {
			rows[n+1] = line
		}
	}
	return rows
}

// oldEntry matches an exec-form settings entry that passes an old name: the args array starts
// with the command, without `run`.
var oldEntry = regexp.MustCompile(`\bargs"?(?:\s|\\[nt])*[:=]?(?:\s|\\[nt])*\[(?:\s|\\[nt])*"(hook|statusline)"`)

var (
	escapedQuote = regexp.MustCompile(`\\+"`)
	unescape     = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\n`, "\n", `\t`, "\t")
)

// wrappedDetail marks a name that crosses a line break, which an exception on either line
// excuses.
const wrappedDetail = ", wrapped over two lines"

// wrappedNames returns the old names that cross from one line of prose to the next, those that
// neither line gives alone. prose holds, by line number, the text a name may wrap in.
func wrappedNames(prose map[int]string) []commandtext.Mention {
	var out []commandtext.Mention
	for n, first := range prose {
		second := prose[n+1]
		if first == "" || second == "" {
			continue
		}
		alone := append(commandtext.Scan(first), commandtext.Scan(second)...)
		for _, m := range commandtext.Scan(first + " " + second) {
			if m.Kind != commandtext.OldName {
				continue
			}
			// Joined, a name of the first line may read on into the second.
			same := func(a commandtext.Mention) bool {
				return a.Kind == commandtext.OldName && strings.HasPrefix(m.Written, a.Written)
			}
			if i := slices.IndexFunc(alone, same); i >= 0 {
				alone = slices.Delete(alone, i, i+1)
				continue
			}
			m.Num, m.Detail = n, m.Detail+wrappedDetail
			out = append(out, m)
		}
	}
	return out
}

// guidePages holds the pages of the guide for people, which show what commands print.
const guidePages = "internal/guide/book/pages/"

// closingFence matches the line that ends a fenced block, also one in a quote.
var closingFence = regexp.MustCompile("^[ \\t>]*(?:`{3,}|~{3,})[ \\t]*$")

// withoutOutput blanks the code blocks of text whose language is output, the ones the check of the pages
// skips, and keeps the number of lines. The fences go too, because the scanner pairs fences by itself.
func withoutOutput(text string) (string, error) {
	src, lines := []byte(text), strings.Split(text, "\n")
	err := mdast.Walk(mdparser.New().Parse(src), func(n mdast.Node, entering bool) (mdast.WalkStatus, error) {
		block, ok := n.(*mdast.CodeBlock)
		if !ok || !entering {
			return mdast.WalkContinue, nil
		}
		language, _ := block.Language(src)
		if language != "output" {
			return mdast.WalkContinue, nil
		}
		at := strings.Count(text[:block.Pos()], "\n") // the line of the fence
		shown := block.Value.Str(src)
		last := at + strings.Count(shown, "\n")
		if shown != "" && !strings.HasSuffix(shown, "\n") {
			last++
		}
		for ; at <= last; at++ {
			lines[at] = ""
		}
		if at < len(lines) && closingFence.MatchString(lines[at]) {
			lines[at] = ""
		}
		return mdast.WalkContinue, nil
	})
	return strings.Join(lines, "\n"), err
}

// oldNames returns the old names in the text of file, numbered by the line of the file they are
// on. Of a Go file it reads only the comments and the string literals, and data under testdata
// one line at a time with its escapes undone. Comments and Markdown prose are also read two
// lines at a time. The output a page of the guide shows is left out.
func oldNames(file, text string) ([]commandtext.Mention, error) {
	var out []commandtext.Mention
	// scan reads part, which starts on the line of the file; a part of one line keeps it.
	scan := func(part string, line int, oneLine bool) {
		for _, m := range commandtext.Scan(part) {
			if m.Kind != commandtext.OldName {
				continue
			}
			if oneLine {
				m.Num = 1
			}
			m.Num += line - 1
			out = append(out, m)
		}
	}
	// entries finds the settings entries of part, which may span lines.
	entries := func(part string, line int, oneLine bool) {
		part = escapedQuote.ReplaceAllString(part, `"`)
		for _, at := range oldEntry.FindAllStringSubmatchIndex(part, -1) {
			num := line
			if !oneLine {
				num += strings.Count(part[:at[2]], "\n")
			}
			out = append(out, commandtext.Mention{Kind: commandtext.OldName, Detail: ", an entry without `run`", Written: part[at[2]:at[3]], Num: num})
		}
	}
	code := func(part string, line int, oneLine bool) {
		scan(part, line, oneLine)
		entries(part, line, oneLine)
	}
	prose := map[int]string{}
	switch data := strings.Contains(file, "testdata/"); {
	case !data && strings.HasSuffix(file, ".go"):
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, file, text, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		for _, group := range f.Comments {
			for _, c := range group.List {
				line := fset.Position(c.Pos()).Line
				code(c.Text, line, false)
				for i, l := range strings.Split(c.Text, "\n") {
					prose[line+i] = strings.Trim(l, "/* \t")
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if value, err := strconv.Unquote(lit.Value); err == nil {
					// Only a raw string spans the lines its value has.
					code(value, fset.Position(lit.Pos()).Line, lit.Value[0] != '`')
				}
			}
			return true
		})
	case data && !strings.HasSuffix(file, ".md"):
		for n, line := range strings.Split(text, "\n") {
			scan(unescape.Replace(line), n+1, true)
			yaml := strings.HasSuffix(file, ".yaml")
			if comment, ok := strings.CutPrefix(strings.TrimSpace(line), "#"); ok && yaml {
				prose[n+1] = strings.TrimLeft(comment, "# \t")
			}
		}
		entries(text, 1, false)
	default:
		if strings.HasPrefix(file, guidePages) {
			var err error
			if text, err = withoutOutput(text); err != nil {
				return nil, err
			}
		}
		scan(text, 1, false)
		entries(text, 1, false)
		fenced := false
		for n, line := range strings.Split(text, "\n") {
			if line = strings.TrimSpace(line); strings.HasPrefix(line, "```") {
				fenced = !fenced
			} else if !fenced {
				prose[n+1] = line
			}
		}
	}
	out = append(out, wrappedNames(prose)...)
	slices.SortStableFunc(out, func(a, b commandtext.Mention) int { return a.Num - b.Num })
	return out, nil
}

// oldNamesIn returns one report for each old name in the text of file that neither the table of
// old names nor an exception excuses. It marks in used the exceptions that excused something.
func oldNamesIn(file, text string, exceptions []oldNameException, used []bool) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var rows map[int]string
	if file == oldNamesFile {
		rows = oldNameRows(text)
	}
	found, err := oldNames(file, text)
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", file, err)}
	}
	lines := strings.Split(text, "\n")
	var out []string
	for _, m := range found {
		if rows[m.Num] != "" {
			continue
		}
		line := lines[m.Num-1]
		if strings.HasSuffix(m.Detail, wrappedDetail) {
			line += "\n" + lines[m.Num]
		}
		excused := false
		for i, e := range exceptions {
			if e.file == file && strings.Contains(line, e.text) {
				excused, used[i] = true, true
			}
		}
		if excused {
			continue
		}
		excerpt := []rune(strings.TrimSpace(line))
		if len(excerpt) > 160 {
			excerpt = append(excerpt[:160], '…')
		}
		out = append(out, fmt.Sprintf("%s:%d: %s: %q%s\n\t%s", file, m.Num, m.Kind, m.Written, m.Detail, strings.ReplaceAll(string(excerpt), "\n", "\n\t")))
	}
	return out
}

// scannedFiles lists the files under root that must name no old command: under internal the Go
// files, the Markdown ones and the test data. The CHANGELOG and .plans
// are history, and testdata/golden holds recorded output, most of it of TypeScript 0.26, and the
// `cmd` files that ran it, so none of them is listed.
func scannedFiles(t *testing.T, root string) []string {
	files := []string{"README.md"}
	for _, dir := range []struct {
		name string
		want func(file string) bool
	}{
		{"docs", func(f string) bool { return strings.HasSuffix(f, ".md") }},
		{"content", func(f string) bool { return strings.HasSuffix(f, ".tmpl") }},
		{"internal", func(f string) bool {
			return strings.HasSuffix(f, ".go") || strings.HasSuffix(f, ".md") || strings.Contains(f, "/testdata/")
		}},
		{"cmd", func(f string) bool { return strings.HasSuffix(f, ".go") }},
		{"tools", func(f string) bool { return strings.HasSuffix(f, ".go") }},
		{"tests", func(f string) bool { return strings.HasSuffix(f, ".go") }},
		{"testdata/differences", func(f string) bool { return strings.HasSuffix(f, ".yaml") || strings.HasSuffix(f, "/README.md") }},
		{"testdata/hooks", func(string) bool { return true }},
	} {
		found := len(files)
		err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(dir.name)), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			file, err := filepath.Rel(root, path)
			if file = filepath.ToSlash(file); dir.want(file) {
				files = append(files, file)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == found {
			t.Fatalf("no files to scan under %s", dir.name)
		}
	}
	return files
}

func TestScannedFiles(t *testing.T) {
	root := t.TempDir()
	want := []string{
		"README.md", "docs/x.md", "content/x.tmpl", "internal/guide/cards/x.md", "internal/x.go", "cmd/x.go",
		"tools/x.go", "tests/x.go", "testdata/differences/x.yaml", "testdata/hooks/x.json",
	}
	for _, file := range append(slices.Clone(want[1:]), "internal/x.txt") {
		path := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := scannedFiles(t, root); !slices.Equal(got, want) {
		t.Errorf("scannedFiles = %q, want %q", got, want)
	}
}

// TestNoOldCommandName keeps old command names out of the docs, the item texts, the Go comments
// and strings, and the test data.
func TestNoOldCommandName(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	used := make([]bool, len(oldNameExceptions))
	for _, file := range scannedFiles(t, root) {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.IndexByte(data, 0) >= 0 {
			continue // binary
		}
		for _, report := range oldNamesIn(file, string(data), oldNameExceptions, used) {
			t.Error(report)
		}
	}
	for i, e := range oldNameExceptions {
		if e.reason == "" {
			t.Errorf("the exception %q of %s has no reason", e.text, e.file)
		}
		if !used[i] {
			t.Errorf("stale exception: %q of %s excuses nothing", e.text, e.file)
		}
	}
}

func TestOldNamesTable(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(oldNamesFile)))
	if err != nil {
		t.Fatal(err)
	}
	rows := oldNameRows(strings.ReplaceAll(string(data), "\r\n", "\n"))
	var got []string
	for _, n := range slices.Sorted(maps.Keys(rows)) {
		got = append(got, rows[n])
	}
	var want []string
	for _, c := range commands.All() {
		if !c.Core() && !c.NoOldName {
			want = append(want, fmt.Sprintf("| `agi %s` | `agi run %s` | `%s` |", c.Name, c.Name, strings.Join(c.Owners, "`, `")))
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("the table under %q in %s is\n%s\nwant\n%s", oldNamesHeading, oldNamesFile, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestOldNamesInReports runs the check of the old names on made-up texts.
func TestOldNamesInReports(t *testing.T) {
	exceptions := []oldNameException{
		{"docs/x.md", "0.26 ran", "a quote"},
		{"a/old.go", "", "a whole file"},
		{"docs/x.md", "nowhere", "stale"},
	}
	used := make([]bool, len(exceptions))
	row := "| `agi plan` | `agi run plan` |"
	for _, c := range []struct {
		file, text string
		want       []string // the file and line of each report
	}{
		{"docs/x.md", "Then run agi plan new.", []string{"docs/x.md:1"}},
		{"docs/x.md", "Text.\nRun `prd check x`.", []string{"docs/x.md:2"}},
		{"docs/x.md", "```sh\nagent-config delegate read x\n```", []string{"docs/x.md:2"}},
		{"docs/x.md", oldNamesHeading + "\n\n" + row, []string{"docs/x.md:3"}},
		{oldNamesFile, "## Other\n\n" + row, []string{oldNamesFile + ":3"}},
		{oldNamesFile, oldNamesHeading + "\n\n" + row + "\n\nRun `agi plan`.", []string{oldNamesFile + ":5"}},
		{oldNamesFile, oldNamesHeading + "\r\n\r\n" + row, nil},
		{"docs/x.md", "0.26 ran `agi plan`.", nil},
		{"docs/y.md", "0.26 ran `agi plan`.", []string{"docs/y.md:1"}},
		{"docs/x.md", "Run `agi run plan new` and `agi install`.", nil},

		{"a/x.go", "package a\n\n// Run `agi plan`.\nvar x = 1", []string{"a/x.go:3"}},
		{"a/x.go", "package a\n\nvar x = \"one\\nagi plan new\"", []string{"a/x.go:3"}},
		{"a/x.go", "package a\n\nvar x = `one\nagi plan new`", []string{"a/x.go:4"}},
		{"a/x.go", "package a\n\nfunc plan(agi, hook int) int { return agi - hook }", nil},
		{"a/old.go", "package a\n\n// agi plan", nil},
		{"a/testdata/x.json", "{}\n{\"run\": \"\\\"agi\\\" plan progress\"}", []string{"a/testdata/x.json:2"}},
		{"a/testdata/x.json", `{"args":["hook","guard"]}`, []string{"a/testdata/x.json:1"}},
		{"a/testdata/x.json", "{\"args\": [\n\"statusline\"]}", []string{"a/testdata/x.json:2"}},
		{"a/x.go", "package a\n\n// args [\"hook\", \"brief-guard\"]", []string{"a/x.go:3"}},
		{"a/testdata/x.json", `{"args":["run","hook","guard"],"items":["statusline","planning"]}`, nil},

		{"a/x.go", "package a\n\n// Run `agi\n// plan new`.\nvar x = 1", []string{"a/x.go:3"}},
		{"docs/y.md", "Text.\nThen run agent-config\n  delegate read.", []string{"docs/y.md:2"}},
		{"a/testdata/x.yaml", "# Run agi\n# plan new.\nx: 1", []string{"a/testdata/x.yaml:1"}},
		{"docs/y.md", "Run `agi run\nplan new`.", nil},
		{"docs/y.md", "Run agi plan\nand then agi query now.", []string{"docs/y.md:1", "docs/y.md:2"}},
		{"docs/y.md", "Run agi\n\nplan new.", nil},
		{"docs/x.md", "Run agi\nplan, as 0.26 ran it.", nil},

		{guidePages + "items/x.md", "```output\nagi plan\n```\n\nRun `agi plan`.", []string{guidePages + "items/x.md:5"}},
		{guidePages + "items/x.md", "- x\n\n  ~~~~ output\n  ~~~\n  agi plan\n  ~~~~\n\n```sh\nagi plan\n```", []string{guidePages + "items/x.md:9"}},
		{guidePages + "items/x.md", "````md\n```output\nagi plan\n```\n````", []string{guidePages + "items/x.md:3"}},
		{guidePages + "items/x.md", "- x\n\n  ```output\n  agi plan\n\nRun `agi plan`.", []string{guidePages + "items/x.md:6"}},
		{guidePages + "items/x.md", "- ```output\n  agi plan\n  ```\n\n> ```output\n> agi plan\n> ```\n\nRun `agi plan`.", []string{guidePages + "items/x.md:9"}},
		{guidePages + "items/x.md", "```output\n```\nRun `agi plan`.", []string{guidePages + "items/x.md:3"}},
		{guidePages + "items/x.md", "```output\n\n```\nRun `agi plan`.", []string{guidePages + "items/x.md:4"}},
		{guidePages + "items/x.md", "```output\nagi plan", nil},
		{"docs/y.md", "```output\nagi plan\n```", []string{"docs/y.md:2"}},
	} {
		var got []string
		for _, report := range oldNamesIn(c.file, c.text, exceptions, used) {
			where, _, _ := strings.Cut(report, ": ")
			got = append(got, where)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("oldNamesIn(%q, %q) = %q, want %q", c.file, c.text, got, c.want)
		}
	}
	if want := []bool{true, true, false}; !slices.Equal(used, want) {
		t.Errorf("used exceptions = %v, want %v", used, want)
	}
}
