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
