package planrepo

import "testing"

func TestShellWord(t *testing.T) {
	for path, want := range map[string]string{
		"prds/app/one.md":       "prds/app/one.md",
		`C:\Users\me\clone`:     `C:\Users\me\clone`,
		"prds/app/copy [x].md":  `"prds/app/copy [x].md"`,
		"prds/app/$(x) it's.md": `'prds/app/$(x) it'\''s.md'`,
	} {
		if got := shellWord(path); got != want {
			t.Errorf("shellWord(%q) = %s, want %s", path, got, want)
		}
	}
}
