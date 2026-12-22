package config

import (
	"maps"

	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// claude56Moves maps the 5.5 sonnet and opus ids to their 5.6 successors, per runtime syntax.
var claude56Moves = map[tiers.Runtime]map[string]string{
	tiers.Claude: {
		"claude-sonnet-5-5": "claude-sonnet-5-6",
		"claude-opus-5-5":   "claude-opus-5-6",
	},
	tiers.OpenCode: {
		"anthropic/claude-sonnet-5-5": "anthropic/claude-sonnet-5-6",
		"anthropic/claude-opus-5-5":   "anthropic/claude-opus-5-6",
	},
	tiers.Pi: {
		"anthropic/claude-sonnet-5-5": "anthropic/claude-sonnet-5-6",
		"anthropic/claude-opus-5-5":   "anthropic/claude-opus-5-6",
	},
}

// MigrateClaude56Defaults moves the saved 5.5 sonnet and opus model ids to their 5.6
// successors on the Claude, OpenCode and Pi runtimes, matching the exact id on any tier.
// Efforts, haiku, Codex, custom ids and review tiers stay as they are. It reports whether
// anything changed. It does no I/O and never mutates a TierMap another Config may share.
func MigrateClaude56Defaults(c *Config) bool {
	changed := false
	for rt, moves := range claude56Moves {
		m, ok := c.Tiers[rt]
		if !ok {
			continue
		}
		var clone tiers.TierMap
		for tier, tm := range m {
			next, ok := moves[tm.Model]
			if !ok {
				continue
			}
			if clone == nil {
				clone = maps.Clone(m)
			}
			tm.Model = next
			clone[tier] = tm
		}
		if clone != nil {
			c.Tiers[rt] = clone
			changed = true
		}
	}
	return changed
}
