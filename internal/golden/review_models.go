package golden

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// agi removed the review-models part of the model ladder, the --review option and the reviewTiers
// config key, while the frozen goldens hold them. These rules cut them out of the recorded text
// only, never out of what Go produces: if one came back in Go's output, the goldens would catch it.
var reviewModelsRules = []struct {
	re   *regexp.Regexp
	with string
}{
	// config.json: the last component and the reviewTiers object.
	{regexp.MustCompile(`("read-guard"),\n *"review-models"\n`), "$1\n"},
	{regexp.MustCompile(`\n *"reviewTiers": \{(?:\n *"review-(?:risk|resilience|readability|reliability|refuter)": "[a-z]+",?)*\n *\},`), ""},
	// The plan, as text and as JSON. A recorded plan only ever skipped these steps.
	{regexp.MustCompile(`(?m)^  skip      review-(?:risk|resilience|readability|reliability|refuter) [^\n]* \(not installed\) [^\n]*\n`), ""},
	{regexp.MustCompile(`,\n    \{\n      "runtime": "[a-z]+",\n      "component": "review-models",\n      "item": "model-ladder@user",\n      "label": "review-[^\n]*",\n      "path": "[^\n]*",\n      "action": "skip",\n      "reason": "not installed"\n    \}`), ""},
	// The help text.
	{regexp.MustCompile(`(?m)^(  --component <id> .*\| read-guard) \| review-models \(`), "$1 ("},
	{regexp.MustCompile(`(?m)^  --review <lens>=<tier> [^\n]*\n`), ""},
	// The item description.
	{regexp.MustCompile(`(ladder agents, skill, instructions, read guard), review models\.`), "$1."},
	// The last section of the routing skill.
	{regexp.MustCompile(`\n## Gentle AI reviews\n\nGentle AI review agents [^\n]*\n\z`), ""},
}

// WithoutReviewModels cuts the removed review-models feature out of a recorded text.
func WithoutReviewModels(s string) string {
	for _, r := range reviewModelsRules {
		s = r.re.ReplaceAllString(s, r.with)
	}
	return s
}

// reviewModelsShas caches, by blobs directory, the digest replacer of ReviewModelsRule.
var reviewModelsShas sync.Map

// ReviewModelsRule is WithoutReviewModels for the goldens whose files are in blobsDir: it also
// rewrites the recorded digest of every routing skill to the digest of the skill without its
// removed section, as the manifests and trees hold it.
func ReviewModelsRule(blobsDir string) (func(string) string, error) {
	shas, ok := reviewModelsShas.Load(blobsDir)
	if !ok {
		entries, err := os.ReadDir(blobsDir)
		if err != nil {
			return nil, err
		}
		var pairs []string
		for _, e := range entries {
			data, err := os.ReadFile(filepath.Join(blobsDir, e.Name()))
			if err != nil {
				return nil, err
			}
			text := string(data)
			if !strings.HasPrefix(text, "---\nname: model-ladder\n") {
				continue
			}
			if cut := WithoutReviewModels(text); cut != text {
				pairs = append(pairs, e.Name(), sha256Hex([]byte(cut)))
			}
		}
		shas, _ = reviewModelsShas.LoadOrStore(blobsDir, strings.NewReplacer(pairs...))
	}
	repl := shas.(*strings.Replacer)
	return func(s string) string { return repl.Replace(WithoutReviewModels(s)) }, nil
}
