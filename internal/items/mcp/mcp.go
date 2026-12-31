// Package mcp is the mcp-server catalog item: it registers `agi run mcp`, the MCP server through which an agent reads
// and records the work of its team, in the configuration of every runtime. Runtimes without hooks also get a block that tells the
// agent when to call it.
package mcp

import (
	"path/filepath"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/items/loop"
	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/mcpserver"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// ID is the catalog item's ID.
const ID = "mcp-server"

func init() {
	catalog.Register(Item())
	catalog.RegisterComposer(composer)
}

// composer adds the rules of a plan repo to the actions at the same scope. The track item does so too, in its plan-repo
// mode, unless this one does.
var composer = catalog.Composer{
	Item:    ID,
	Targets: loop.PlanRepoTargets(),
	Section: func(_ catalog.Context, _ config.Entry, target string, runtime tiers.Runtime) (string, bool) {
		return loop.PlanRepoSection(target, runtime)
	},
}

// Item is the mcp-server catalog item.
func Item() catalog.Item {
	return catalog.Item{
		ID:          ID,
		Title:       "Team updates over MCP",
		Description: "the agi MCP server, which shows an agent what its team changed in the plan repo and which tickets are free, and lets it claim a ticket, set its status and record decisions and blockers",
		WhenToUse:   "a team has a plan repo: read its news, claim and record over MCP",
		Discover:    func(paths.Paths) map[string]string { return map[string]string{} },
		Ops:         ops,
	}
}

// args are the arguments of the agi that the runtime starts.
var args = []string{"run", "mcp"}

// codexEnv are the variables that Codex has to pass on: it starts a server with a few of its own only. Without them agi
// would not know the T3 Code thread or could look for its files elsewhere, and git could not reach the plan repo as the
// person does in a terminal. The GIT_ ones are those that agi leaves to git in the clone (planrepo.keptGitVars), but for
// the ones that debug git, and the numbered GIT_CONFIG_ ones, which a fixed list cannot name.
var codexEnv = []string{
	"T3CODE_THREAD_ID",
	"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "AGENT_CONFIG_SYNC_SECONDS",
	"SSH_AUTH_SOCK", "SSH_ASKPASS", "DBUS_SESSION_BUS_ADDRESS", "XDG_RUNTIME_DIR", // the last two for a keyring
	"GIT_SSH", "GIT_SSH_COMMAND", "GIT_SSH_VARIANT", "GIT_ASKPASS",
	"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_NOSYSTEM",
	"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL",
	"GIT_SSL_CAINFO", "GIT_SSL_CAPATH", "GIT_SSL_CERT", "GIT_SSL_KEY", "GIT_SSL_CERT_PASSWORD_PROTECTED",
	"GIT_SSL_NO_VERIFY", "GIT_SSL_VERSION", "GIT_SSL_CIPHER_LIST",
	"GIT_PROXY_SSL_CAINFO", "GIT_PROXY_SSL_CERT", "GIT_PROXY_SSL_KEY", "GIT_PROXY_SSL_CERT_PASSWORD_PROTECTED",
	"GIT_HTTP_LOW_SPEED_LIMIT", "GIT_HTTP_LOW_SPEED_TIME", "GIT_HTTP_MAX_REQUESTS", "GIT_HTTP_PROXY_AUTHMETHOD", "GIT_HTTP_USER_AGENT",
	"GIT_ALLOW_PROTOCOL", "GIT_ATTR_NOSYSTEM", "GIT_EXEC_PATH",
	"HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy",
}

func ops(ctx catalog.Context, entry config.Entry, runtime tiers.Runtime) []manifest.Op {
	list := []manifest.Op{ServerOp(ctx.Paths, runtime, entry.Project)}
	if runtime == tiers.Claude {
		return list // its hooks deliver the updates
	}
	return append(list, manifest.Op{
		Kind:      manifest.KindBlock,
		Runtime:   runtime,
		Component: "catalog",
		Path:      catalog.LayoutFor(ctx.Paths, runtime, entry.Project).Instructions,
		Content:   InstructionsBlock(),
		Markers:   manifest.Markers{catalog.BlockMarkers(ID, false)},
		Label:     "team updates instructions block",
	})
}

// InstructionsBlock is the always-on block. It names no runtime, so those that share a file share the block.
func InstructionsBlock() string {
	return content.MustRender("mcp/block.md.tmpl", struct{ Server string }{mcpserver.Name})
}

// Outputs lists every text the item renders from content/mcp.
func Outputs() []content.Output {
	return []content.Output{{Kind: content.KindBlock, Name: ID, Template: "mcp/block.md.tmpl"}}
}

// ServerOp is the op that adds the server to the configuration of a runtime. In a project the file is shared through
// git, so it names agi without a path.
func ServerOp(p paths.Paths, runtime tiers.Runtime, project string) manifest.Op {
	scope := hookcmd.ScopeUser
	if project != "" {
		scope = hookcmd.ScopeProject
	}
	command := jsonc.NewString(hookcmd.Command(p, scope))
	op := manifest.Op{Kind: manifest.KindJSONSet, Runtime: runtime, Component: "catalog", Label: hookcmd.MCPLabel(command.Str)}
	switch runtime {
	case tiers.Claude:
		op.Path = p.ClaudeJSONPath()
		if project != "" {
			op.Path = filepath.Join(project, ".mcp.json")
		}
		op.Pointer = []string{"mcpServers", mcpserver.Name}
		op.Value = jsonc.NewObject(
			jsonc.Member{Key: "type", Value: jsonc.NewString("stdio")},
			jsonc.Member{Key: "command", Value: command},
			jsonc.Member{Key: "args", Value: list(args)},
		)
	case tiers.OpenCode:
		dir := p.OpencodeDir()
		if project != "" {
			dir = project
		}
		op.Path = catalog.OpencodeConfigPath(dir)
		op.Pointer = []string{"mcp", mcpserver.Name}
		op.Value = jsonc.NewObject(
			jsonc.Member{Key: "enabled", Value: jsonc.NewBool(true)},
			jsonc.Member{Key: "type", Value: jsonc.NewString("local")},
			jsonc.Member{Key: "command", Value: list(append([]string{command.Str}, args...))},
		)
	case tiers.Codex:
		dir := p.CodexDir()
		if project != "" {
			dir = filepath.Join(project, ".codex")
		}
		table := "[mcp_servers." + mcpserver.Name + "]"
		op.Kind = manifest.KindBlock
		op.Path = filepath.Join(dir, "config.toml")
		// A JSON string is a TOML string, and an array of them an array.
		op.Content = table + "\ncommand = " + jsonc.Marshal(command) + "\nargs = " + jsonc.Marshal(list(args)) + "\nenv_vars = " + jsonc.Marshal(list(codexEnv))
		op.Markers = manifest.Markers{catalog.BlockMarkers(ID, true)}
		op.Conflict = table
	case tiers.Pi:
		op.Path = filepath.Join(p.PiDir(), "mcp.json")
		if project != "" {
			op.Path = filepath.Join(project, ".pi", "mcp.json")
		}
		op.Pointer = []string{"mcpServers", mcpserver.Name}
		op.Value = jsonc.NewObject(jsonc.Member{Key: "command", Value: command}, jsonc.Member{Key: "args", Value: list(args)})
	}
	return op
}

func list(words []string) *jsonc.Value {
	values := make([]*jsonc.Value, len(words))
	for i, w := range words {
		values[i] = jsonc.NewString(w)
	}
	return jsonc.NewArray(values...)
}
