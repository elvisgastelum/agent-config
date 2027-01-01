package tiers

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

type fixture struct {
	Runtimes        []Runtime           `json:"runtimes"`
	Tiers           []Tier              `json:"tiers"`
	Roles           []Role              `json:"roles"`
	Efforts         []Effort            `json:"efforts"`
	Orchestrator    string              `json:"orchestrator"`
	RuntimeLabels   map[Runtime]string  `json:"runtimeLabels"`
	TierLabels      map[Tier]string     `json:"tierLabels"`
	DefaultTierMaps map[Runtime]TierMap `json:"defaultTierMaps"`
	AgentNames      map[string]string   `json:"agentNames"`
}

func TestFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/tiers.json")
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	eq := func(name string, got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
	eq("runtimes", Runtimes, f.Runtimes)
	eq("tiers", Tiers, f.Tiers)
	eq("roles", Roles, f.Roles)
	eq("efforts", Efforts, f.Efforts)
	eq("orchestrator", Orchestrator, f.Orchestrator)
	eq("runtimeLabels", RuntimeLabels, f.RuntimeLabels)
	eq("tierLabels", TierLabels, f.TierLabels)

	if len(f.DefaultTierMaps) != len(Runtimes) {
		t.Errorf("defaultTierMaps: fixture has %d runtimes, Go has %d", len(f.DefaultTierMaps), len(Runtimes))
	}
	for _, r := range Runtimes {
		want, ok := f.DefaultTierMaps[r]
		if !ok {
			t.Errorf("defaultTierMaps: fixture lacks %s", r)
			continue
		}
		eq("defaultTierMap "+string(r), DefaultTierMap(r), want)
	}

	got := map[string]string{}
	for _, role := range Roles {
		for _, tier := range Tiers {
			got[string(role)+"/"+string(tier)] = AgentName(role, tier)
		}
	}
	eq("agentNames", got, f.AgentNames)
}

func TestIs(t *testing.T) {
	cases := []struct {
		name string
		fn   func(string) bool
		yes  string
		no   []string
	}{
		{"IsRole", IsRole, "ux", []string{"", "UX", "fast", "reviewer"}},
		{"IsTier", IsTier, "balanced", []string{"", "Deep", "read", "medium"}},
		{"IsRuntime", IsRuntime, "pi", []string{"", "Pi", "gemini", "fast"}},
	}
	for _, c := range cases {
		if !c.fn(c.yes) {
			t.Errorf("%s(%q) = false, want true", c.name, c.yes)
		}
		for _, n := range c.no {
			if c.fn(n) {
				t.Errorf("%s(%q) = true, want false", c.name, n)
			}
		}
	}
}
