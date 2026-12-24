// Package gueypaction holds what the Go-only manual actions (such as prd) share: how the user
// runs one, the frontmatter each runtime reads, and where each runtime reads the file. It is the
// same behavior as the planning item's unexported helpers (continue.ts actionCommand and
// actionFrontmatter, catalog.ts actionOps).
package gueypaction

import (
	"path/filepath"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// ActionCommand is how the user runs a manual action: a slash command, or Codex's explicit
// `$skill` mention.
func ActionCommand(runtime tiers.Runtime, name string) string {
	if runtime == tiers.Codex {
		return "$" + name
	}
	return "/" + name
}

// jsonString is JSON.stringify of a string.
func jsonString(s string) string { return jsonc.Marshal(jsonc.NewString(s)) }

// ActionFrontmatter is the frontmatter for the file each runtime reads; every one keeps the
// action manual-only.
func ActionFrontmatter(runtime tiers.Runtime, name, summary, argumentHint string) string {
	desc := jsonString(summary + " Manual action only, run with " + ActionCommand(runtime, name) + ".")
	hint := "argument-hint: " + jsonString(argumentHint)
	switch runtime {
	case tiers.Claude:
		return "---\nname: " + name + "\ndescription: " + desc + "\n" + hint + "\ndisable-model-invocation: true\n---"
	case tiers.Codex:
		// Implicit invocation is turned off in agents/openai.yaml beside this file.
		return "---\nname: " + name + "\ndescription: " + desc + "\n---"
	case tiers.OpenCode:
		return "---\ndescription: " + desc + "\n---"
	case tiers.Pi:
		return "---\ndescription: " + desc + "\n" + hint + "\n---"
	}
	return ""
}

// CodexPolicy turns implicit invocation off: an explicit `$name` still works, but Codex never
// picks the skill on its own.
const CodexPolicy = "policy:\n  allow_implicit_invocation: false\n"

// ActionOps is where each runtime reads a manual-only action: a Claude skill that the model
// never invokes, an OpenCode command, a Codex skill with implicit invocation off, a Pi prompt
// template.
func ActionOps(p paths.Paths, runtime tiers.Runtime, project, name, text, label string) []manifest.Op {
	base := manifest.Op{Kind: manifest.KindFile, Runtime: runtime, Component: "catalog", Label: label + " action"}
	file := func(path, body string) manifest.Op {
		op := base
		op.Path, op.Content = path, body
		return op
	}
	skill := filepath.Join(catalog.LayoutFor(p, runtime, project).Skills, name)
	switch runtime {
	case tiers.Claude:
		return []manifest.Op{file(filepath.Join(skill, "SKILL.md"), text)}
	case tiers.OpenCode:
		dir := p.OpencodeDir()
		if project != "" {
			dir = filepath.Join(project, ".opencode")
		}
		return []manifest.Op{file(filepath.Join(dir, "commands", name+".md"), text)}
	case tiers.Codex:
		policy := file(filepath.Join(skill, "agents", "openai.yaml"), CodexPolicy)
		policy.Label = label + " action policy (explicit invocation only)"
		return []manifest.Op{file(filepath.Join(skill, "SKILL.md"), text), policy}
	case tiers.Pi:
		dir := p.PiDir()
		if project != "" {
			dir = filepath.Join(project, ".pi")
		}
		return []manifest.Op{file(filepath.Join(dir, "prompts", name+".md"), text)}
	}
	return nil
}
