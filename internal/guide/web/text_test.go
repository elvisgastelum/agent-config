package web

import (
	"reflect"
	"testing"
)

func TestTextParts(t *testing.T) {
	for _, c := range []struct {
		text string
		want []part
	}{
		{"", nil},
		{"a `b` c", []part{{Text: "a "}, {Text: "b", Code: true}, {Text: " c"}}},
		{"`b`", []part{{Text: "b", Code: true}}},
		{"a ` b", []part{{Text: "a ` b"}}},
		{"`a` b ` c", []part{{Text: "a", Code: true}, {Text: " b ` c"}}},
	} {
		if got := parts(c.text); !reflect.DeepEqual(got, c.want) {
			t.Errorf("parts(%q) = %v, want %v", c.text, got, c.want)
		}
	}
}

func TestTextOf(t *testing.T) {
	for _, c := range []struct {
		name, xhtml string
		headings    []indexHeading
		intro       string
	}{
		{"nothing", "", []indexHeading{}, ""},
		{"intro only", "<p>a\n  b</p>\n<p>c</p>", []indexHeading{}, "a b c"},
		{"intro", `<p>before</p>` + "\n" + `<h2 id="a">A</h2>` + "\n" + `<p>after</p>`,
			[]indexHeading{{ID: "a", Text: "A", Body: "after"}}, "before"},
		{"nested", `<h2 id="a">A</h2><p>one</p><h3 id="b">B</h3><p>two</p><h2 id="c">C</h2><p>three</p>`,
			[]indexHeading{{ID: "a", Text: "A", Body: "one"}, {ID: "b", Text: "B", Body: "two"}, {ID: "c", Text: "C", Body: "three"}}, ""},
		{"empty body", `<h2 id="a">A</h2>` + "\n" + `<h3 id="b">B</h3><p>two</p>`,
			[]indexHeading{{ID: "a", Text: "A"}, {ID: "b", Text: "B", Body: "two"}}, ""},
		{"code in a heading", "<h2 id=\"a\">Use\n  <code>agi run</code> now</h2><p>x <code>y</code></p>",
			[]indexHeading{{ID: "a", Text: "Use agi run now", Body: "x y"}}, ""},
		{"accents", `<p>Planeación</p><h2 id="solución">Solución</h2><p>sesión</p>`,
			[]indexHeading{{ID: "solución", Text: "Solución", Body: "sesión"}}, "Planeación"},
		{"a heading without an id", `<h2 id="a">A</h2><p>one</p> <h3>B</h3> <p>two</p>`,
			[]indexHeading{{ID: "a", Text: "A", Body: "one B two"}}, ""},
	} {
		headings, intro, err := textOf(c.xhtml)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !reflect.DeepEqual(headings, c.headings) || intro != c.intro {
			t.Errorf("%s: textOf = %+v, %q, want %+v, %q", c.name, headings, intro, c.headings, c.intro)
		}
	}
}
