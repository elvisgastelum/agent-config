package prd

import (
	"reflect"
	"testing"
)

const fullDoc = `---
id: PRD-YOOMI-001
title: Checkout
product: yoomi
status: ready
owner: jesus
requested_by: ana
saas_scope: all-tenants
tenants: [a, b]
created: 2026-12-01
updated: 2026-12-02
designs:
  - https://figma.com/x
tracker:
  - ACG-1
sprints:
  - sprint-2026-01
extra: ignored
---
# Body
`

func TestParseFrontmatterFields(t *testing.T) {
	fm, ok, err := ParseFrontmatter([]byte(fullDoc))
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	want := Frontmatter{
		ID: "PRD-YOOMI-001", Title: "Checkout", Product: "yoomi", Status: "ready", Owner: "jesus",
		RequestedBy: "ana", SaaSScope: "all-tenants", Tenants: []string{"a", "b"},
		Created: "2026-12-01", Updated: "2026-12-02", Designs: []string{"https://figma.com/x"},
		Tracker: []string{"ACG-1"}, Sprints: []string{"sprint-2026-01"},
	}
	if !reflect.DeepEqual(fm, want) {
		t.Errorf("got %+v\nwant %+v", fm, want)
	}
	if fm.Draft() {
		t.Error("ready must not be draft")
	}
	if !(Frontmatter{Status: "draft"}).Draft() {
		t.Error("draft must be draft")
	}
}

func TestParseFrontmatterBOM(t *testing.T) {
	fm, ok, err := ParseFrontmatter([]byte("\xEF\xBB\xBF---\nid: PRD-A-001\n---\nbody\n"))
	if err != nil || !ok || fm.ID != "PRD-A-001" {
		t.Errorf("fm=%+v ok=%v err=%v", fm, ok, err)
	}
}

func TestParseFrontmatterNone(t *testing.T) {
	_, ok, err := ParseFrontmatter([]byte("# Title\n---\nid: x\n---\n"))
	if ok || err != nil {
		t.Errorf("ok=%v err=%v", ok, err)
	}
}

func TestParseFrontmatterUnterminated(t *testing.T) {
	if _, _, err := ParseFrontmatter([]byte("---\nid: x\n")); err == nil {
		t.Error("want error")
	}
}

func TestParseFrontmatterInvalidYAML(t *testing.T) {
	if _, _, err := ParseFrontmatter([]byte("---\nid: [x\n---\n")); err == nil {
		t.Error("want error")
	}
}

func TestParseFrontmatterCRLF(t *testing.T) {
	fm, ok, err := ParseFrontmatter([]byte("---\r\nid: PRD-A-001\r\n---\r\nbody\r\n"))
	if err != nil || !ok || fm.ID != "PRD-A-001" {
		t.Errorf("fm=%+v ok=%v err=%v", fm, ok, err)
	}
}
