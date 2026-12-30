// Package secretscan finds secrets in text that is about to be shared. It is the one scanner of plan files:
// `agi run plan publish` and the plan repo use it. It says where a secret is and of what kind, never what it is.
package secretscan

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Pattern is one kind of secret.
type Pattern struct {
	Kind  string
	Re    *regexp.Regexp
	Valid func(match string) bool // nil: every match counts
	// needles are lower case texts of which a match holds at least one, whatever its case. Most files have
	// none, and to look for them is much faster than Re.
	needles []string
}

func hasDigit(s string) bool { return strings.ContainsAny(s, "0123456789") }

const keyBlock = "private key block"

// Patterns is the one list of secret shapes that Scan and Redact know:
//   - GitHub token: ghp_, gho_, ghu_, ghs_, ghr_ and github_pat_ values
//   - GitLab token: glpat- values
//   - AWS access key id: AKIA or ASIA and 16 more capitals or digits
//   - Slack token: xoxa-, xoxb-, xoxp-, xoxr-, xoxs- values
//   - Slack webhook: a hooks.slack.com/services/ URL
//   - sk- API key (OpenAI, Anthropic): sk- or sk-ant- and 20 or more characters, with a digit
//   - private key block: a "BEGIN ... PRIVATE KEY" line, also of PGP
//   - Bearer token: "bearer" and a 16+ character value with a digit
//   - Authorization header value: authorization, a colon or equals and a 16+ character value with a digit
var Patterns = []Pattern{
	{Kind: "GitHub token", Re: regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{22,})`),
		needles: []string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_"}},
	{Kind: "GitLab token", Re: regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`), needles: []string{"glpat-"}},
	{Kind: "AWS access key id", Re: regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`), needles: []string{"akia", "asia"}},
	{Kind: "Slack token", Re: regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`), needles: []string{"xox"}},
	{Kind: "Slack webhook", Re: regexp.MustCompile(`\bhooks\.slack\.com\s?/services\s?/T[A-Z0-9]+\s?/B[A-Z0-9]+\s?/[A-Za-z0-9]+`), needles: []string{"hooks.slack.com"}},
	{Kind: "sk- API key (OpenAI, Anthropic)", Re: regexp.MustCompile(`\bsk-(?:ant-)?[A-Za-z0-9_-]{20,}`), Valid: hasDigit, needles: []string{"sk-"}},
	{Kind: keyBlock, Re: regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`), needles: []string{"private key"}},
	{Kind: "Bearer token", Re: regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/-]{16,}=*`), Valid: hasDigit, needles: []string{"bearer"}},
	{Kind: "Authorization header value", Re: regexp.MustCompile(`(?i)\bauthorization\s*["']?\s*[:=]\s*["']?\s*(?:(?:basic|token|bearer)\s+)?[A-Za-z0-9._~+/-]{16,}=*`), Valid: hasDigit, needles: []string{"authorization"}},
}

// TokenKind is the Kind of a match of a stored credential.
const TokenKind = "a stored agi credential"

// Secret is the text of a match. It does not print: fmt shows [redacted] for it, whatever the verb.
type Secret string

func (Secret) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, redacted) }

// MarshalText keeps it out of JSON too.
func (Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }

const redacted = "[redacted]"

// Match is where Scan found a secret.
type Match struct {
	File string
	Line int
	Kind string
	Text Secret // without its white space, so it is the same in Markdown and in JSON
}

// String names the place and the kind.
func (m Match) String() string { return fmt.Sprintf("%s:%d: %s", m.File, m.Line, m.Kind) }

// Scan looks for secrets in data, the content of file: every match of Patterns and every stored token (raw
// or JSON-escaped). The JSON escapes of white space, / and other ASCII characters read as separators, so a
// value after one is still found. Matches are sorted by line and kind, each text once per line and kind.
//
// Data with NUL bytes is also read without them, which finds the ASCII in UTF-16 text.
func Scan(file string, data []byte, tokens []string) []Match {
	out := scan(file, data, tokens)
	if bytes.IndexByte(data, 0) >= 0 {
		seen := map[Match]bool{}
		for _, m := range out {
			seen[m] = true
		}
		for _, m := range scan(file, bytes.ReplaceAll(data, []byte{0}, nil), tokens) {
			if !seen[m] {
				out = append(out, m)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}

func scan(file string, data []byte, tokens []string) []Match {
	// A no-break space, as in text copied from a web page, counts as a space. This keeps the offsets.
	norm := bytes.ReplaceAll(unescape(data), []byte("\u00a0"), []byte("  "))
	seen := map[Match]bool{}
	var out []Match
	for _, p := range Patterns {
		if !p.mayMatch(norm) {
			continue
		}
		lines := lineCounter{data: data}
		for _, loc := range p.Re.FindAllIndex(norm, -1) {
			text := string(norm[loc[0]:loc[1]])
			if p.Valid != nil && !p.Valid(text) {
				continue
			}
			m := Match{File: file, Line: lines.at(loc[0]), Kind: p.Kind, Text: plain(p.Kind, text, norm[loc[1]:])}
			if !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	for _, tok := range tokens {
		if tok == "" {
			continue
		}
		forms := [][]byte{[]byte(tok)}
		if esc, err := json.Marshal(tok); err == nil && len(esc) >= 2 {
			forms = append(forms, esc[1:len(esc)-1])
		}
		for _, hay := range [][]byte{data, norm} {
			for _, f := range forms {
				lines := lineCounter{data: data}
				for from := 0; from < len(hay); {
					i := bytes.Index(hay[from:], f)
					if i < 0 {
						break
					}
					m := Match{File: file, Line: lines.at(from + i), Kind: TokenKind, Text: Secret(tok)}
					if !seen[m] {
						seen[m] = true
						out = append(out, m)
					}
					from += i + len(f)
				}
			}
		}
	}
	return out
}

func (p Pattern) mayMatch(data []byte) bool {
	return slices.ContainsFunc(p.needles, func(n string) bool { return containsFold(data, n) })
}

// containsFold reports whether data holds needle, which is lower case ASCII, in any case. It looks for one
// character that is rare in text, since bytes.IndexByte is fast.
func containsFold(data []byte, needle string) bool {
	at, rank := 0, -1
	for i := range len(needle) {
		if r := strings.IndexByte("etaoinshrdlucm/.wfygpb kvj-_xqz", needle[i]); r > rank {
			at, rank = i, r
		}
	}
	rare := []byte{needle[at]}
	if up := bytes.ToUpper(rare); up[0] != rare[0] {
		rare = append(rare, up[0])
	}
	for _, c := range rare {
		for from := 0; ; {
			i := bytes.IndexByte(data[from:], c)
			if i < 0 {
				break
			}
			start := from + i - at
			if start >= 0 && start+len(needle) <= len(data) && equalFold(data[start:start+len(needle)], needle) {
				return true
			}
			from += i + 1
		}
	}
	return false
}

func equalFold(data []byte, lower string) bool {
	for i, c := range data {
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lower[i] {
			return false
		}
	}
	return true
}

// plain is the text of a match as it is compared, with after, the data that follows it. The first line of a key
// block is the same for every key, so the text of one goes on with the parts of the key itself. An example without a
// key has none, whatever prose or JSON is around it.
func plain(kind, text string, after []byte) Secret {
	parts := strings.Fields(text)
	if kind == keyBlock {
		if end := bytes.Index(after, []byte("-----")); end >= 0 {
			after = after[:end]
		}
		after = escaped.ReplaceAll(after, []byte("$1"))
		for _, run := range keyPart.FindAll(noKey.ReplaceAllFunc(after, dropName), -1) {
			if bytes.ContainsAny(run, "0123456789") && bytes.ContainsAny(run, lower) && bytes.ContainsAny(run, strings.ToUpper(lower)) {
				parts = append(parts, string(run))
			}
		}
	}
	return Secret(strings.Join(parts, ""))
}

const lower = "abcdefghijklmnopqrstuvwxyz"

var keyPart = regexp.MustCompile(`[A-Za-z0-9+/=]{40,}`) // the lines of a key have 64 characters or more

// escaped finds the characters of a key that JSON may escape, which unescape leaves behind spaces.
var escaped = regexp.MustCompile(` +([/+=])`)

// noKey are texts that can look like a line of a key: a link, a hash, and a path or name with a dot in it. A name
// can also stand right before a line, as in 1.MIIE, so dropName keeps what has a whole line of a key.
var (
	noKey   = regexp.MustCompile(`https?://[^\s"]+|\bsha(?:1|256|384|512)-[A-Za-z0-9/+=]+|[A-Za-z0-9/+=]+(?:\.[A-Za-z0-9/+=]+)+`)
	noName  = regexp.MustCompile(`^(?:https?://|sha[0-9]+-)`)
	keyLine = regexp.MustCompile(`[A-Za-z0-9/+=]{64}`)
)

func dropName(text []byte) []byte {
	if !noName.Match(text) && keyLine.Match(text) {
		return text
	}
	return []byte(" ")
}

// lineCounter counts lines up to offsets that only grow.
type lineCounter struct {
	data        []byte
	from, lines int
}

func (c *lineCounter) at(off int) int {
	c.lines += bytes.Count(c.data[c.from:off], []byte{'\n'})
	c.from = off
	return 1 + c.lines
}

// unescape returns data with the same length where backslashes are spaces, and so is the letter of an escape for
// white space. \u00XX is spaces and its character, and any other \uXXXX only spaces. So offsets hold and \b works
// after an escape, also after one that was escaped again. It returns data itself when there is no backslash.
func unescape(data []byte) []byte {
	if bytes.IndexByte(data, '\\') < 0 {
		return data
	}
	out := slices.Clone(data)
	for i := 0; i < len(data); i++ {
		if data[i] != '\\' {
			continue
		}
		out[i] = ' '
		rest := data[i+1:]
		if len(rest) == 0 {
			break
		}
		switch rest[0] {
		case 'n', 'r', 't', 'f':
			out[i+1] = ' '
		case 'b':
			if len(rest) < 6 || !equalFold(rest[:6], "bearer") { // such as DOMAIN\bearer
				out[i+1] = ' '
			}
		case 'u':
			if len(rest) < 5 {
				continue
			}
			v, err := strconv.ParseUint(string(rest[1:5]), 16, 16)
			if err != nil {
				continue
			}
			copy(out[i+1:], "     ")
			if ' ' < v && v < 0x7f && v != '\\' {
				out[i+5] = byte(v)
			}
			i += 5
		}
	}
	return out
}

// wholeKey is a private key block up to its end, or all that follows when it has none.
var wholeKey = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----.*?(?:-----END [A-Z0-9 ]*-----|$)`)

// Redact replaces every stored token and every match of Patterns in s.
func Redact(s string, tokens []string) string {
	for _, t := range tokens {
		if t != "" {
			s = strings.ReplaceAll(s, t, redacted)
		}
	}
	s = wholeKey.ReplaceAllString(s, redacted)
	for _, p := range Patterns {
		s = p.Re.ReplaceAllStringFunc(s, func(m string) string {
			if p.Valid != nil && !p.Valid(m) {
				return m
			}
			return redacted
		})
	}
	return s
}
