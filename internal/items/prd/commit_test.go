package prd

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// gitWrite is a git command that writes history or shares it, written as a command to run.
var gitWrite = regexp.MustCompile("`git [^`]*\\b(add|commit|push|pull)\\b[^`]*`")

// TestAgiShares: agi commits and pushes the PRDs itself, so the text never tells the agent to.
func TestAgiShares(t *testing.T) {
	for rt := range goldenFiles {
		text := PRDMarkdown(rt)
		if m := gitWrite.FindString(text); m != "" {
			t.Errorf("%s: the text names the git command %s", rt, m)
		}
		for _, want := range []string{
			"Never run git to add, commit, push, pull or rebase",
			"prints no `plan_repo`, stop",
			"`agi run prd new <product> <slug> \"<title>\"`",
			"After every write, run `agi run prd scan <file>`",
			// A rejected push is no reason to stop: agi takes the other changes in and pushes again.
			"when somebody else pushed meanwhile it takes their changes in and pushes again",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: text lacks %q", rt, want)
			}
		}
	}
}

func TestNoForce(t *testing.T) {
	for rt := range goldenFiles {
		if strings.Contains(PRDMarkdown(rt), "--force") {
			t.Errorf("%s: rendered text contains --force", rt)
		}
	}
	err := filepath.WalkDir("testdata", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), "--force") {
			t.Errorf("%s contains --force", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
