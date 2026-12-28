package all_test

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/commands"
)

// The one table of old names, which TestOldNamesTable checks against the command table.
const (
	oldNamesFile    = "docs/upgrading.md"
	oldNamesHeading = "## Commands under agi run"
)

// docException excuses the old names on the lines of file that contain text.
type docException struct{ file, text, reason string }

const (
	quotesTypeScript = "the difference from TypeScript 0.26, which names its own command"
	quotesOldName    = "the difference is what the old name does"
)

var docExceptions = []docException{
	{"docs/golden.md", "Command-name rule (IPT-45)", "the rule says what the frozen goldens hold"},
	{"docs/differences/brief.md", "instead of agent-config delegate.", quotesTypeScript},
	{"docs/differences/continue.md", "instead of agent-config delegate.", quotesTypeScript},
	{"docs/differences/design-rename.md", "instead of agent-config delegate.", quotesTypeScript},
	{"docs/differences/loop.md", "instead of agent-config delegate.", quotesTypeScript},
	{"docs/differences/t3.md", "instead of agent-config delegate.", quotesTypeScript},
	{"docs/differences/run-delegate.md", "where 0.26 named `agent-config delegate`", quotesTypeScript},
	{"docs/differences/run-delegate.md", "The old name `agent-config delegate`", quotesOldName},
	{"docs/differences/run-delegate.md", "The old name `agent-config fix-claude-code`", quotesOldName},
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

// oldNamesIn returns one report for each old name in the text of file that neither the table of
// old names nor an exception excuses. It marks in used the exceptions that excused something.
func oldNamesIn(file, text string, exceptions []docException, used []bool) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var rows map[int]string
	if file == oldNamesFile {
		rows = oldNameRows(text)
	}
	var out []string
	for _, m := range scanCommands(text) {
		if m.kind != oldName || rows[m.num] != "" {
			continue
		}
		excused := false
		for i, e := range exceptions {
			if e.file == file && strings.Contains(m.line, e.text) {
				excused, used[i] = true, true
			}
		}
		if excused {
			continue
		}
		excerpt := []rune(strings.TrimSpace(m.line))
		if len(excerpt) > 160 {
			excerpt = append(excerpt[:160], '…')
		}
		out = append(out, fmt.Sprintf("%s:%d: %s: %q%s\n\t%s", file, m.num, m.kind, m.written, m.detail, string(excerpt)))
	}
	return out
}

// TestDocsNameNoOldCommand keeps old command names out of the README, the docs and the item
// texts. The CHANGELOG is history, so it is not scanned.
func TestDocsNameNoOldCommand(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	files := []string{"README.md"}
	for _, dir := range []struct{ name, ext string }{{"docs", ".md"}, {"content", ".tmpl"}} {
		found := len(files)
		err := filepath.WalkDir(filepath.Join(root, dir.name), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, dir.ext) {
				return err
			}
			file, err := filepath.Rel(root, path)
			files = append(files, filepath.ToSlash(file))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == found {
			t.Fatalf("no %s files under %s", dir.ext, dir.name)
		}
	}
	used := make([]bool, len(docExceptions))
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		for _, report := range oldNamesIn(file, string(data), docExceptions, used) {
			t.Error(report)
		}
	}
	for i, e := range docExceptions {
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
		if !c.Core() {
			want = append(want, fmt.Sprintf("| `agi %s` | `agi run %s` | `%s` |", c.Name, c.Name, strings.Join(c.Owners, "`, `")))
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("the table under %q in %s is\n%s\nwant\n%s", oldNamesHeading, oldNamesFile, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestOldNamesInReports runs the check of the docs on made-up texts.
func TestOldNamesInReports(t *testing.T) {
	exceptions := []docException{{"docs/x.md", "0.26 ran", "a quote"}}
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
	} {
		var got []string
		for _, report := range oldNamesIn(c.file, c.text, exceptions, make([]bool, len(exceptions))) {
			where, _, _ := strings.Cut(report, ": ")
			got = append(got, where)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("oldNamesIn(%q, %q) = %q, want %q", c.file, c.text, got, c.want)
		}
	}
}
