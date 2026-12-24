package ops

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/manifest"
)

// Removing a value or a hook takes the whitespace and comments beside it along. The file agent-config
// created is the user's all the same once they put some there, whichever item goes first.
func TestUninstallKeepsAFileTheUserLaidOut(t *testing.T) {
	type edit struct{ name, from, to string }
	for _, ed := range []edit{
		{"blank line first", "{\n", "{\n\n"},
		{"blank line after a comma", ",\n", ",\n\n"},
		{"blank line in a nested object", "\"x\": {\n", "\"x\": {\n\n"},
		{"trailing spaces", ": 1", ": 1  "},
		{"another indent", "\n    ", "\n      "},
		{"comment", ": 1", ": 1 /* mine */"},
		{"blank line before a hook", "\"hooks\": [\n", "\"hooks\": [\n\n"},
	} {
		for _, names := range [][]string{{"a"}, {"a", "b"}, {"a", "b", "h"}, {"h", "a", "b"}} {
			for _, order := range orders(len(names)) {
				e, home := newEngine(t)
				conf := filepath.Join(home, "conf.json")
				for _, name := range names {
					op := hookOp(conf, "Bash", "h")
					if name != "h" {
						op = setOp(t, conf, []string{"x", name}, `1`)
						if name == "a" {
							second := setOp(t, conf, []string{"y"}, `1`)
							second.Item = name
							apply(t, e, second)
						}
					}
					op.Item = name
					apply(t, e, op)
				}
				text := read(t, conf)
				edited := strings.Replace(text, ed.from, ed.to, 1)
				if edited == text {
					continue // no hook in this set
				}
				put(t, conf, edited)
				for _, i := range order {
					uninstallItem(t, e, names[i])
				}
				if !exists(conf) {
					t.Errorf("%s, installed %v, uninstalled %v: the user's file was removed", ed.name, names, order)
				}
			}
		}
	}
}

// A re-apply that replaces a value removes what the user put inside it, not what it says about the file.
func TestReapplyKeepsAFileTheUserLaidOut(t *testing.T) {
	e, home := newEngine(t)
	conf := filepath.Join(home, "conf.json")
	apply(t, e, setOp(t, conf, []string{"x"}, `{"a": 1}`))
	put(t, conf, strings.Replace(read(t, conf), "\"a\"", "// mine\n    \"a\"", 1))
	apply(t, e, setOp(t, conf, []string{"x"}, `{"a": 2}`))
	if strings.Contains(read(t, conf), "mine") {
		t.Fatal("the update no longer replaces the comment: this test shows nothing")
	}
	uninstallAll(t, e, false)
	if !exists(conf) {
		t.Error("the user's file was removed")
	}
}

// A kept record whose change is gone does not bring back a proof an undo ended.
func TestKeptGoneRecordDoesNotReviveAProof(t *testing.T) {
	e, home := newEngine(t)
	conf := filepath.Join(home, "conf.json")
	a, b, c := setOp(t, conf, []string{"x", "a"}, `1`), setOp(t, conf, []string{"x", "b"}, `1`), setOp(t, conf, []string{"x", "c"}, `1`)
	a.Item, b.Item, c.Item = "i", "i", "i"
	apply(t, e, a, b, c)
	put(t, conf, "{\n  \"x\": {\n    \"b\": 1,\n\n    \"c\": 1\n  }\n}\n")
	for _, last := range []string{"c", "b"} {
		if _, err := e.Uninstall(func(r *manifest.Record) bool { return r.Pointer[1] == last || r.Pointer[1] == "a" }, false); err != nil {
			t.Fatal(err)
		}
	}
	if !exists(conf) {
		t.Error("the user's file was removed")
	}
}

// Adding a block replaces the blank lines at the end of the file. They were the user's, so the file is.
func TestInstallAfterBlankLinesKeepsTheFile(t *testing.T) {
	for _, blank := range []string{"\n", "\n\n\n"} {
		for _, order := range [][]string{{"a", "b"}, {"b", "a"}} {
			e, home := newEngine(t)
			doc := filepath.Join(home, "R.md")
			apply(t, e, blockIn(doc, "a"))
			put(t, doc, read(t, doc)+blank)
			apply(t, e, blockIn(doc, "b"))
			for _, item := range order {
				uninstallItem(t, e, item)
			}
			if !exists(doc) {
				t.Errorf("blank lines %q, uninstalled %v: the user's file was removed", blank, order)
			}
		}
	}
}

func blockIn(path, item string) manifest.Op {
	return manifest.Op{Kind: manifest.KindBlock, Path: path, Label: item, Item: item, Component: item, Runtime: "claude",
		Content: item, Markers: manifest.Markers{{"<!-- BEGIN agent-config:" + item + " -->", "<!-- END agent-config:" + item + " -->"}}}
}

// The last newline the user's editor left out comes off their text again, not off their blank lines.
func TestUninstallKeepsBlankLinesAfterAMissingNewline(t *testing.T) {
	for added, want := range map[string]string{"\n": "\n", "\n\n": "\n\n", "": ""} {
		for _, order := range [][]string{{"a", "b"}, {"b", "a"}} {
			e, home := newEngine(t)
			doc := filepath.Join(home, "R.md")
			apply(t, e, blockIn(doc, "a"))
			put(t, doc, strings.TrimSuffix(read(t, doc), "\n"))
			apply(t, e, blockIn(doc, "b"))
			put(t, doc, read(t, doc)+added)
			for _, item := range order {
				uninstallItem(t, e, item)
			}
			if exists(doc) != (want != "") || (want != "" && read(t, doc) != want) {
				t.Errorf("added %q, uninstalled %v: there = %v", added, order, exists(doc))
			}
		}
	}
}
