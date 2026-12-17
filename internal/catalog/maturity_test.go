package catalog

import (
	"slices"
	"testing"
)

func registerMaturities(t *testing.T) {
	t.Helper()
	withRegistry(t)
	for _, c := range []struct {
		id string
		m  Maturity
	}{
		{"m-empty", ""},
		{"m-stable", MaturityStable},
		{"m-dev", MaturityDevelopment},
		{"m-exp", MaturityExperimental},
	} {
		Register(Item{ID: c.id, Maturity: c.m, Ops: noOps})
	}
}

func ids(items []Item) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

func TestItemsFilterByChannel(t *testing.T) {
	registerMaturities(t)
	for channel, want := range map[string][]string{
		"stable":       {"m-empty", "m-stable"},
		"development":  {"m-empty", "m-stable", "m-dev"},
		"experimental": {"m-empty", "m-stable", "m-dev", "m-exp"},
	} {
		restore := SetChannel(channel)
		got := ids(Items())
		restore()
		if !slices.Equal(got, want) {
			t.Errorf("Items on %s = %v, want %v", channel, got, want)
		}
	}
	if got := ids(All()); len(got) != 4 {
		t.Errorf("All = %v", got)
	}
}

func TestHiddenItemStaysKnown(t *testing.T) {
	registerMaturities(t)
	t.Cleanup(SetChannel("stable"))
	if _, ok := Lookup("m-exp"); !ok {
		t.Error("Lookup does not find the hidden item")
	}
	var found bool
	for _, it := range ConfigOptions().Items {
		found = found || it.ID == "m-exp"
	}
	if !found {
		t.Error("ConfigOptions drops the hidden item")
	}
}

func TestEffectiveMaturity(t *testing.T) {
	if (Item{}).EffectiveMaturity() != MaturityStable || (Item{Maturity: MaturityDevelopment}).EffectiveMaturity() != MaturityDevelopment {
		t.Error("EffectiveMaturity")
	}
}

func TestRegisterPanicsOnUnknownMaturity(t *testing.T) {
	withRegistry(t)
	defer func() {
		if recover() == nil {
			t.Error("Register accepted maturity beta")
		}
	}()
	Register(Item{ID: "m-beta", Maturity: "beta", Ops: noOps})
}
