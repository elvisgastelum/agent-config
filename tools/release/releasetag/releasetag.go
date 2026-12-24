// Package releasetag validates the tag a release.yml run is asked to publish
// and allocates the next -dev.N or -exp.N number on the next branch, and the
// next -gueyp.exp.N number on the gueyp branch.
package releasetag

import (
	"bufio"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// Result is the tag to release and whether the workflow must create it.
type Result struct {
	Tag    string
	Create bool
}

// Identity returns the signer workflow identity for a repo and ref.
func Identity(repo, ref string) string {
	return "https://github.com/" + repo + "/.github/workflows/release.yml@" + ref
}

// ParseTagList reads tag names or `git ls-remote --tags` output and returns
// the deduplicated tag names, without refs/tags/ or ^{}.
func ParseTagList(r io.Reader) []string {
	var tags []string
	seen := map[string]bool{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 0 {
			continue
		}
		name := fields[len(fields)-1]
		name = strings.TrimPrefix(name, "refs/tags/")
		name = strings.TrimSuffix(name, "^{}")
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		tags = append(tags, name)
	}
	return tags
}

// Resolve validates input for ref and returns the tag to release.
func Resolve(ref, input string, existing []string, attestOnly bool) (Result, error) {
	switch ref {
	case "refs/heads/main":
		if v, ok := parse(input); !ok || v.channel != "" {
			return Result{}, fmt.Errorf("main releases only stable vX.Y.Z, got: %s", input)
		}
		return Result{Tag: input}, nil
	case "refs/heads/next":
		return resolveNext(input, existing, attestOnly)
	case "refs/heads/gueyp":
		return resolveGueyp(input, existing, attestOnly)
	}
	return Result{}, fmt.Errorf("release.yml runs only from main, next or gueyp, got: %s", ref)
}

// gueypChannel is the only channel the gueyp branch releases.
const gueypChannel = "gueyp.exp"

// resolveGueyp accepts vX.Y.Z-gueyp.exp (numbered automatically),
// vX.Y.Z-gueyp.exp.N (an existing tag, or any for attest-only) and, for a
// push to gueyp, an empty input: the base is then the highest stable vX.Y.Z
// tag in existing, so the first gueyp release after v0.30.0 is
// v0.30.0-gueyp.exp.1.
func resolveGueyp(input string, existing []string, attestOnly bool) (Result, error) {
	if input == "" {
		if attestOnly {
			return Result{}, fmt.Errorf("attest_only needs a full tag such as vX.Y.Z-gueyp.exp.N, got an empty tag")
		}
		base, ok := highestStable(existing)
		if !ok {
			return Result{}, fmt.Errorf("gueyp releases need a stable vX.Y.Z tag to number from, found none")
		}
		input = "v" + base + "-" + gueypChannel
	}
	v, ok := parse(input)
	if !ok || v.channel != gueypChannel {
		return Result{}, fmt.Errorf("gueyp releases only vX.Y.Z-gueyp.exp[.N], got: %s", input)
	}
	return number(v, input, existing, attestOnly, "vX.Y.Z-gueyp.exp", "vX.Y.Z-gueyp.exp.N")
}

func resolveNext(input string, existing []string, attestOnly bool) (Result, error) {
	v, ok := parse(input)
	if !ok || (v.channel != "dev" && v.channel != "exp") {
		return Result{}, fmt.Errorf("next releases only vX.Y.Z-dev[.N] or vX.Y.Z-exp[.N], got: %s", input)
	}
	return number(v, input, existing, attestOnly, "vX.Y.Z-dev or vX.Y.Z-exp", "vX.Y.Z-dev.N")
}

// number returns input when it is a full tag that exists (or any full tag
// for attest-only), or the base form numbered one above the highest existing
// N of the same core and channel. base names the base forms and full a full
// form, for errors.
func number(v version, input string, existing []string, attestOnly bool, base, full string) (Result, error) {
	if v.n != 0 {
		if attestOnly {
			return Result{Tag: input}, nil
		}
		for _, t := range existing {
			if t == input {
				return Result{Tag: input}, nil
			}
		}
		return Result{}, fmt.Errorf("%s does not exist; give %s to number it automatically", input, base)
	}
	if attestOnly {
		return Result{}, fmt.Errorf("attest_only needs a full tag such as %s, got: %s", full, input)
	}
	highest := 0
	for _, t := range existing {
		e, ok := parse(t)
		if ok && e.core == v.core && e.channel == v.channel && e.n > highest {
			highest = e.n
		}
	}
	return Result{Tag: fmt.Sprintf("v%s-%s.%d", v.core, v.channel, highest+1), Create: true}, nil
}

// highestStable returns the core of the highest stable vX.Y.Z in tags,
// compared numerically.
func highestStable(tags []string) (string, bool) {
	var best []int
	var core string
	for _, t := range tags {
		v, ok := parse(t)
		if !ok || v.channel != "" {
			continue
		}
		nums := make([]int, 3)
		for i, p := range strings.Split(v.core, ".") {
			n, err := strconv.Atoi(p)
			if err != nil {
				nums = nil
				break
			}
			nums[i] = n
		}
		if nums == nil {
			continue
		}
		if best == nil || slices.Compare(nums, best) > 0 {
			best, core = nums, v.core
		}
	}
	return core, best != nil
}

// version is a parsed tag; channel is empty for stable, n is 0 for base form.
type version struct {
	core    string
	channel string
	n       int
}

// parse accepts vX.Y.Z, vX.Y.Z-dev|exp|gueyp.exp and
// vX.Y.Z-dev|exp|gueyp.exp.N, nothing else.
func parse(s string) (version, bool) {
	rest, ok := strings.CutPrefix(s, "v")
	if !ok {
		return version{}, false
	}
	core, pre, hasPre := strings.Cut(rest, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return version{}, false
	}
	for _, p := range parts {
		if !isNumber(p) {
			return version{}, false
		}
	}
	v := version{core: core}
	if !hasPre {
		return v, true
	}
	channel := pre
	if rest, ok := strings.CutPrefix(pre, gueypChannel); ok && (rest == "" || rest[0] == '.') {
		channel = gueypChannel
	}
	num, hasNum := "", false
	if channel == gueypChannel {
		num, hasNum = strings.CutPrefix(pre[len(gueypChannel):], ".")
	} else {
		channel, num, hasNum = strings.Cut(pre, ".")
	}
	if channel != "dev" && channel != "exp" && channel != gueypChannel {
		return version{}, false
	}
	v.channel = channel
	if hasNum {
		if !isNumber(num) || num == "0" {
			return version{}, false
		}
		n, err := strconv.Atoi(num)
		if err != nil {
			return version{}, false
		}
		v.n = n
	}
	return v, true
}

// isNumber reports a non-negative decimal without leading zeros.
func isNumber(s string) bool {
	if s == "" || (len(s) > 1 && s[0] == '0') {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// TagRef is a tag and the commit it points at.
type TagRef struct {
	Name   string
	Commit string
}

// ParseTagRefs reads `git ls-remote --tags` output and returns each tag with
// its commit, in first-seen order. An annotated tag's peeled ^{} line wins
// over the tag object's own line, so Commit is always a commit.
func ParseTagRefs(r io.Reader) []TagRef {
	var refs []TagRef
	index := map[string]int{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[len(fields)-1], "refs/tags/")
		name, peeled := strings.CutSuffix(name, "^{}")
		if name == "" {
			continue
		}
		if i, ok := index[name]; ok {
			if peeled {
				refs[i].Commit = fields[0]
			}
			continue
		}
		index[name] = len(refs)
		refs = append(refs, TagRef{Name: name, Commit: fields[0]})
	}
	return refs
}

// IsAncestor reports whether commit a is an ancestor of commit b or the
// same commit, as `git merge-base --is-ancestor a b` does.
type IsAncestor func(a, b string) (bool, error)

// Stale reports whether a numbered tag on tag's line (the same channel)
// already contains sha, and returns that tag; checking the highest version
// first. A release run whose commit is stale must not publish: queued runs
// can execute out of commit order, and numbering N at run time would
// otherwise give an older commit a higher tag. Every tag on the line is
// checked, not only the highest, so a line already numbered out of order
// still refuses a commit an earlier tag holds. When nothing contains sha it
// returns the highest tag on the line, or no tag when the line is empty.
func Stale(tag, sha string, refs []TagRef, isAncestor IsAncestor) (TagRef, bool, error) {
	v, ok := parse(tag)
	if !ok || v.channel == "" {
		return TagRef{}, false, fmt.Errorf("no release line for tag: %s", tag)
	}
	type lineTag struct {
		ref TagRef
		v   version
	}
	var line []lineTag
	for _, r := range refs {
		e, ok := parse(r.Name)
		if ok && e.channel == v.channel && e.n != 0 {
			line = append(line, lineTag{r, e})
		}
	}
	if len(line) == 0 {
		return TagRef{}, false, nil
	}
	slices.SortStableFunc(line, func(a, b lineTag) int { return compare(b.v, a.v) })
	for _, l := range line {
		if l.ref.Commit == "" {
			return l.ref, false, fmt.Errorf("tag %s has no commit", l.ref.Name)
		}
		contained, err := isAncestor(sha, l.ref.Commit)
		if err != nil {
			return l.ref, false, fmt.Errorf("checking %s against %s (%s): %w", sha, l.ref.Name, l.ref.Commit, err)
		}
		if contained {
			return l.ref, true, nil
		}
	}
	return line[0].ref, false, nil
}

// compare orders versions of one channel by core, numerically, then by N.
func compare(a, b version) int {
	return slices.Compare(append(coreNumbers(a.core), a.n), append(coreNumbers(b.core), b.n))
}

// coreNumbers splits a parsed X.Y.Z core into its numbers.
func coreNumbers(core string) []int {
	var nums []int
	for _, p := range strings.Split(core, ".") {
		n, _ := strconv.Atoi(p)
		nums = append(nums, n)
	}
	return nums
}
