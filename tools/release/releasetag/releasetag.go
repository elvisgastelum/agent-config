// Package releasetag validates the tag a release.yml run is asked to publish
// and allocates the next -dev.N or -exp.N number on the next branch.
package releasetag

import (
	"bufio"
	"fmt"
	"io"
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
	}
	return Result{}, fmt.Errorf("release.yml runs only from main or next, got: %s", ref)
}

func resolveNext(input string, existing []string, attestOnly bool) (Result, error) {
	v, ok := parse(input)
	if !ok || v.channel == "" {
		return Result{}, fmt.Errorf("next releases only vX.Y.Z-dev[.N] or vX.Y.Z-exp[.N], got: %s", input)
	}
	if v.n != 0 {
		if attestOnly {
			return Result{Tag: input}, nil
		}
		for _, t := range existing {
			if t == input {
				return Result{Tag: input}, nil
			}
		}
		return Result{}, fmt.Errorf("%s does not exist; give vX.Y.Z-dev or vX.Y.Z-exp to number it automatically", input)
	}
	if attestOnly {
		return Result{}, fmt.Errorf("attest_only needs a full tag such as vX.Y.Z-dev.N, got: %s", input)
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

// version is a parsed tag; channel is empty for stable, n is 0 for base form.
type version struct {
	core    string
	channel string
	n       int
}

// parse accepts vX.Y.Z, vX.Y.Z-dev|exp and vX.Y.Z-dev|exp.N, nothing else.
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
	channel, num, hasNum := strings.Cut(pre, ".")
	if channel != "dev" && channel != "exp" {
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
