package textedit

import "testing"

func TestCutBlock(t *testing.T) {
	a, b := Markers{{"<a>", "</a>"}}, Markers{{"<b>", "</b>"}}
	both := WithBlock(WithBlock("", "x", a), "y", b)
	for _, m := range []Markers{a, b} {
		if rest := CutBlock(both, m); CutBlock(CutBlock(rest, a), b) != "" {
			t.Errorf("left after both: %q", CutBlock(CutBlock(rest, a), b))
		}
	}
	for text, want := range map[string]string{
		"none":                     "none",
		"<a>\nx\n</a>\n":           "",
		"<a>\nx\n</a>":             "",
		"mine\n\n<a>\nx\n</a>\n":   "mine\n",
		"<a>\nx\n</a>\n\nmine\n":   "mine\n",
		"<a>\nx\n</a>\n\n\n":       "\n\n",
		"<a>\nx\n</a>\n\n":         "\n",
		"\n\n\n<a>\nx\n</a>\n":     "\n\n",
		"<a>\nx\n</a>\n  \n":       "  \n",
		"p\n\n<a>\nx\n</a>\n\nq\n": "p\n\nq\n",
	} {
		if got := CutBlock(text, a); got != want {
			t.Errorf("CutBlock(%q) = %q, want %q", text, got, want)
		}
	}
}
