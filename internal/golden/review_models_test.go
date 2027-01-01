package golden

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWithoutReviewModels(t *testing.T) {
	step := func(component, label, action string) string {
		return ",\n    {\n      \"runtime\": \"pi\",\n      \"component\": \"" + component + "\",\n      \"item\": \"model-ladder@user\",\n      \"label\": \"" + label +
			"\",\n      \"path\": \"<HOME>/x\",\n      \"action\": \"" + action + "\",\n      \"reason\": \"not installed\"\n    }"
	}
	for _, c := range []struct{ name, in, want string }{
		{"component", "[\n    \"read-guard\",\n    \"review-models\"\n  ]", "[\n    \"read-guard\"\n  ]"},
		{"tiers", "{\n  \"reviewTiers\": {\n    \"review-risk\": \"deep\",\n    \"review-refuter\": \"fast\"\n  },\n  \"minLines\": 1\n}", "{\n  \"minLines\": 1\n}"},
		{"plan", "  create    skill\n  skip      review-risk → deep (m) (not installed) ~/x\n", "  create    skill\n"},
		{"json plan", "{}" + step("review-models", "review-risk → deep", "skip"), "{}"},
		{"description", "ladder agents, skill, instructions, read guard, review models.", "ladder agents, skill, instructions, read guard."},
		{"skill", "---\nlast\n\n## Gentle AI reviews\n\nGentle AI review agents run.\n", "---\nlast\n"},
	} {
		if got := WithoutReviewModels(c.in); got != c.want {
			t.Errorf("%s = %q, want %q", c.name, got, c.want)
		}
	}
	for _, s := range []string{
		"  update    review-risk → deep (m) ~/x\n",
		"  skip      ladder-reviewer-deep (m) (not installed) ~/x\n",
		"{}" + step("review-models", "review-risk → deep", "update"),
		"{}" + step("agents", "ladder-reviewer-deep", "skip"),
		"\"reviewTiers\": {\n    \"other\": \"deep\"\n  },",
		"ok   gentle-ai          not installed (review-models skips)\n",
	} {
		if got := WithoutReviewModels(s); got != s {
			t.Errorf("%q became %q", s, got)
		}
	}
}

func TestReviewModelsRuleDigests(t *testing.T) {
	dir := t.TempDir()
	cut := "---\nname: model-ladder\n---\nlast\n"
	files := []string{cut + "\n## Gentle AI reviews\n\nGentle AI review agents run.\n", "other\n"}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, sha256Hex([]byte(f))), []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rule, err := ReviewModelsRule(dir)
	if err != nil {
		t.Fatal(err)
	}
	in := sha256Hex([]byte(files[0])) + " " + sha256Hex([]byte(files[1]))
	if got, want := rule(in), strings.Replace(in, sha256Hex([]byte(files[0])), sha256Hex([]byte(cut)), 1); got != want {
		t.Errorf("rule = %q, want %q", got, want)
	}
}
