package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func channelKinds(t *testing.T) map[string]Channel {
	return map[string]Channel{
		"stable":           {Name: "stable"},
		"development":      {Name: "development", Line: "main"},
		"experimental":     {Name: "experimental"},
		"main line":        {Name: "stable", Line: "main"},
		"gueyp line":       {Name: "experimental", Line: "gueyp"},
		"managed branch":   {Name: ChannelBranch, Branch: "feat/x"},
		"checked out here": {Name: ChannelBranch, Branch: "feat/x", Checkout: filepath.Join(t.TempDir(), "agi")},
	}
}

func TestChannelSaveAndReload(t *testing.T) {
	for name, want := range channelKinds(t) {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "dir", "config.json")
			cfg := Default()
			cfg.Channel = want
			next, first := saveLoad(t, path, cfg, DefaultOptions())
			if next.Channel != want || next.ChannelErr != nil {
				t.Errorf("Save: channel = %+v, %v; want %+v", next.Channel, next.ChannelErr, want)
			}
			if _, second := saveLoad(t, path, next, DefaultOptions()); string(first) != string(second) {
				t.Errorf("second save differs:\n%s\n%s", first, second)
			}
			alone := filepath.Join(t.TempDir(), "dir", "config.json")
			if err := SaveChannel(alone, want); err != nil {
				t.Fatal(err)
			}
			got, err := Load(alone)
			if err != nil || got.Channel != want {
				t.Errorf("SaveChannel: channel = %+v, %v; want %+v", got.Channel, err, want)
			}
			got.Channel = Channel{}
			if !reflect.DeepEqual(got, Default()) {
				t.Errorf("SaveChannel changed the defaults: %+v", got)
			}
		})
	}
}

// Without a choice nothing about the saved file changes.
func TestNoChannelIsNotSaved(t *testing.T) {
	cfg := Default()
	if !cfg.Channel.IsZero() || strings.Contains(string(cfg.Marshal()), ChannelKey) {
		t.Errorf("channel saved without a choice:\n%s", cfg.Marshal())
	}
}

// A choice this version cannot read is reported and written back as it was.
func TestUnreadableChannelIsKept(t *testing.T) {
	for raw, want := range map[string]string{
		`"stable"`:                                        "channel: must be an object",
		`null`:                                            "channel: must be an object",
		`{}`:                                              "channel.name: must name a channel",
		`{"line":"gueyp"}`:                                "channel.name: must name a channel",
		`{"name":3}`:                                      "channel.name: must be a string",
		`{"name":"nightly","big":1.50}`:                   `channel.name: unknown channel "nightly"`,
		`{"name":"stable","line":"acme"}`:                 `channel.line: unknown release line "acme"`,
		`{"name":"branch"}`:                               "channel.branch: must name the branch to build",
		`{"name":"branch","branch":true}`:                 "channel.branch: must be a string",
		`{"name":"branch","branch":"-x"}`:                 "it starts with -",
		`{"name":"branch","branch":"a b"}`:                "' ' is not allowed",
		`{"name":"branch","branch":"a;b"}`:                "';' is not allowed",
		`{"name":"branch","branch":"a\u001bb"}`:           "is not allowed",
		`{"name":"branch","branch":"a/../b"}`:             "git does not accept it",
		`{"name":"branch","branch":"a//b"}`:               "git does not accept it",
		`{"name":"branch","branch":"a.lock"}`:             "git does not accept it",
		`{"name":"branch","branch":"x","checkout":"rel"}`: "channel.checkout: must be an absolute path",
	} {
		t.Run(raw, func(t *testing.T) {
			cfg, err := Parse([]byte(`{"channel":`+raw+`}`), DefaultOptions())
			if err != nil {
				t.Fatal(err)
			}
			if !cfg.Channel.IsZero() || cfg.ChannelErr == nil || !strings.Contains(cfg.ChannelErr.Error(), want) {
				t.Fatalf("channel = %+v, err = %v; want %q", cfg.Channel, cfg.ChannelErr, want)
			}
			saved := decoded(t, cfg.Marshal())
			if got, src := saved[ChannelKey], decoded(t, []byte(`{"channel":`+raw+`}`))[ChannelKey]; !reflect.DeepEqual(got, src) {
				t.Errorf("saved channel = %v, want %v", got, src)
			}
			cfg.Channel = Channel{Name: "stable"}
			if saved := string(cfg.Marshal()); strings.Count(saved, `"channel"`) != 1 || !strings.Contains(saved, `"name": "stable"`) {
				t.Errorf("a new choice does not replace it:\n%s", saved)
			}
		})
	}
}

func TestChannelUnknownKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	const src = `{"channel":{"name":"stable","line":"main","pin":1.50}}`
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	// The same choice again writes nothing.
	if err := SaveChannel(path, Channel{Name: "stable", Line: "main"}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != src {
		t.Errorf("rewritten: %s", data)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := decoded(t, cfg.Marshal()); at(t, got, "channel", "pin") != json.Number("1.50") {
		t.Errorf("channel = %v", got["channel"])
	}
	// They belong to the choice they were saved with.
	if err := SaveChannel(path, Channel{Name: "development", Line: "main"}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "pin") {
		t.Errorf("kept with another choice: %s", data)
	}
}

// SaveChannel touches only its own member, and never a file it cannot read.
func TestSaveChannelLeavesTheRest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	const src = `{"version":1,"components":["later"],"minLines":-4,"channel":"old","big":12345678901234567890,"catalog":[{"item":"kick-off"}]}`
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveChannel(path, Channel{Name: "stable"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want, got := decoded(t, []byte(src)), decoded(t, data)
	want[ChannelKey] = map[string]any{"name": "stable"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("saved %s", data)
	}

	for _, bad := range []string{"not json", "[]", "null", ""} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := SaveChannel(path, Channel{Name: "stable"}); err == nil {
			t.Errorf("%q: no error", bad)
		}
		if data, _ := os.ReadFile(path); string(data) != bad {
			t.Errorf("%q overwritten with %s", bad, data)
		}
	}
	for _, c := range []Channel{{}, {Name: "nightly"}, {Name: ChannelBranch}} {
		if err := SaveChannel(filepath.Join(t.TempDir(), "c.json"), c); err == nil {
			t.Errorf("%+v saved", c)
		}
	}
}

// A repository's settings can never choose a channel, and neither can the global plan settings.
func TestPlanSettingsCannotSelectAChannel(t *testing.T) {
	const ch = `{"channel":{"name":"experimental"}}`
	if _, err := ParsePlanSettings([]byte(ch)); err == nil || !strings.Contains(err.Error(), "channel: unknown field") {
		t.Errorf("err = %v", err)
	}
	cfg, err := Parse([]byte(`{"plans":`+ch+`}`), DefaultOptions())
	if err != nil || !cfg.Channel.IsZero() || cfg.PlansErr == nil {
		t.Errorf("channel = %+v, plans err = %v, %v", cfg.Channel, cfg.PlansErr, err)
	}
}

// Component and runtime names of another version survive a save, also when a choice replaces them.
func TestUnknownComponentsAndRuntimesAreKept(t *testing.T) {
	const src = `{"components":["later","skill"],"catalog":[` +
		`{"item":"kick-off","runtimes":["mars","venus"]},{"item":"brief","runtimes":["claude","mars"]}]}`
	cfg, err := Parse([]byte(src), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg.Components, []string{"skill"}) || len(cfg.Catalog) != 1 || len(cfg.Catalog[0].Runtimes) != 1 {
		t.Fatalf("components = %v, catalog = %+v", cfg.Components, cfg.Catalog)
	}
	cfg.Components = []string{"agents"}
	cfg.Catalog[0] = Entry{Item: "brief", Runtimes: cfg.Catalog[0].Runtimes, Settings: Settings{}}.KeepUnknownKeys(cfg.Catalog[0])
	got := decoded(t, cfg.Marshal())
	if c := at(t, got, "components"); !reflect.DeepEqual(c, []any{"agents", "later"}) {
		t.Errorf("components = %v", c)
	}
	if r := at(t, got, "catalog", 0, "runtimes"); !reflect.DeepEqual(r, []any{"claude", "mars", "venus"}) {
		t.Errorf("runtimes = %v", r)
	}
}
