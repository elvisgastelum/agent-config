package verify

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/version"
)

// tableValues returns, for each row of the "Stable constants" table of
// docs/verify.md, the first backticked value of the value cell by row label.
func tableValues(t *testing.T) map[string]string {
	t.Helper()
	data, err := os.ReadFile("../../docs/verify.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(data), "## Stable constants")
	if !ok {
		t.Fatal("docs/verify.md has no Stable constants section")
	}
	rows := map[string]string{}
	for _, line := range strings.Split(rest, "\n") {
		if strings.HasPrefix(line, "## ") {
			break
		}
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.SplitN(strings.Trim(line, "| "), "|", 2)
		if len(cells) != 2 {
			continue
		}
		label := strings.TrimSpace(cells[0])
		_, after, ok := strings.Cut(cells[1], "`")
		if !ok {
			continue
		}
		value, _, ok := strings.Cut(after, "`")
		if !ok {
			continue
		}
		rows[label] = value
	}
	if len(rows) == 0 {
		t.Fatal("Stable constants table is missing")
	}
	return rows
}

func TestDocsMatchConstants(t *testing.T) {
	rows := tableValues(t)
	get := func(label string) string {
		v, ok := rows[label]
		if !ok {
			t.Fatalf("docs/verify.md table has no row %q", label)
		}
		return v
	}
	if got := get("Checksums signature bundle asset"); got != BundleAsset {
		t.Errorf("bundle asset = %q, code has %q", got, BundleAsset)
	}
	if got := get("OIDC issuer"); got != Issuer {
		t.Errorf("issuer = %q, code has %q", got, Issuer)
	}
	// Each identity row names its release line ("main line" or "gueyp line"),
	// and the rows of a line are exactly IdentitiesFor(line).
	ids := map[string][]string{}
	for label, v := range rows {
		if !strings.HasPrefix(label, "Certificate identity") {
			continue
		}
		var line string
		for _, l := range []string{version.LineMain, version.LineGueyp} {
			if strings.Contains(label, l+" line") {
				line = l
			}
		}
		if line == "" {
			t.Errorf("identity row %q names no release line", label)
			continue
		}
		ids[line] = append(ids[line], v)
	}
	for _, line := range []string{version.LineMain, version.LineGueyp} {
		got, want := slices.Clone(ids[line]), slices.Clone(IdentitiesFor(line))
		slices.Sort(got)
		slices.Sort(want)
		if len(want) == 0 || !slices.Equal(got, want) {
			t.Errorf("%s line: docs list %q, code has %q", line, got, want)
		}
	}
	if len(ids) != 2 {
		t.Errorf("docs list identities for %d lines, want 2", len(ids))
	}
}
