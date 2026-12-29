package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// Without a remembered removal nothing about the saved file changes.
func TestNoGuideRemovalIsNotSaved(t *testing.T) {
	reset, kept := Default(), Default()
	reset.RemoveGuide(tiers.Runtimes)
	reset.ResetGuideRemoval()
	kept.RemoveGuide(tiers.Runtimes)
	kept.KeepGuide(tiers.Runtimes)
	for name, cfg := range map[string]Config{"default": Default(), "reset": reset, "kept": kept} {
		if _, ok := decoded(t, cfg.Marshal())[GuideRemovedKey]; ok || cfg.HasGuideRemoval() {
			t.Errorf("%s: saved:\n%s", name, cfg.Marshal())
		}
	}
}

// The list is saved in runtime order without repeats.
func TestGuideRemovalOrder(t *testing.T) {
	backwards := slices.Clone(tiers.Runtimes)
	slices.Reverse(backwards)
	cfg := Default()
	cfg.RemoveGuide(backwards)
	cfg.RemoveGuide(backwards[:2])
	want := []any{}
	for _, r := range tiers.Runtimes {
		want = append(want, string(r))
	}
	if got := at(t, decoded(t, cfg.Marshal()), GuideRemovedKey); !reflect.DeepEqual(got, want) {
		t.Errorf("saved %v, want %v", got, want)
	}
}

// Names of another version survive a save, a value that is not a list is dropped, and a binary that
// does not know the key keeps it: guideRemovedFromX takes the same unknown-member path there.
func TestGuideRemovalParse(t *testing.T) {
	for src, want := range map[string]map[string]any{
		`{"guideRemovedFrom":["mars","codex","mars",3]}`: {GuideRemovedKey: []any{"codex", "mars"}},
		`{"guideRemovedFrom":["mars"]}`:                  {GuideRemovedKey: []any{"mars"}},
		`{"guideRemovedFrom":"codex"}`:                   {GuideRemovedKey: nil},
		`{"guideRemovedFrom":{"codex":true}}`:            {GuideRemovedKey: nil},
		`{"guideRemovedFromX":["codex"]}`:                {GuideRemovedKey + "X": []any{"codex"}},
	} {
		cfg, err := Parse([]byte(src), DefaultOptions())
		if err != nil {
			t.Fatal(err)
		}
		saved := decoded(t, cfg.Marshal())
		for key, value := range want {
			if !reflect.DeepEqual(saved[key], value) {
				t.Errorf("%s: saved %s = %v, want %v", src, key, saved[key], value)
			}
		}
	}
}

// A change to the list leaves copies of the configuration as they were.
func TestGuideRemovalDoesNotMutateCopies(t *testing.T) {
	cfg := Default()
	cfg.RemoveGuide([]tiers.Runtime{tiers.Claude, tiers.Codex})
	before := cfg
	cfg.KeepGuide([]tiers.Runtime{tiers.Claude})
	kept := cfg
	cfg.RemoveGuide([]tiers.Runtime{tiers.OpenCode})
	if want := []tiers.Runtime{tiers.Claude, tiers.Codex}; !slices.Equal(before.GuideRemoved, want) {
		t.Errorf("before = %v, want %v", before.GuideRemoved, want)
	}
	if want := []tiers.Runtime{tiers.Codex}; !slices.Equal(kept.GuideRemoved, want) {
		t.Errorf("kept = %v, want %v", kept.GuideRemoved, want)
	}
}

func TestSaveChannelKeepsGuideRemoval(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"guideRemovedFrom":["codex","mars"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveChannel(path, Channel{Name: "stable"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := at(t, decoded(t, data), GuideRemovedKey); !reflect.DeepEqual(got, []any{"codex", "mars"}) {
		t.Errorf("saved %s", data)
	}
}

func TestCarryGuideRemoval(t *testing.T) {
	const live = `{"guideRemovedFrom":["codex"]}`
	const guide = `{"catalog":[{"item":"guide","runtimes":["claude","codex"]}]}`
	for _, tc := range []struct {
		name, live, saved string
		// want is the compact result; empty means saved, byte for byte.
		want string
	}{
		{"live without the key", `{"minLines":1}`, guide, ""},
		{"live with an empty list", `{"guideRemovedFrom":[]}`, guide, ""},
		{"invalid live", "{ cut short", guide, ""},
		{"invalid saved", live, "{ cut short", ""},
		{"saved not an object", live, `["codex"]`, ""},
		{"already carried", live, `{ "guideRemovedFrom": ["codex"] }`, ""},
		{
			"union", `{"guideRemovedFrom":["pi","mars"]}`, `{"guideRemovedFrom":["venus","claude"]}`,
			`{"guideRemovedFrom":["claude","pi","mars","venus"]}`,
		},
		{"one runtime leaves the entry", live, guide, `{"catalog":[{"item":"guide","runtimes":["claude"]}],"guideRemovedFrom":["codex"]}`},
		{
			"entry gone", `{"guideRemovedFrom":["claude","codex"]}`, guide,
			`{"catalog":[],"guideRemovedFrom":["claude","codex"]}`,
		},
		{
			"the rest stays", live,
			`{"z":1.50,"guideRemovedFrom":["pi"],"catalog":[{"item":"guide","project":"/p","runtimes":["codex"]},` +
				`{"item":"other","runtimes":["codex"]},{"new":true,"item":"guide","runtimes":["claude","codex","pi"]}],"a":{"c":2,"b":1}}`,
			`{"z":1.50,"guideRemovedFrom":["codex","pi"],"catalog":[{"item":"guide","project":"/p","runtimes":["codex"]},` +
				`{"item":"other","runtimes":["codex"]},{"new":true,"item":"guide","runtimes":["claude"]}],"a":{"c":2,"b":1}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CarryGuideRemoval([]byte(tc.live), []byte(tc.saved))
			if tc.want == "" {
				if string(got) != tc.saved {
					t.Errorf("got %s, want it unchanged", got)
				}
			} else {
				var compact bytes.Buffer
				if err := json.Compact(&compact, got); err != nil || compact.String() != tc.want {
					t.Errorf("got %s, %v; want %s", got, err, tc.want)
				}
			}
			if again := CarryGuideRemoval(got, []byte(tc.saved)); !bytes.Equal(again, got) {
				t.Errorf("carried again: %s, want %s", again, got)
			}
		})
	}
	// No file at all: only the key.
	got := CarryGuideRemoval([]byte(`{"minLines":1,"guideRemovedFrom":["codex"]}`), nil)
	if want := "{\n  \"guideRemovedFrom\": [\n    \"codex\"\n  ]\n}\n"; string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
