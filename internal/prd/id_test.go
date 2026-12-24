package prd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePRD(t *testing.T, dir, name, id string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "# no frontmatter\n"
	if id != "" {
		body = "---\nid: " + id + "\ntitle: t\n---\nbody\n"
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPrefix(t *testing.T) {
	if got := Prefix("yoomi-pos"); got != "PRD-YOOMI-POS-" {
		t.Errorf("got %q", got)
	}
}

func TestNextIDEmpty(t *testing.T) {
	got, err := NextID(t.TempDir(), "yoomi")
	if err != nil || got != "PRD-YOOMI-001" {
		t.Errorf("got %q err %v", got, err)
	}
}

func TestNextIDGapNotFilled(t *testing.T) {
	dir := t.TempDir()
	writePRD(t, dir, "a.md", "PRD-YOOMI-001")
	writePRD(t, dir, "b.md", "PRD-YOOMI-003")
	got, err := NextID(dir, "yoomi")
	if err != nil || got != "PRD-YOOMI-004" {
		t.Errorf("got %q err %v", got, err)
	}
}

func TestNextIDIgnoresOthers(t *testing.T) {
	dir := t.TempDir()
	writePRD(t, dir, "a.md", "PRD-YOOMI-001")
	writePRD(t, dir, "b.md", "PRD-BOXHA-009")
	writePRD(t, dir, "templates/t.md", "PRD-YOOMI-050")
	writePRD(t, dir, "plain.md", "")
	got, err := NextID(dir, "yoomi")
	if err != nil || got != "PRD-YOOMI-002" {
		t.Errorf("got %q err %v", got, err)
	}
}

func TestNextIDDuplicate(t *testing.T) {
	dir := t.TempDir()
	a := writePRD(t, dir, "a.md", "PRD-YOOMI-001")
	b := writePRD(t, dir, "b.md", "PRD-YOOMI-001")
	_, err := NextID(dir, "yoomi")
	want := `duplicate PRD id "PRD-YOOMI-001" in ` + a + " and " + b
	if err == nil || err.Error() != want {
		t.Errorf("got %v want %s", err, want)
	}
}

func TestNextIDMissingDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nope")
	_, err := NextID(dir, "yoomi")
	if err == nil || !strings.Contains(err.Error(), dir) {
		t.Errorf("got %v", err)
	}
}

func TestNextIDNonNumeric(t *testing.T) {
	dir := t.TempDir()
	p := writePRD(t, dir, "a.md", "PRD-YOOMI-00X")
	_, err := NextID(dir, "yoomi")
	want := p + `: id "PRD-YOOMI-00X" does not end in a number after PRD-YOOMI-`
	if err == nil || err.Error() != want {
		t.Errorf("got %v want %s", err, want)
	}
}

func TestNextIDSkipsLongerPrefixProduct(t *testing.T) {
	dir := t.TempDir()
	writePRD(t, dir, "a.md", "PRD-YOOMI-001")
	writePRD(t, dir, "b.md", "PRD-YOOMI-POS-005")
	got, err := NextID(dir, "yoomi")
	if err != nil || got != "PRD-YOOMI-002" {
		t.Errorf("got %q err %v", got, err)
	}
}

func TestNextIDDigitThenLetterStillErrors(t *testing.T) {
	dir := t.TempDir()
	writePRD(t, dir, "a.md", "PRD-YOOMI-00x")
	if _, err := NextID(dir, "yoomi"); err == nil {
		t.Error("want error")
	}
}

func TestScanInvalidFrontmatter(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.md")
	os.WriteFile(p, []byte("---\nid: x\n"), 0o644)
	_, err := Scan(dir)
	if err == nil || !strings.HasPrefix(err.Error(), p+": ") {
		t.Errorf("got %v", err)
	}
}
