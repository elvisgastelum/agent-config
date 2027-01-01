package golden

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
)

// Rule documents one normalisation token.
type Rule struct {
	Token       string
	Description string
}

// Rules lists every token the normaliser can emit.
func Rules() []Rule {
	return []Rule{
		{"<HOME>", "sandbox HOME directory"},
		{"<PROJECT>", "sandbox project directory"},
		{"<BIN>", "sandbox PATH directory"},
		{"<TMP>", "sandbox root directory"},
		{"<TS>", "TypeScript checkout directory"},
		{"<NODE>", "real node binary path"},
		{"<STAMP>", "backup directory stamp (YYYY-MM-DDTHH-MM-SS-mmmZ); the first distinct stamp in a sandbox"},
		{"<STAMP-N>", "second and later groups of backup stamps in one sandbox; stamps registered by one command share a token"},
		{"<TIMESTAMP>", "ISO 8601 timestamp"},
		{"<VERSION>", "TypeScript package version in version fields and 'at <version>' text"},
		{"<NODE_VERSION>", "node --version string"},
		{"<GIT_BASH_PATH>", "the Git Bash path the Windows doctor check found (RIG-107)"},
		{"claude-{sonnet,opus}-5-5", "claude-sonnet-5-6 and claude-opus-5-6, bare or anthropic/-prefixed, written as their 5-5 ids so the 5-5 goldens stay valid (RIG-179)"},
		{"agent-config {delegate,fix-claude-code}", "the exact phrases of the ladder, t3 and macfix texts that name agi run delegate and agi run fix-claude-code, written as TypeScript 0.26 recorded them (IPT-45)"},
		{"(for example gentle-pi)", "the Pi subagents doctor detail and the end of the ladder skill, written as TypeScript 0.26 recorded them with their Gentle AI mentions"},
		{"<sha256>", "raw file digests replaced by digests of normalised content"},
	}
}

var (
	stampRe     = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}-\d{2}-\d{2}-\d{3}Z`)
	timestampRe = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})`)
	// The Windows doctor check (RIG-107) prints the machine's Git Bash path:
	// "found, C:\Program Files\Git\usr\bin\bash.exe".
	gitBashPathRe = regexp.MustCompile(`found, (?:[A-Za-z]:|/)[^\n"]*`)
	// RIG-179: the default sonnet and opus models moved to 5-6, while the frozen TypeScript goldens
	// and the Go-recorded Windows goldens hold 5-5.
	modelIDRe = regexp.MustCompile(`\bclaude-(sonnet|opus)-5-6\b`)
)

// commandPhrases maps the ladder, t3 and macfix texts' new command names back to what TypeScript
// 0.26 recorded, since its goldens are frozen (D942699239901601535). The phrases are exact, not a
// blanket "agi run delegate", because the loop, brief and continue texts and the CLI's messages say
// that too and their goldens already hold it. The goldens therefore do not catch an old name in
// these texts: TestCommandTexts in internal/items/all does (IPT-45).
var commandPhrases = func() *strings.Replacer {
	var pairs []string
	for _, role := range []string{"read", "explore", "research", "design", "ux", "edit", "review"} {
		pairs = append(pairs, "agi run delegate "+role+" --runtime", "agent-config delegate "+role+" --runtime")
	}
	pairs = append(pairs,
		"`agi run delegate read|explore|", "`agent-config delegate read|explore|",
		"`agi run delegate` runs the agent", "`agent-config delegate` runs the agent",
		"no `agi run delegate`)", "no `agent-config delegate`)",
		"`agi run delegate` or a native agent", "`agent-config delegate` or a native agent",
		// The macfix skill and item description.
		"with `agi run fix-claude-code`", "with `agent-config fix-claude-code`",
		"`agi run fix-claude-code` repairs", "`agent-config fix-claude-code` repairs",
		"`agi run fix-claude-code` with no arguments", "`agent-config fix-claude-code` with no arguments",
		"`agi run fix-claude-code diagnose", "`agent-config fix-claude-code diagnose",
		"`agi run fix-claude-code remote", "`agent-config fix-claude-code remote",
		"`agi run fix-claude-code fix", "`agent-config fix-claude-code fix",
		"that Mac needs an `agi` with `agi run`, this item installed, and key-based ssh", "the Mac needs agent-config installed and key-based ssh",
		"hidden in the agi picker", "hidden in the agent-config picker",
		"(or `agi`, then ", "(or `agent-config`, then ",
	)
	return strings.NewReplacer(pairs...)
}()

// gentleAITexts maps the texts that stopped naming Gentle AI back to what TypeScript 0.26
// recorded, since its goldens are frozen: the Pi subagents doctor detail and the end of the ladder
// skill, which lost its Gentle AI section. The phrases are exact, so other text that looks like
// them is left alone.
var gentleAITexts = func() *strings.Replacer {
	const (
		piDetail = "install a Pi subagent extension so Pi can call ladder agents"
		lastRule = "4. Do not climb for speed. A wrong cheap answer that you then verify still costs less than starting high."
		section  = "\n\n## Gentle AI reviews\n\n" +
			"Gentle AI review agents (`review-risk`, `review-resilience`, `review-readability`, `review-reliability`, `review-refuter`) run on the rungs agent-config assigned them. The review lifecycle stays Gentle AI's: never relaunch a lens on another model yourself, and follow only the transitions the review returns. A bounded review correction is an edit like any other: hand the frozen finding as the spec to a ladder edit agent and verify it yourself before capturing the result."
	)
	return strings.NewReplacer(
		// Text that already holds the section, as the recordings do, stays as it is.
		lastRule+section, lastRule+section,
		piDetail, "install a Pi subagent extension (for example gentle-pi) so Pi can call ladder agents",
		lastRule, lastRule+section,
	)
}()

// The doctor line and JSON record of the gentle-ai check TypeScript 0.26 printed on a machine
// without gentle-ai.
const (
	gentleAILine   = "ok   gentle-ai          not installed (review-models skips)\n"
	gentleAIRecord = "    {\n      \"name\": \"gentle-ai\",\n      \"ok\": true,\n      \"detail\": \"not installed (review-models skips)\"\n    },\n"
)

// DropGentleAICheck removes one gentle-ai doctor line or JSON record from recorded stdout, and
// reports whether it removed one. Anything else is unchanged.
func DropGentleAICheck(stdout string) (string, bool) {
	for _, check := range []string{gentleAILine, gentleAIRecord} {
		if strings.HasPrefix(stdout, check) {
			return stdout[len(check):], true
		}
		if i := strings.Index(stdout, "\n"+check); i >= 0 {
			return stdout[:i+1] + stdout[i+1+len(check):], true
		}
	}
	return stdout, false
}

// Normalizer rewrites recorded text into environment-independent form.
// It is built per scenario and accumulates the sha map as files are seen.
type Normalizer struct {
	paths       *strings.Replacer
	versionJSON *regexp.Regexp
	versionAt   *regexp.Regexp
	nodeVersion string
	shas        map[string]string
	shaRepl     *strings.Replacer
	stamps      map[string]string
	stampGroups int
}

// WindowsPathForms returns the extra spellings a Windows program may print for the
// absolute path p, in order and without duplicates or p itself: the forward-slash form,
// the JSON-escaped form (every backslash doubled), and the backup volume forms (drive
// letter without the colon, then the rest, with slashes, with backslashes and JSON-escaped). A path
// without an "X:" drive prefix gets only the slash and JSON forms. Both \ and / are
// separators whatever the host OS, so this is testable anywhere.
func WindowsPathForms(p string) []string {
	if p == "" {
		return nil
	}
	back := strings.ReplaceAll(p, "/", `\`)
	fwd := strings.ReplaceAll(p, `\`, "/")
	cands := []string{fwd, strings.ReplaceAll(back, `\`, `\\`)}
	if len(p) >= 2 && p[1] == ':' && (p[0] >= 'a' && p[0] <= 'z' || p[0] >= 'A' && p[0] <= 'Z') {
		rest := strings.TrimLeft(fwd[2:], "/")
		vol := string(p[0])
		if rest != "" {
			back := strings.ReplaceAll(rest, "/", `\`)
			// The backslash volume form also appears JSON-escaped, in the manifest and in
			// --json output (backups\\<stamp>\\C\\Users\\...).
			cands = append(cands, vol+"/"+rest, vol+`\`+back, vol+`\\`+strings.ReplaceAll(back, `\`, `\\`))
		} else {
			cands = append(cands, vol)
		}
	}
	var out []string
	for _, c := range cands {
		if c != p && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

// NewNormalizer builds a normaliser for one sandbox root. An empty tsVersion
// disables the <VERSION> rules.
func NewNormalizer(root, tsDir, nodeBin, tsVersion, nodeVersion string) *Normalizer {
	type needle struct{ s, token string }
	var needles []needle
	seen := map[string]bool{}
	add := func(p, token string) {
		if p == "" {
			return
		}
		forms := []string{p}
		if real, err := filepath.EvalSymlinks(p); err == nil {
			forms = append(forms, real)
		}
		if runtime.GOOS == "windows" {
			for _, f := range forms {
				forms = append(forms, WindowsPathForms(f)...)
			}
		}
		for _, f := range forms {
			for _, n := range []string{f, strings.TrimPrefix(f, "/")} {
				if n != "" && n != "/" && !seen[n] {
					seen[n] = true
					needles = append(needles, needle{n, token})
				}
			}
		}
	}
	add(filepath.Join(root, "home"), "<HOME>")
	add(filepath.Join(root, "project"), "<PROJECT>")
	add(filepath.Join(root, "bin"), "<BIN>")
	add(root, "<TMP>")
	add(tsDir, "<TS>")
	add(nodeBin, "<NODE>")
	sort.SliceStable(needles, func(i, j int) bool {
		if len(needles[i].s) != len(needles[j].s) {
			return len(needles[i].s) > len(needles[j].s)
		}
		return needles[i].s < needles[j].s
	})
	pairs := make([]string, 0, len(needles)*2)
	for _, n := range needles {
		pairs = append(pairs, n.s, n.token)
	}
	norm := &Normalizer{
		paths:       strings.NewReplacer(pairs...),
		nodeVersion: nodeVersion,
		shas:        map[string]string{},
		stamps:      map[string]string{},
	}
	if tsVersion != "" {
		q := regexp.QuoteMeta(tsVersion)
		norm.versionJSON = regexp.MustCompile(`"version":\s*"` + q + `"`)
		norm.versionAt = regexp.MustCompile(`\bat v?` + q + `\b`)
	}
	return norm
}

// ModelIDs maps claude-sonnet-5-6 and claude-opus-5-6, bare or anthropic/-prefixed, to their 5-5
// ids and leaves every other id alone (RIG-179).
func ModelIDs(s string) string {
	return modelIDRe.ReplaceAllString(s, "claude-$1-5-5")
}

// CommandPhrases writes the command names of the ladder, t3 and macfix texts as TypeScript 0.26
// recorded them (IPT-45).
func CommandPhrases(s string) string {
	return commandPhrases.Replace(s)
}

// GentleAITexts writes the Pi subagents detail and the end of the ladder skill as TypeScript 0.26
// recorded them, with their Gentle AI mentions.
func GentleAITexts(s string) string {
	return gentleAITexts.Replace(s)
}

// Recorded applies the rules that turn Go's texts into the recorded ones: ModelIDs, then
// CommandPhrases, then GentleAITexts.
func Recorded(s string) string {
	return GentleAITexts(CommandPhrases(ModelIDs(s)))
}

var usageGuideRe = regexp.MustCompile(`(Run agent-config --help for usage\.\n)Read the guide: agi guide [a-z][a-z-]*\n\z`)

// UsageGuideLine removes the guide line that ends the stderr of a usage error, only right after the
// help line. TypeScript never printed it, so the recorded goldens do not hold it.
func UsageGuideLine(stderr string) string {
	return usageGuideRe.ReplaceAllString(stderr, "$1")
}

// base applies rules 1-4, the model-id rule, the command-name rule and the Gentle AI text rule.
func (n *Normalizer) base(s string) string {
	s = n.paths.Replace(s)
	s = stampRe.ReplaceAllStringFunc(s, n.stampToken)
	s = timestampRe.ReplaceAllString(s, "<TIMESTAMP>")
	s = gitBashPathRe.ReplaceAllString(s, "found, <GIT_BASH_PATH>")
	if n.versionJSON != nil {
		s = n.versionJSON.ReplaceAllString(s, `"version": "<VERSION>"`)
		s = n.versionAt.ReplaceAllString(s, "at <VERSION>")
	}
	if n.nodeVersion != "" {
		s = strings.ReplaceAll(s, n.nodeVersion, "<NODE_VERSION>")
	}
	return Recorded(s)
}

// nextStampToken returns <STAMP> for the first group of stamps and <STAMP-N> after it.
func (n *Normalizer) nextStampToken() string {
	n.stampGroups++
	if n.stampGroups == 1 {
		return "<STAMP>"
	}
	return fmt.Sprintf("<STAMP-%d>", n.stampGroups)
}

// stampToken maps a backup stamp to its token; an unregistered stamp starts its own group.
func (n *Normalizer) stampToken(stamp string) string {
	if tok, ok := n.stamps[stamp]; ok {
		return tok
	}
	tok := n.nextStampToken()
	n.stamps[stamp] = tok
	return tok
}

// LearnStamps registers every unseen backup stamp found in texts (one step, so one CLI
// command) under one shared token: the TS CLI stamps each backed-up file with its own clock
// reading, so one command can land in one or several stamp directories.
func (n *Normalizer) LearnStamps(texts ...string) {
	var found []string
	for _, t := range texts {
		for _, st := range stampRe.FindAllString(t, -1) {
			if _, ok := n.stamps[st]; !ok {
				found = append(found, st)
			}
		}
	}
	if len(found) == 0 {
		return
	}
	tok := n.nextStampToken()
	for _, st := range found {
		n.stamps[st] = tok
	}
}

// StampFor returns the lexically smallest real stamp registered under token, such as
// "<STAMP-2>"; false when nothing is registered under it.
func (n *Normalizer) StampFor(token string) (string, bool) {
	best, found := "", false
	for st, tok := range n.stamps {
		if tok == token && (!found || st < best) {
			best, found = st, true
		}
	}
	return best, found
}

// Text applies every rule, including the accumulated sha map.
func (n *Normalizer) Text(s string) string {
	s = n.base(s)
	if n.shaRepl != nil {
		s = n.shaRepl.Replace(s)
	}
	return s
}

// Learn records rawSHA -> sha of the base-normalised content for a file.
func (n *Normalizer) Learn(raw []byte) {
	rawSum := sha256Hex(raw)
	normSum := sha256Hex([]byte(n.base(string(raw))))
	if rawSum == normSum {
		return
	}
	n.shas[rawSum] = normSum
	keys := make([]string, 0, len(n.shas))
	for k := range n.shas {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]string, 0, len(keys)*2)
	for _, k := range keys {
		pairs = append(pairs, k, n.shas[k])
	}
	n.shaRepl = strings.NewReplacer(pairs...)
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
