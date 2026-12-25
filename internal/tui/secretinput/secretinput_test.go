package secretinput

import (
	"fmt"
	"strings"
	"testing"
)

const testPassword = "unit-test-pw"

func typed(s string) *Input {
	p := New()
	p.Add([]rune(s))
	return p
}

func allZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}

func TestInputAddBackspaceMultibyte(t *testing.T) {
	s := typed("aé€😀")
	if s.Len() != 4 || s.Empty() {
		t.Fatalf("count = %d", s.Len())
	}
	s.Backspace()
	if s.Len() != 3 || string(s.v.b) != "aé€" {
		t.Fatalf("after one backspace: %d %q", s.Len(), s.v.b)
	}
	s.Backspace()
	s.Backspace()
	if s.Len() != 1 || string(s.v.b) != "a" {
		t.Fatalf("after three: %d %q", s.Len(), s.v.b)
	}
	s.Backspace()
	s.Backspace() // past empty: no-op
	if !s.Empty() || s.Len() != 0 {
		t.Fatalf("not empty: %q", s.v.b)
	}
}

func TestInputBackspaceWipesRemovedBytes(t *testing.T) {
	s := typed("a€")
	full := s.v.b[:cap(s.v.b)]
	s.Backspace()
	if !allZero(full[1:]) {
		t.Errorf("removed bytes not wiped: %v", full[:6])
	}
}

func TestInputTakeReturnsAndClears(t *testing.T) {
	s := typed(testPassword)
	full := s.v.b[:cap(s.v.b)]
	if got := s.Take(); got != testPassword {
		t.Errorf("take = %q", got)
	}
	if s.v.b != nil || !s.Empty() || s.Len() != 0 {
		t.Errorf("buffer left: %v", s.v.b)
	}
	if !allZero(full) {
		t.Errorf("backing array not wiped")
	}
}

func TestInputWipeZeroesBackingArray(t *testing.T) {
	s := typed(testPassword)
	full := s.v.b[:cap(s.v.b)]
	s.Wipe()
	if s.v.b != nil {
		t.Errorf("buffer not dropped")
	}
	if !allZero(full) {
		t.Errorf("backing array not wiped: %v", full)
	}
	s.Wipe() // wiping twice is safe
}

func TestInputGrowthWipesOldBackingArray(t *testing.T) {
	s := typed(strings.Repeat("x", 50))
	old := s.v.b[:cap(s.v.b)]
	if len(old) != 64 {
		t.Fatalf("cap = %d", len(old))
	}
	s.Add([]rune(strings.Repeat("y", 30)))
	if cap(s.v.b) <= 64 {
		t.Fatalf("buffer did not grow: %d", cap(s.v.b))
	}
	if !allZero(old) {
		t.Errorf("old backing array not wiped after growth")
	}
	if string(s.v.b) != strings.Repeat("x", 50)+strings.Repeat("y", 30) {
		t.Errorf("content lost on growth: %q", s.v.b)
	}
}

func TestInputNeverFormatsThePassword(t *testing.T) {
	s := typed(testPassword)
	type holder struct{ S *Input }
	// The flow keeps its secret in an unexported field, where fmt cannot call Format and dumps
	// the struct instead: the bytes sit behind one more pointer, which a dump prints as an
	// address, so every verb is safe there too.
	type hidden struct{ s *Input }
	h := holder{S: s}
	targets := map[string]any{"secret": s, "struct": h, "struct pointer": &h,
		"unexported": hidden{s}, "unexported pointer": &hidden{s}}
	for name, v := range targets {
		verbs := []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d"}
		for _, verb := range verbs {
			out := fmt.Sprintf(verb, v)
			if strings.Contains(out, testPassword) {
				t.Errorf("%s %s leaked: %s", name, verb, out)
			}
			// the hex and decimal encodings of the bytes must not show either
			if strings.Contains(out, fmt.Sprintf("%x", testPassword)) || strings.Contains(out, fmt.Sprint([]byte(testPassword))) {
				t.Errorf("%s %s leaked encoded: %s", name, verb, out)
			}
		}
	}
	if got := fmt.Sprintf("%s", s); got != Redacted {
		t.Errorf("%%s = %q", got)
	}
}

func TestInputPanicValueHasNoPassword(t *testing.T) {
	s := typed(testPassword)
	var got string
	func() {
		defer func() { got = fmt.Sprint(recover()) }()
		panic(s)
	}()
	if got == "" || strings.Contains(got, testPassword) {
		t.Errorf("panic value = %q", got)
	}
}

func TestInputViewShowsOnlyTheMask(t *testing.T) {
	for _, mask := range []string{"•", "*"} {
		s := typed(testPassword)
		view := s.View(mask)
		if view != strings.Repeat(mask, len([]rune(testPassword))) {
			t.Errorf("view(%q) = %q", mask, view)
		}
		if strings.ReplaceAll(view, mask, "") != "" || strings.Contains(view, testPassword) {
			t.Errorf("view(%q) shows more than the mask: %q", mask, view)
		}
		s.Backspace()
		if got := s.View(mask); got != strings.Repeat(mask, len([]rune(testPassword))-1) {
			t.Errorf("view(%q) after backspace = %q", mask, got)
		}
		if got := New().View(mask); got != "" {
			t.Errorf("empty view(%q) = %q", mask, got)
		}
	}
}
