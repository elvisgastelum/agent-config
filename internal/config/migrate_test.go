package config

import (
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/tiers"
)

func withModel(rt tiers.Runtime, tier tiers.Tier, model string) Config {
	c := Default()
	m := maps.Clone(c.Tiers[rt])
	tm := m[tier]
	tm.Model = model
	m[tier] = tm
	c.Tiers[rt] = m
	return c
}

func TestMigrateClaude56Defaults(t *testing.T) {
	tests := []struct {
		name    string
		rt      tiers.Runtime
		tier    tiers.Tier
		model   string
		want    string
		changed bool
	}{
		{"claude balanced", tiers.Claude, tiers.Balanced, "claude-sonnet-5-5", "claude-sonnet-5-6", true},
		{"claude deep", tiers.Claude, tiers.Deep, "claude-opus-5-5", "claude-opus-5-6", true},
		{"claude fast sonnet", tiers.Claude, tiers.Fast, "claude-sonnet-5-5", "claude-sonnet-5-6", true},
		{"opencode balanced", tiers.OpenCode, tiers.Balanced, "anthropic/claude-sonnet-5-5", "anthropic/claude-sonnet-5-6", true},
		{"opencode deep", tiers.OpenCode, tiers.Deep, "anthropic/claude-opus-5-5", "anthropic/claude-opus-5-6", true},
		{"pi balanced", tiers.Pi, tiers.Balanced, "anthropic/claude-sonnet-5-5", "anthropic/claude-sonnet-5-6", true},
		{"pi deep", tiers.Pi, tiers.Deep, "anthropic/claude-opus-5-5", "anthropic/claude-opus-5-6", true},
		{"claude haiku", tiers.Claude, tiers.Fast, "claude-haiku-5-5", "claude-haiku-5-5", false},
		{"opencode haiku", tiers.OpenCode, tiers.Fast, "anthropic/claude-haiku-5-5", "anthropic/claude-haiku-5-5", false},
		{"custom suffix", tiers.Claude, tiers.Balanced, "claude-sonnet-5-5-custom", "claude-sonnet-5-5-custom", false},
		{"custom id", tiers.Claude, tiers.Deep, "my-model", "my-model", false},
		{"opencode bare id", tiers.OpenCode, tiers.Balanced, "claude-sonnet-5-5", "claude-sonnet-5-5", false},
		{"codex empty", tiers.Codex, tiers.Balanced, "", "", false},
		{"codex 5-5 id", tiers.Codex, tiers.Balanced, "claude-sonnet-5-5", "claude-sonnet-5-5", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := withModel(tt.rt, tt.tier, tt.model)
			effort := c.Tiers[tt.rt][tt.tier].Effort
			reviews := maps.Clone(c.ReviewTiers)
			if got := MigrateClaude56Defaults(&c); got != tt.changed {
				t.Errorf("changed = %v, want %v", got, tt.changed)
			}
			got := c.Tiers[tt.rt][tt.tier]
			if got.Model != tt.want || got.Effort != effort {
				t.Errorf("tier = %+v, want model %q effort %q", got, tt.want, effort)
			}
			if MigrateClaude56Defaults(&c) {
				t.Error("second call reported a change")
			}
			if !reflect.DeepEqual(c.ReviewTiers, reviews) {
				t.Error("ReviewTiers changed")
			}
		})
	}
}

func TestMigrateClaude56DefaultsNoAlias(t *testing.T) {
	a := withModel(tiers.Claude, tiers.Balanced, "claude-sonnet-5-5")
	b := Config{Tiers: maps.Clone(a.Tiers)}
	MigrateClaude56Defaults(&a)
	if b.Tiers[tiers.Claude][tiers.Balanced].Model != "claude-sonnet-5-5" {
		t.Error("shared TierMap was mutated")
	}
	var empty Config
	if MigrateClaude56Defaults(&empty) {
		t.Error("empty config changed")
	}
}

const old026 = `{
  "version": 1,
  "components": ["agents", "skill", "read-guard"],
  "tiers": {
    "claude": {
      "fast": {"model": "claude-haiku-5-5", "effort": "low"},
      "balanced": {"model": "claude-sonnet-5-5", "effort": "high"},
      "deep": {"model": "claude-opus-5-5", "effort": "high"}
    },
    "opencode": {
      "fast": {"model": "anthropic/claude-haiku-5-5", "effort": "low"},
      "balanced": {"model": "anthropic/claude-sonnet-5-5", "effort": "medium"},
      "deep": {"model": "anthropic/claude-opus-5-5", "effort": "high"}
    },
    "codex": {
      "fast": {"model": "", "effort": "low"},
      "balanced": {"model": "", "effort": "medium"},
      "deep": {"model": "", "effort": "high"}
    },
    "pi": {
      "fast": {"model": "anthropic/claude-haiku-5-5", "effort": "low"},
      "balanced": {"model": "anthropic/claude-sonnet-5-5", "effort": "medium"},
      "deep": {"model": "anthropic/claude-opus-5-5", "effort": "high"}
    }
  },
  "reviewTiers": {
    "review-risk": "balanced",
    "review-resilience": "balanced",
    "review-readability": "fast",
    "review-reliability": "balanced",
    "review-refuter": "balanced"
  },
  "minLines": 350,
  "catalog": [{"item": "model-ladder", "runtimes": ["claude"], "settings": {}}]
}`

func TestMigrateClaude56DefaultsParsedConfig(t *testing.T) {
	c, err := Parse([]byte(old026), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if out := string(c.Marshal()); !strings.Contains(out, "claude-sonnet-5-5") || strings.Contains(out, "claude-sonnet-5-6") {
		t.Errorf("Parse/Marshal changed the 5-5 ids:\n%s", out)
	}
	if !MigrateClaude56Defaults(&c) {
		t.Fatal("expected a change")
	}
	// The fixture customises only the claude balanced effort (high instead of medium).
	want := Default()
	m := maps.Clone(want.Tiers[tiers.Claude])
	tm := m[tiers.Balanced]
	tm.Effort = tiers.EffortHigh
	m[tiers.Balanced] = tm
	want.Tiers[tiers.Claude] = m
	if !reflect.DeepEqual(c.Tiers, want.Tiers) {
		t.Errorf("tiers = %+v, want %+v", c.Tiers, want.Tiers)
	}
}
