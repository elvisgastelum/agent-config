package prd

import (
	"path/filepath"
	"testing"
)

func TestReplaceID(t *testing.T) {
	const old, id = "PRD-WEB-001", "PRD-WEB-002"
	for in, want := range map[string]string{
		"PRD-WEB-001":                 id,
		"prd-web-001, Prd-Web-001.":   id + ", " + id + ".",
		"(PRD-WEB-001)/PRD-WEB-001\n": "(" + id + ")/" + id + "\n",
		"PRD-WEB-0012":                "PRD-WEB-0012",
		"X-PRD-WEB-001":               "X-PRD-WEB-001",
		"xPRD-WEB-001 PRD-WEB-001_a":  "xPRD-WEB-001 PRD-WEB-001_a",
		"PRD-WEB-001-a 1PRD-WEB-001":  "PRD-WEB-001-a 1PRD-WEB-001",
	} {
		if got := string(replaceID([]byte(in), old, id)); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestIDOf(t *testing.T) {
	for in, want := range map[string]string{
		"---\nid: prd-web-001\n---\n":                 "PRD-WEB-001",
		"---\nid: PRD-WEB-001\ntitle: [\n---\n":       "PRD-WEB-001",
		"---\n\"id\": 'PRD-WEB-001' # x\nt: [\n---\n": "PRD-WEB-001",
		"---\nid: <PRD-PRODUCTO-NNN>\n---\n":          "",
		"---\nid: PRD-WEB-x\n---\n":                   "",
		"---\ntitle: t\n---\n":                        "",
		"id: PRD-WEB-001\n":                           "",
	} {
		if got := idOf([]byte(in)); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestNextNumber(t *testing.T) {
	ids := []string{"", "PRD-WEB-002", "PRD-WEB-010", "PRD-WEB-POS-050", "PRD-APP-099"}
	for product, want := range map[string]string{"web": "PRD-WEB-011", "web-pos": "PRD-WEB-POS-051", "new": "PRD-NEW-001"} {
		if got := nextNumber(product, ids); got != want {
			t.Errorf("%s: got %s, want %s", product, got, want)
		}
	}
}

func TestNextInRepo(t *testing.T) {
	root := t.TempDir()
	next := func(want string) {
		t.Helper()
		if got, err := NextInRepo(root, "web"); err != nil || got != want {
			t.Errorf("got %q, %v; want %s", got, err, want)
		}
	}
	next("PRD-WEB-001")
	writePRD(t, filepath.Join(root, "prds", "web"), "a.md", "PRD-WEB-002")
	next("PRD-WEB-003")
	writePRD(t, filepath.Join(root, "prds", "web"), "bad.md", "PRD-WEB-007\nx: [")
	next("PRD-WEB-008")
}

func TestSameIDs(t *testing.T) {
	dir := t.TempDir()
	path := writePRD(t, dir, "a.md", "PRD-WEB-001")
	writePRD(t, dir, "b.md", "PRD-WEB-002")
	writePRD(t, dir, ".hidden.md", "PRD-WEB-001")
	check := func(data string, want int) []Failure {
		t.Helper()
		fails, err := SameIDs(path, []byte(data))
		if err != nil || len(fails) != want {
			t.Fatalf("got %+v, %v; want %d", fails, err, want)
		}
		return fails
	}
	check("---\nid: PRD-WEB-001\n---\n", 0)
	check("no id\n", 0)
	writePRD(t, dir, "c.md", "prd-web-001")
	got := check("---\ntitle: t\nid: PRD-WEB-001\n---\n", 1)[0]
	if got.Line != 3 || got.Msg != "the id PRD-WEB-001 is also the one of c.md; the later PRD takes the next number" {
		t.Errorf("got %+v", got)
	}
}
