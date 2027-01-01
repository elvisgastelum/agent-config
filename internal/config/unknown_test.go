package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/tiers"
)

const unknownItem = `{"item":"later-item","runtimes":["claude","mars","pi"],` +
	`"settings":{"deep":{"a":[1.50,12345678901234567890],"a2":{"b":null}},"s":"q\u0041\n"},` +
	`"big":12345678901234567890,"ratio":1.50}`

const unknownSource = `{"version":1,"rootKey":{"n":1.50},
"tiers":{"martian":{"fast":1},"claude":{"warp":{"model":"x"},"fast":{"model":"m","temp":0.10}}},
"reviewTiers":{"review-unknown":"fast"},
"catalog":[` + unknownItem + `,
{"item":"kaneo","runtimes":["claude"],"entryKey":[true,1.50],"settings":{"url":"u","num":1.50,"obj":{"big":12345678901234567890}}}],
"plans":{"planKey":2,"apiToken":"s1","kaneo":{"kaneoKey":"\u0041","token":"s2"}},
"kaneoInstances":[{"name":"w","url":"https://k.io","instKey":{"z":[]},"token":"s3"}]}`

// decoded parses data with numbers kept as written.
func decoded(t *testing.T, data []byte) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.UseNumber()
	var v map[string]any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode: %v\n%s", err, data)
	}
	return v
}

// at walks maps by key and arrays by index.
func at(t *testing.T, v any, path ...any) any {
	t.Helper()
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, _ := v.(map[string]any)
			next, ok := m[k]
			if !ok {
				t.Fatalf("no %v in %v", path, v)
			}
			v = next
		case int:
			a, _ := v.([]any)
			if k >= len(a) {
				t.Fatalf("no %v in %v", path, v)
			}
			v = a[k]
		}
	}
	return v
}

func saveLoad(t *testing.T, path string, cfg Config, opts Options) (Config, []byte) {
	t.Helper()
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	next, err := LoadWith(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	return next, data
}

func parseUnknown(t *testing.T) Config {
	t.Helper()
	cfg, err := Parse([]byte(unknownSource), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestUnknownIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := parseUnknown(t)
	if len(cfg.Unknown) != 1 || cfg.Unknown[0].Item != "later-item" || len(cfg.Catalog) != 1 || cfg.Catalog[0].Item != "track" {
		t.Fatalf("unknown = %+v, catalog = %+v", cfg.Unknown, cfg.Catalog)
	}
	next, first := saveLoad(t, path, cfg, DefaultOptions())
	_, second := saveLoad(t, path, next, DefaultOptions())
	if string(first) != string(second) {
		t.Errorf("second save differs:\n%s\n%s", first, second)
	}
	src, got := decoded(t, []byte(unknownSource)), decoded(t, first)
	same := func(from, to []any) {
		t.Helper()
		if want, have := at(t, src, from...), at(t, got, to...); !reflect.DeepEqual(want, have) {
			t.Errorf("%v = %v, want %v", to, have, want)
		}
	}
	for _, p := range [][]any{
		{"rootKey"},
		{"tiers", "martian"},
		{"tiers", "claude", "warp"},
		{"tiers", "claude", "fast", "temp"},
		{"plans", "planKey"},
		{"plans", "kaneo", "kaneoKey"},
		{"kaneoInstances", 0, "instKey"},
	} {
		same(p, p)
	}
	// Unknown entries are saved after the known ones.
	same([]any{"catalog", 0}, []any{"catalog", 1})
	for _, p := range [][]any{{"entryKey"}, {"settings", "num"}, {"settings", "obj"}} {
		same(append([]any{"catalog", 1}, p...), append([]any{"catalog", 0}, p...))
	}
	for _, literal := range []string{"12345678901234567890", "1.50", `q\u0041\n`, `"\u0041"`} {
		if !strings.Contains(string(first), literal) {
			t.Errorf("saved lacks %s:\n%s", literal, first)
		}
	}
	if strings.Contains(strings.ToLower(string(first)), "token") {
		t.Errorf("token saved:\n%s", first)
	}
}

func TestUnknownItemBecomesKnown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	newer := DefaultOptions()
	newer.Items = append(slices.Clone(newer.Items), Item{ID: "later-item"})
	if err := Save(path, parseUnknown(t)); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadWith(path, newer)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Unknown) != 0 || len(cfg.Catalog) != 2 {
		t.Fatalf("unknown = %+v, catalog = %+v", cfg.Unknown, cfg.Catalog)
	}
	e := cfg.Catalog[1]
	if v, ok := e.Settings.Get("s"); e.Item != "later-item" || !ok || v != "qA\n" {
		t.Errorf("entry = %+v", e)
	}
}

func TestForgetUnknown(t *testing.T) {
	all := func(Entry) bool { return true }
	cfg := parseUnknown(t)
	before := string(cfg.Marshal())

	forget := func(match func(Entry) bool, rts ...tiers.Runtime) Config {
		c := cfg
		c.ForgetUnknown(match, rts)
		if string(cfg.Marshal()) != before {
			t.Fatal("the original changed")
		}
		return c
	}
	if c := forget(all); c.Unknown != nil {
		t.Errorf("whole: %+v", c.Unknown)
	}
	c := forget(all, tiers.Claude, tiers.Pi)
	if len(c.Unknown) != 1 || len(c.Unknown[0].Runtimes) != 0 {
		t.Fatalf("by runtime: %+v", c.Unknown)
	}
	got := decoded(t, c.Marshal())
	if rts := at(t, got, "catalog", 1, "runtimes"); !reflect.DeepEqual(rts, []any{"mars"}) {
		t.Errorf("runtimes = %v", rts)
	}
	for _, k := range []string{"settings", "big", "ratio"} {
		if want, have := at(t, decoded(t, []byte(unknownItem)), k), at(t, got, "catalog", 1, k); !reflect.DeepEqual(want, have) {
			t.Errorf("%s = %v, want %v", k, have, want)
		}
	}
	if c := forget(all, tiers.Codex); string(c.Marshal()) != before {
		t.Error("an entry without the runtime changed")
	}
	if c := forget(func(Entry) bool { return false }); string(c.Marshal()) != before {
		t.Error("an unmatched entry changed")
	}

	only, err := Parse([]byte(`{"catalog":[{"item":"later-item","runtimes":["claude"]}]}`), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	only.ForgetUnknown(all, []tiers.Runtime{tiers.Claude})
	if only.Unknown != nil {
		t.Errorf("emptied entry kept: %+v", only.Unknown)
	}
}

func TestRetiredNamesAreDropped(t *testing.T) {
	for _, saved := range []string{`{"review-risk":"deep","review-unknown":"fast"}`, `"deep"`} {
		cfg, err := Parse([]byte(`{"components":["skill","review-models","later-part"],"reviewTiers":`+saved+`,"laterKey":1}`), DefaultOptions())
		if err != nil {
			t.Fatal(err)
		}
		got := string(cfg.Marshal())
		for _, name := range []string{`"skill"`, `"later-part"`, `"laterKey"`} {
			if !strings.Contains(got, name) {
				t.Errorf("%s: saved lacks %s:\n%s", saved, name, got)
			}
		}
		for _, name := range []string{"review-models", "reviewTiers", "review-unknown"} {
			if strings.Contains(got, name) {
				t.Errorf("%s: saved has %s:\n%s", saved, name, got)
			}
		}
	}
}

func TestParsePlanSettingsRejectsUnknownKey(t *testing.T) {
	if _, err := ParsePlanSettings([]byte(`{"kaneo":{"later":1}}`)); err == nil || !strings.Contains(err.Error(), "kaneo.later: unknown field") {
		t.Errorf("err = %v", err)
	}
}

// design_root is a known key: it is written once, before the keys that are not, and an unset one
// does not come back from them.
func TestDesignRootAmongPlansAndUnknownKeys(t *testing.T) {
	src := `{"laterKey": 1, "design_root": "/designs", "plans": {"tracking": "git"}, "kaneoInstances": [{"name": "w", "url": "https://k.io"}]}`
	cfg, err := Parse([]byte(src), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	saved := string(cfg.Marshal())
	at := -1
	for _, key := range []string{`"catalog"`, `"plans"`, `"kaneoInstances"`, `"design_root"`, `"laterKey"`} {
		i := strings.Index(saved, key)
		if i <= at || strings.Count(saved, key) != 1 {
			t.Fatalf("%s is out of order or repeated:\n%s", key, saved)
		}
		at = i
	}
	cfg.DesignRoot = ""
	if saved := string(cfg.Marshal()); strings.Contains(saved, DesignRootKey) || !strings.Contains(saved, `"laterKey"`) {
		t.Errorf("after unsetting design_root:\n%s", saved)
	}
}

func TestDroppedRetired(t *testing.T) {
	for _, c := range []struct {
		name, source    string
		dropped, listed bool
	}{
		{"component", `{"components":["skill","review-models"]}`, true, true},
		{"key", `{"reviewTiers":null}`, true, false},
		{"both", `{"components":["review-models"],"reviewTiers":{"review-risk":"fast"}}`, true, true},
		{"neither", `{"components":["skill","later-part"]}`, false, false},
	} {
		cfg, err := Parse([]byte(c.source), Options{Items: Items})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.DroppedRetired() != c.dropped || cfg.ListedRetiredComponent() != c.listed {
			t.Errorf("%s: dropped = %v, listed = %v", c.name, cfg.DroppedRetired(), cfg.ListedRetiredComponent())
		}
	}
}
