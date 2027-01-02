package web

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// placeholders are the parts of a text that guide.js fills in, sorted.
func placeholders(text string) []string {
	return slices.Sorted(slices.Values(regexp.MustCompile(`\{\w+\}`).FindAllString(text, -1)))
}

// notes are the texts that only a page in another language than English has.
var notes = []string{"Reading.Untranslated", "Reading.Outdated", "Reading.ReadEnglish"}

// textProblems goes through all of got, a value of texts, beside the same value in English. It returns
// what is wrong, each with the path of the text, such as "Reading.script.Copied". It reads unexported
// fields too, so it never calls Interface.
func textProblems(name string, got, english reflect.Value, inEnglish bool) []string {
	var out []string
	switch got.Kind() {
	case reflect.String:
		note := slices.Contains(notes, name)
		if (got.String() == "") != (note && inEnglish) {
			out = append(out, fmt.Sprintf("%s: the text is %q", name, got.String()))
		}
		if found := placeholders(got.String()); !note && !slices.Equal(found, placeholders(english.String())) {
			out = append(out, fmt.Sprintf("%s: has the placeholders %q", name, found))
		}
	case reflect.Struct:
		for i := range got.NumField() {
			field := got.Type().Field(i).Name
			if name != "" {
				field = name + "." + field
			}
			out = append(out, textProblems(field, got.Field(i), english.Field(i), inEnglish)...)
		}
	case reflect.Slice, reflect.Array:
		if got.Len() != english.Len() {
			return []string{fmt.Sprintf("%s: %d elements, English has %d", name, got.Len(), english.Len())}
		}
		for i := range got.Len() {
			out = append(out, textProblems(fmt.Sprintf("%s[%d]", name, i), got.Index(i), english.Index(i), inEnglish)...)
		}
	case reflect.Map:
		for _, key := range english.MapKeys() {
			at := fmt.Sprintf("%s[%v]", name, key)
			if value := got.MapIndex(key); value.IsValid() {
				out = append(out, textProblems(at, value, english.MapIndex(key), inEnglish)...)
			} else {
				out = append(out, at+": missing")
			}
		}
		for _, key := range got.MapKeys() {
			if !english.MapIndex(key).IsValid() {
				out = append(out, fmt.Sprintf("%s[%v]: English has no such key", name, key))
			}
		}
	default:
		out = append(out, fmt.Sprintf("%s: this test cannot check a %s", name, got.Kind()))
	}
	return out
}

// Every language has every word of the site.
func TestTexts(t *testing.T) {
	english := reflect.ValueOf(textsOf[book.English])
	for _, lang := range book.Langs() {
		of := textsOf[lang]
		for _, problem := range textProblems("", reflect.ValueOf(of), english, lang == book.English) {
			t.Errorf("%s: %s", lang, problem)
		}
		if len(of.Sections) != len(book.Sections()) || lang.Name() == "" {
			t.Errorf("%s: %d sections, the name %q", lang, len(of.Sections), lang.Name())
		}
		for _, s := range book.Sections() {
			if s.Title(lang) == "" || of.Sections[s] == "" {
				t.Errorf("%s: the section %s has no title or no text", lang, s)
			}
		}
	}
}

func TestTextProblems(t *testing.T) {
	english := reflect.ValueOf(textsOf[book.English])
	for path, change := range map[string]func(of *texts){
		"":                   func(*texts) {},
		"Home.Title":         func(of *texts) { of.Home.Title = "" },
		"Quiz.script.Score":  func(of *texts) { of.Quiz.script.Score = "" },
		"Search.script.Many": func(of *texts) { of.Search.script.Many = "páginas" },
		"Sections[" + string(book.Start) + "]": func(of *texts) {
			of.Sections = maps.Clone(of.Sections) // the other tests read the same map
			delete(of.Sections, book.Start)
		},
	} {
		of := textsOf[book.Spanish]
		change(&of)
		got := textProblems("", reflect.ValueOf(of), english, false)
		if path == "" {
			if len(got) != 0 {
				t.Errorf("unchanged texts: %q", got)
			}
			continue
		}
		// A blank text with placeholders in English has two problems.
		if len(got) == 0 || slices.ContainsFunc(got, func(p string) bool { return !strings.HasPrefix(p, path+":") }) {
			t.Errorf("%s: the problems are %q", path, got)
		}
	}

	type item struct{ Name string }
	for path, v := range map[string]any{
		"Items[1].Name": struct{ Items []item }{[]item{{"a"}, {""}}},
		"Count":         struct{ Count int }{1},
	} {
		got := textProblems("", reflect.ValueOf(v), reflect.ValueOf(v), false)
		if len(got) != 1 || !strings.HasPrefix(got[0], path+":") {
			t.Errorf("%s: the problems are %q", path, got)
		}
	}
}

// No two areas of the words of guide.js share a key, which encoding/json would drop.
func TestScriptKeys(t *testing.T) {
	want := 0
	areas := reflect.TypeFor[script]()
	for i := range areas.NumField() {
		area := areas.Field(i).Type
		for j := range area.NumField() {
			if area.Field(j).Type.Kind() == reflect.String {
				want++
			}
		}
	}
	for _, lang := range book.Langs() {
		data, err := textsOf[lang].Script()
		if err != nil {
			t.Fatal(err)
		}
		var keys map[string]any
		if err := json.Unmarshal([]byte(data), &keys); err != nil {
			t.Fatal(err)
		}
		if len(keys) != want {
			t.Errorf("%s: guide.js gets %d keys, want %d", lang, len(keys), want)
		}
	}
}
