package commands

// The catalog item ids of the owners. This package cannot import the items; a test of the cli
// package checks each id against the catalog.
const (
	modelLadder = "model-ladder"
	commit      = "commit"
	continueID  = "continue"
	brief       = "brief"
	planning    = "planning"
	prd         = "prd"
	sprint      = "sprint"
	t3          = "t3-code-integration"
	design      = "design-source-of-truth"
	statusline  = "statusline"
	track       = "track"
	mcpServer   = "mcp-server"
	macfix      = "fix-claude-code-permissions"
)

// All returns the top-level commands, a fresh copy on each call. An item owns a command when its
// texts, hooks or settings run it.
func All() []Command {
	json := []string{"json"}
	// The owners of the team tracking commands.
	tracking := []string{track, planning, mcpServer}
	return []Command{
		{Name: "install", Access: Writes},
		{Name: "catalog", Access: Reads, ReadFlags: json, NoReapply: true},
		{Name: "status", Access: Reads, ReadFlags: json},
		{Name: "doctor", Access: Reads, ReadFlags: json},
		{Name: "config", Access: Reads, ReadFlags: json},
		{Name: "products", Owners: []string{prd, sprint}, Access: Writes, Subs: []Command{
			{Name: "list", Access: Reads, ReadFlags: json},
			{Name: "add", Access: Writes},
			{Name: "set", Access: Writes},
			{Name: "remove", Access: Writes},
		}},
		{Name: "company", Owners: []string{sprint}, Access: Writes, Subs: []Command{
			{Name: "show", Access: Reads, ReadFlags: json},
			{Name: "set", Access: Writes},
		}},
		// /sprint runs prd check on the PRDs of a sprint.
		{Name: "prd", Owners: []string{prd, sprint}, Access: Writes, Subs: []Command{
			{Name: "id", Access: Reads, Operands: true},
			{Name: "find", Access: Reads, Operands: true},
			{Name: "check", Access: Reads, Operands: true},
			{Name: "scan", Access: Reads, Operands: true},
			{Name: "new", Owners: []string{prd}, Access: WritesPages},
			{Name: "remove", Owners: []string{prd}, Access: WritesPages},
		}},
		{Name: "sprint", Owners: []string{sprint}, Access: Writes, Subs: []Command{
			{Name: "next", Access: Reads, ReadFlags: json},
			{Name: "tally", Access: Reads, ReadFlags: json, Operands: true},
			{Name: "backlog", Access: Reads, ReadFlags: json},
			{Name: "new", Access: WritesPages},
			{Name: "roadmap", Access: WritesPages},
			{Name: "take", Access: WritesPages},
			{Name: "drop", Access: WritesPages},
			{Name: "remove", Access: WritesPages},
		}},
		{Name: "uninstall", Access: Writes},
		{Name: "finish-upgrade", Access: Writes, NoReapply: true},
		{Name: "self-update", Access: Writes},
		// Bare it lists, but the mark answers for a call naming a command the table does not know.
		{Name: Run, Access: Writes},
		// Even diagnose starts a program: the binary that --binary names.
		{Name: "fix-claude-code", Owners: []string{macfix}, Access: Writes, Subs: []Command{
			{Name: "diagnose", Access: Writes},
			{Name: "fix", Access: Writes},
			{Name: "remote", Access: Writes},
		}},
		// It starts a headless agent.
		{Name: "delegate", Owners: []string{modelLadder, continueID, brief, t3}, Access: Writes, NoReapply: true},
		// A guard hook runs git in the folder its stdin names, which no guard can check.
		{Name: "hook", Owners: []string{modelLadder, commit, brief, planning, prd, sprint, track}, Access: Writes, OwnArgs: true},
		// It runs git the same way.
		{Name: "statusline", Owners: []string{statusline}, Access: Writes, OwnArgs: true},
		// Without a subcommand it opens the plan hub.
		{Name: "plan", Owners: []string{planning, continueID, brief, track, mcpServer}, Access: Writes, InRepo: true, OwnArgs: true, Subs: []Command{
			{Name: "new", Access: WritesPlans, InRepo: true},
			{Name: "import", Access: WritesPlans, InRepo: true},
			{Name: "export", Access: WritesPlans, InRepo: true},
			{Name: "progress", Access: Reads, ReadFlags: []string{"plan", "project"}, InRepo: true},
			// It commits and pushes.
			{Name: "publish", Access: Writes, InRepo: true},
			// These three belong to the team tracking: they commit and push in the clone of the plan
			// repo, or write the settings of the code repo.
			{Name: "compact", Owners: tracking, Access: Writes, InRepo: true},
			{Name: "move", Owners: tracking, Access: Writes, InRepo: true},
			{Name: "repo", Owners: tracking, Access: Writes, InRepo: true, Subs: []Command{
				{Name: "create", Access: Writes, InRepo: true},
				{Name: "connect", Access: Writes, InRepo: true},
				{Name: "allow-secret", Access: Writes, InRepo: true},
			}},
		}},
		// Its SQL decides whether it writes, and the table cannot see it. The answers of the MCP server name it.
		{Name: "query", Owners: []string{planning, continueID, brief, design, track, mcpServer}, Access: WritesPlans, InRepo: true, OwnArgs: true},
		// It pushes the claim.
		{Name: "claim", Owners: tracking, Access: Writes, InRepo: true, OwnArgs: true, NoOldName: true},
		{Name: "inbox", Owners: tracking, Access: Reads, InRepo: true, OwnArgs: true, NoOldName: true},
		// Its stdin names the tools it runs, also those that write, and the table cannot see it. A
		// runtime starts the server itself, so no guard has to let a shell call of it pass.
		{Name: "mcp", Owners: []string{track, mcpServer}, Access: Writes, InRepo: true, OwnArgs: true, NoOldName: true},
	}
}
