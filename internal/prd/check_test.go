package prd

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func readCheckFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "check", name+".md"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCheckFixtures(t *testing.T) {
	const scopeUnset = "saas_scope is not set (all-tenants | configurable | single-tenant | n/a)"
	for _, c := range []struct {
		name string
		want []Failure
	}{
		{"ready", nil},
		{"rule-with-code", nil},
		{"sections-with-code", nil},
		{"unclosed-fence", []Failure{
			{1, `out of scope: no "## Fuera de alcance" section`},
			{32, "code fence opened here is never closed"},
		}},
		{"no-example", []Failure{{22, "R1 (#r1): no Ejemplo line"}}},
		{"saas-scope-missing", []Failure{{1, scopeUnset}}},
		{"saas-scope-invalid", []Failure{{8, `saas_scope "todos" is not all-tenants, configurable, single-tenant or n/a`}}},
		{"out-of-scope-empty", []Failure{{39, "out of scope: section is empty"}}},
		{"out-of-scope-guide", []Failure{{39, "out of scope: section is empty"}}},
		{"out-of-scope-missing", []Failure{{1, `out of scope: no "## Fuera de alcance" section`}}},
		{"question-blocks", []Failure{{43, "Q1 blocks R2 (#r2)"}}},
		{"heading-not-bare", []Failure{{22, `R1: heading "### R1 — Primera" is not bare; its anchor is #r1--primera, not #r1 (put the name in bold on the next line)`}}},
		{"no-rules", []Failure{{1, `no live rule: add a "### R1" heading with its name in bold on the next line`}}},
		{"no-frontmatter", []Failure{
			{1, "no frontmatter: the file must start with a --- line"},
			{1, scopeUnset},
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Check(readCheckFixture(t, c.name))
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestCheckFrontmatterErrors(t *testing.T) {
	got := Check([]byte("---\nid: [\n---\n"))
	if len(got) == 0 || got[0].Line != 1 || len(got[0].Msg) < 13 || got[0].Msg[:13] != "frontmatter: " {
		t.Errorf("bad yaml: %v", got)
	}
	got = Check([]byte("---\nid: x\n"))
	if len(got) == 0 || got[0].Msg != "frontmatter: frontmatter is not closed by a --- line" {
		t.Errorf("unclosed: %v", got)
	}
}

func TestCheckCRLFAndBOM(t *testing.T) {
	data := readCheckFixture(t, "ready")
	var crlf []byte
	crlf = append(crlf, "\xEF\xBB\xBF"...)
	for _, b := range data {
		if b == '\n' {
			crlf = append(crlf, '\r')
		}
		crlf = append(crlf, b)
	}
	if got := Check(crlf); len(got) != 0 {
		t.Errorf("crlf+bom: %v", got)
	}
}

func TestHeadingAnchor(t *testing.T) {
	for in, want := range map[string]string{
		"R4":          "r4",
		"R12":         "r12",
		"R4 — Name":   "r4--name",
		"R4: Ñandú_x": "r4-ñandú_x",
	} {
		if got := HeadingAnchor(in); got != want {
			t.Errorf("HeadingAnchor(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRulesAnchor(t *testing.T) {
	rules := Rules(readCheckFixture(t, "ready"))
	if len(rules) != 3 {
		t.Fatalf("rules: %v", rules)
	}
	want := []Rule{
		{ID: "R1", Anchor: "r1", Line: 22, HasExample: true},
		{ID: "R2", Anchor: "r2", Line: 28, HasExample: true},
		{ID: "R3", Anchor: "r3", Line: 34, Deprecated: true},
	}
	for i, w := range want {
		g := rules[i]
		if g.ID != w.ID || g.Anchor != w.Anchor || g.Line != w.Line || g.Deprecated != w.Deprecated || g.HasExample != w.HasExample {
			t.Errorf("rule %d: got %+v, want %+v", i, g, w)
		}
	}
}

func TestExampleForms(t *testing.T) {
	for text, want := range map[string]bool{
		"Ejemplo: Dado x":     true,
		"- Ejemplo 2: Dado x": true,
		"* **Ejemplo:** x":    true,
		"_Ejemplo_: x":        false,
		"**Ejemplo**: x":      true,
		"ejemplo: x":          true,
		"Ejemplo:":            false,
		"Ejemplos: x":         false,
	} {
		if got := isExampleLine(text); got != want {
			t.Errorf("isExampleLine(%q) = %v, want %v", text, got, want)
		}
	}
}

func TestCheckBlocksForms(t *testing.T) {
	base := string(readCheckFixture(t, "ready"))
	const old = "bloquea: R3"
	for _, form := range []string{"bloquea: R2", "**Bloquea**: R2", "bloquea : R2", "blocks: R2", "**blocks** : R2"} {
		data := []byte(strings.Replace(base, old, form, 1))
		want := []Failure{{43, "Q1 blocks R2 (#r2)"}}
		if got := Check(data); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", form, got, want)
		}
	}
}

func TestTemplateGuideLines(t *testing.T) {
	g := templateGuideLines()
	if !g["Lo que explícitamente no hace esta versión."] {
		t.Errorf("guide lines miss the out-of-scope guide text: %v", g)
	}
	for l := range g {
		if strings.HasPrefix(l, "#") {
			t.Errorf("guide line %q is a heading", l)
		}
	}
}
