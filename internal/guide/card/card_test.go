package card

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// folder is a folder of made-up cards, by file name.
func folder(files map[string]string) fstest.MapFS {
	out := fstest.MapFS{}
	for name, text := range files {
		out[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return out
}

func TestLoad(t *testing.T) {
	got, err := Load(folder(map[string]string{
		"a-b.md":    "# Second\r\nText.\r\n",
		"a.md":      "#  " + strings.Repeat("a", MaxSummary) + " ",
		"notes.txt": "no card",
		"sub/x.md":  "no card",
	}))
	want := []Card{
		{"a", strings.Repeat("a", MaxSummary), "#  " + strings.Repeat("a", MaxSummary) + " "},
		{"a-b", "Second", "# Second\nText.\n"},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("Load = %q, %v, want %q", got, err, want)
	}
}

func TestLoadFaults(t *testing.T) {
	const badName = "the name must be lower case words joined by hyphens"
	for _, c := range []struct {
		files map[string]string
		want  []string // the lines of the error
	}{
		{map[string]string{"Bad.md": "# x"}, []string{"Bad.md: " + badName}},
		{map[string]string{"a--b.md": "# x"}, []string{"a--b.md: " + badName}},
		{map[string]string{"a.md": "## x"}, []string{`a.md: the first line must be "# " and a summary`}},
		{map[string]string{"a.md": "#   \ntext"}, []string{"a.md: the summary is empty"}},
		{map[string]string{"a.md": "# " + strings.Repeat("a", 61)}, []string{"a.md: the summary is 61 bytes, over 60"}},
		{
			map[string]string{"1.md": "x", "b.md": "# ", "c.md": "# fine"},
			[]string{"1.md: " + badName, `1.md: the first line must be "# " and a summary`, "b.md: the summary is empty"},
		},
		{map[string]string{"x.txt": "# x"}, []string{"no card: the folder has no .md file"}},
	} {
		cards, err := Load(folder(c.files))
		if err == nil || cards != nil {
			t.Errorf("Load(%q) = %q, %v, want an error and no cards", c.files, cards, err)
			continue
		}
		if got := strings.Split(err.Error(), "\n"); !slices.Equal(got, c.want) {
			t.Errorf("Load(%q) failed with %q, want %q", c.files, got, c.want)
		}
	}
}

func TestCheck(t *testing.T) {
	words := func(n int) string { return strings.TrimSpace(strings.Repeat("word ", n)) }
	use := []string{"Use"}
	unavailable := func(path string) bool {
		return slices.Contains([]string{"run plan move", "run claim", "run plan repo create"}, path)
	}
	const mark = " " + UnavailableMark
	noMark := func(line, path string) string {
		return "x: line " + line + `: "` + path + `" is not available, mark the line "(not available yet)"`
	}
	const noCommand = `: "(not available yet)", but the line names no unavailable command`
	for _, c := range []struct {
		name, text string
		limit      int // 0 for a limit far above the text
		headings   []string
		want       []string
	}{
		{name: "good", text: "# X\n## Use\n" + words(20), headings: use},
		{name: "at the limit", text: "# X", limit: 3},
		{name: "too long", text: "# X", limit: 2, want: []string{"x: the text is 3 bytes, over the limit of 2"}},
		{name: "no heading", text: "# X\n# Use\n" + words(20), headings: use, want: []string{`x: no heading "Use"`}},
		{name: "heading in a fence", text: "# X\n```\n## Use\n```\n" + words(20), headings: use, want: []string{`x: no heading "Use"`}},
		{
			name: "19 words", text: "# X\n## Use \n- " + words(19) + " --\n## Next\n" + words(20), headings: use,
			want: []string{`x: 19 words under the heading "Use", under 20`},
		},
		{name: "20 words with a fence", text: "# X\n###### Use\n```sh\n# one two\n" + words(18) + "\n```", headings: use},
		{name: "subsections count", text: "# X\n## Use\n" + words(10) + "\n### More words here\n" + words(10), headings: use},
		{
			name: "heading twice", text: "# X\n## Use\n" + words(20) + "\n## Use\none", headings: use,
			want: []string{`x: 1 words under the heading "Use", under 20`},
		},
		{
			name: "unknown command", text: "# X\n`agi run nosuch`",
			want: []string{`x: line 2: unknown: "agi run nosuch", no such command`},
		},
		{
			name: "old name", text: "# X\n\n`agi plan new`",
			want: []string{"x: line 3: old name: \"agi plan new\", write it under `run`"},
		},
		{name: "item commands", text: "# X\n`agi run sprint next` and `agi run plan new`"},
		{
			name: "no mark", text: "# X\n`agi run plan move` or `agi run claim`, `agi run claim`",
			want: []string{noMark("2", "run plan move"), noMark("2", "run claim")},
		},
		{name: "subcommand", text: "# X\n`agi run plan repo create`", want: []string{noMark("2", "run plan repo create")}},
		{name: "mark on a command that works", text: "# X\n`agi run plan new`" + mark, want: []string{"x: line 2" + noCommand}},
		{name: "mark without a command", text: "# X\nSoon" + mark, want: []string{"x: line 2" + noCommand}},
		{name: "marked with a working command", text: "# X\n`agi run claim`" + mark + ", use `agi run plan new`"},
		{name: "in a fence", text: "# X\n```\nagi run claim\n```", want: []string{noMark("3", "run claim")}},
		{name: "marked in a fence", text: "# X\n```\nagi run claim #" + mark + "\n```"},
	} {
		limit := c.limit
		if limit == 0 {
			limit = 4096
		}
		got := Check(Card{Name: "x", Text: c.text}, limit, c.headings, unavailable)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: Check = %q, want %q", c.name, got, c.want)
		}
	}
}
