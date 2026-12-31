package planstore

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/secretscan"
)

func TestChoosePrefix(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, taken, want string }{
		{"rag", "", "RAG"},
		{"ragtime", "", "RAG"},
		{"readable-plan-ids-v2", "", "RPI"},
		{"s3-to-gcs-copy", "", "STG"},
		{"team-sync", "", "TES"},
		{"a-team", "", "ATE"},
		{"a-b", "", "ABX"},
		{"ui", "", "UIX"},
		{"x", "", "XXX"},
		{"2026", "", "XXX"},
		{"prd", "", "PRA"}, // the ids of PRDs have those letters
		{"product-road-draft", "", "PRR"},
		{"ragtime", "RAG", "RAT"},
		{"ragtime", "RAG RAT RAI RAM RAE", "RAA"},
		{"team-sync", "TES", "TEY"},
		{"readable-plan-ids", "RPI", "RPD"},
		{"ui", "UIX", "UIA"},
	} {
		got, err := choosePrefix(c.name, func(p string) bool { return strings.Contains(c.taken, p) })
		if err != nil || got != c.want {
			t.Errorf("choosePrefix(%q) without %q = %q, %v; want %q", c.name, c.taken, got, err, c.want)
		}
	}
	got, err := choosePrefix("rag", func(p string) bool { return strings.HasPrefix(p, "RA") })
	if err != nil || got != "RBA" {
		t.Errorf("without RA?: %q, %v", got, err)
	}
	if got, err := choosePrefix("rag", func(p string) bool { return p[0] == 'R' }); err != nil || got != "AAA" {
		t.Errorf("without R??: %q, %v", got, err)
	}
	if got, err := choosePrefix("rag", func(string) bool { return true }); err == nil {
		t.Errorf("without any: %q", got)
	}
}

func TestCleanPrefix(t *testing.T) {
	t.Parallel()
	for _, typed := range []string{"RAG", "rag", "Rag"} {
		if got, err := cleanPrefix(typed); err != nil || got != "RAG" {
			t.Errorf("cleanPrefix(%q) = %q, %v", typed, got, err)
		}
	}
	for _, typed := range []string{"", "RA", "RAGS", "R4G", "RA-", "RÄG", "ſag", " RAG", "prd"} {
		if got, err := cleanPrefix(typed); !errors.Is(err, ErrInvalidNew) {
			t.Errorf("cleanPrefix(%q) = %q, %v", typed, got, err)
		}
	}
}

func TestReadableIDs(t *testing.T) {
	t.Parallel()
	g := &idGen{random: randomUint64}
	seen := map[string]bool{}
	for range 20_000 {
		id := g.readable("RAG")
		code, ok := strings.CutPrefix(id, "RAG-")
		if !ok || len(code) != codeLen || strings.Trim(code, codeDigits) != "" || strings.Trim(code, "0123456789") == "" {
			t.Fatalf("%q", id)
		}
		if seen[id] {
			t.Fatalf("%s twice", id)
		}
		seen[id] = true
	}
}

// numbers returns a random source that gives the codes in turn.
func numbers(codes ...string) func() uint64 {
	return func() (r uint64) {
		for i := codeLen - 1; i >= 0; i-- {
			r = r<<5 | uint64(strings.IndexByte(codeDigits, codes[0][i]))
		}
		codes = codes[1:]
		return r
	}
}

func TestReadableIDSkips(t *testing.T) {
	t.Parallel()
	a, b, digits := strings.Repeat("A", codeLen), strings.Repeat("B", codeLen), strings.Repeat("7", codeLen)
	g := &idGen{random: numbers(digits, a, a, b)}
	if id := g.readable("RAG"); id != "RAG-"+a {
		t.Fatalf("%s: a code without a letter looks like a ticket of a tracker", id)
	}
	if id := g.readable("RAG"); id != "RAG-"+b {
		t.Fatalf("%s after RAG-%s", id, a)
	}

	g = &idGen{random: numbers(a, a, b)}
	g.take([]string{"RAG-" + a})
	if id := g.readable("FEX"); id != "FEX-"+a {
		t.Fatalf("%s: other letters make another id", id)
	}
	if id := g.readable("RAG"); id != "RAG-"+b || !g.made(id) {
		t.Fatalf("%s, but RAG-%s was taken", id, a)
	}
	g.take([]string{"RAG-" + b})
	if g.made("RAG-"+a) || !g.made("RAG-"+b) {
		t.Fatal("made tells its own ids from the ones it was told")
	}
}

// TestSecretScanLeavesReadableIDs: a random code must not stop a write because it looks like a secret.
func TestSecretScanLeavesReadableIDs(t *testing.T) {
	t.Parallel()
	g := &idGen{random: randomUint64}
	var text strings.Builder
	for _, prefix := range []string{"RAG", "SKI", "GHP", "API", "KEY", "AWS", "XOX"} {
		for range 3_000 {
			id := g.readable(prefix)
			_, _ = fmt.Fprintf(&text, "{\"id\": %q, \"epic_id\": %q, \"scope\": \"ticket:%s\"}\n%s token=%s, key: %s\n", id, id, id, strings.ToLower(id), id, id)
		}
	}
	if found := secretscan.Scan("tickets/x.json", []byte(text.String()), nil); len(found) > 0 {
		t.Errorf("%d ids look like secrets, the first in line %d as %s", len(found), found[0].Line, found[0].Kind)
	}
}
