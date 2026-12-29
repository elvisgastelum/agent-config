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
	macfix      = "fix-claude-code-permissions"
)

// All returns the top-level commands, a fresh copy on each call. An item owns a command when its
// texts, hooks or settings run it.
func All() []Command {
	json := []string{"json"}
	// The owner of the team tracking commands until they get an item of their own.
	tracking := []string{planning}
	return []Command{
		{Name: "install", Summary: "re-apply the saved catalog items", When: "to add an item, or to restore the saved ones",
			Access: Writes, DryRun: true},
		{Name: "catalog", Summary: "list catalog items and where they are installed", When: "to see which items exist and which are installed",
			Access: Reads, ReadFlags: json, NoReapply: true},
		{Name: "status", Summary: "list what agent-config installed and whether it changed", When: "to see which installed files were edited",
			Access: Reads, ReadFlags: json},
		{Name: "doctor", Summary: "check runtimes and prerequisites", When: "when a runtime or a tool seems to be missing",
			Access: Reads, ReadFlags: json},
		{Name: "config", Summary: "print the saved configuration and its path", When: "to read the saved choices or find their file",
			Access: Reads, ReadFlags: json},
		{Name: "products", Summary: "list, add, change or remove the products in products.json", When: "to manage where the PRDs of each product live",
			Owners: []string{prd, sprint}, Access: Writes, Subs: []Command{
				{Name: "list", Summary: "list the products in products.json", When: "to find a product id or its PRD folder",
					Access: Reads, ReadFlags: json},
				{Name: "add", Summary: "add a product to products.json", When: "when a product has no entry yet",
					Access: Writes},
				{Name: "set", Summary: "change a product in products.json", When: "when the folder, URL or name of a product changes",
					Access: Writes},
				{Name: "remove", Summary: "remove a product from products.json", When: "when a product no longer has PRDs here",
					Access: Writes},
			}},
		{Name: "company", Summary: "show or set the company location in products.json", When: "to manage where the company pages live",
			Owners: []string{sprint}, Access: Writes, Subs: []Command{
				{Name: "show", Summary: "show the company location in products.json", When: "to find the folder or URL of the company pages",
					Access: Reads, ReadFlags: json},
				{Name: "set", Summary: "set the company location in products.json", When: "when the company folder, URL or remote changes",
					Access: Writes},
			}},
		// /sprint runs prd check on the PRDs of a sprint.
		{Name: "prd", Summary: "find, check and number PRDs", When: "when you write, look up or review a PRD",
			Owners: []string{prd, sprint}, Access: Writes, Subs: []Command{
				{Name: "id", Summary: "print the next free PRD id of a product", When: "before you create a PRD",
					Access: Reads, Operands: true},
				{Name: "find", Summary: "print the local file of a PRD, found by its id or URL", When: "when you have a PRD id or link and need its file",
					Access: Reads, Operands: true},
				{Name: "check", Summary: "check a PRD against the ready gate", When: "before a PRD is planned or goes into a sprint",
					Access: Reads, Operands: true},
				{Name: "scan", Summary: "block on secrets in PRD files", When: "before you commit or push PRD files",
					Access: Reads, Operands: true},
			}},
		{Name: "sprint", Summary: "name the next sprint page and tally the points of a sprint", When: "when you plan or close a sprint",
			Owners: []string{sprint}, Access: Writes, Subs: []Command{
				{Name: "next", Summary: "print the next sprint page label and its capacity source", When: "before you create a sprint page",
					Access: Reads, ReadFlags: json},
				{Name: "tally", Summary: "print the sprint points done and in progress", When: "to count points from the tasks JSON on stdin",
					Access: Reads, ReadFlags: json},
			}},
		{Name: "uninstall", Summary: "remove an installed item and restore what it replaced", When: "to remove one item, or all of agent-config",
			Access: Writes, DryRun: true},
		{Name: "finish-upgrade", Summary: "take over an install of the TypeScript agent-config", When: "when a TypeScript install is still on this machine",
			Access: Writes, NoReapply: true, DryRun: true},
		{Name: "self-update", Summary: "update agent-config itself", When: "to get a new version or to switch the channel",
			Access: Writes, DryRun: true},
		// Its words name a page, also when they spell a command such as `run query`: it runs none.
		{Name: Guide, Summary: "print how to use agi: the overview, or one page", When: "when no loaded skill tells how to do it with agi",
			Access: Reads, Operands: true, NoReapply: true, OwnArgs: true},
		// Bare it lists, but the mark answers for a call naming a command the table does not know.
		{Name: Run, Summary: "list and run the commands of installed items", When: "to see or run what the installed items offer",
			Access: Writes},
		// Even diagnose starts a program: the binary that --binary names.
		{Name: "fix-claude-code", Summary: "diagnose and repair a Claude Code binary that macOS blocks", When: "when Claude Code hangs or never starts on a Mac",
			Owners: []string{macfix}, Access: Writes, Subs: []Command{
				{Name: "diagnose", Summary: "check why macOS blocks Claude Code, repair nothing", When: "first, to see what is wrong",
					Access: Writes},
				{Name: "fix", Summary: "repair Claude Code on this Mac", When: "after diagnose found a block on this Mac",
					Access: Writes},
				{Name: "remote", Summary: "diagnose or repair another Mac over ssh", When: "when the blocked Mac is another one",
					Access: Writes},
			}},
		// It starts a headless agent.
		{Name: "delegate", Summary: "run a ladder agent headlessly and print only its reply", When: "when you cannot start a ladder agent yourself",
			Owners: []string{modelLadder, continueID, brief, t3}, Access: Writes, NoReapply: true},
		// A guard hook runs git in the folder its stdin names, which no guard can check.
		{Name: "hook", Summary: "run an agent runtime hook", When: "never by hand: the hooks of a runtime call it",
			Owners: []string{modelLadder, commit, brief, planning, prd, sprint}, Access: Writes, OwnArgs: true, RuntimeRun: true},
		// It runs git the same way.
		{Name: "statusline", Summary: "print the agent status line", When: "never by hand: the runtime draws it",
			Owners: []string{statusline}, Access: Writes, OwnArgs: true, RuntimeRun: true},
		// Without a subcommand it opens the plan hub.
		{Name: "plan", Summary: "start, list, import and export plans", When: "to start, find or share a plan",
			Owners: []string{planning, continueID, brief}, Access: Writes, InRepo: true, OwnArgs: true, Subs: []Command{
				{Name: "new", Summary: "start a JSON plan", When: "when planned work has no plan yet",
					Access: WritesPlans, InRepo: true},
				{Name: "import", Summary: "bring a SQLite plan into the checkout as a JSON plan", When: "when a plan is still only a SQLite file",
					Access: WritesPlans, InRepo: true},
				{Name: "export", Summary: "write a JSON plan as a standalone SQLite file", When: "to open or send a plan as one SQLite file",
					Access: WritesPlans, InRepo: true},
				{Name: "progress", Summary: "show the status and owner of each ticket of a plan", When: "before you take a ticket, or to report on a plan",
					Access: Reads, ReadFlags: []string{"plan", "project"}, InRepo: true},
				// It commits and pushes.
				{Name: "publish", Summary: "check a JSON plan, then commit and push only its directory", When: "to share a plan with the team",
					Access: Writes, InRepo: true},
				// These three belong to the team tracking: they commit and push in the clone of the plan
				// repo, or write the settings of the code repo.
				{Name: "compact", Summary: "fold the old events of a plan into a snapshot", When: "when the event history of a plan grew long",
					Owners: tracking, Access: Writes, InRepo: true, Unavailable: true},
				{Name: "move", Summary: "copy the plans of this repository into the plan repo", When: "when a team starts to share one plan repo",
					Owners: tracking, Access: Writes, InRepo: true, Unavailable: true},
				{Name: "repo", Summary: "create or connect the plan repo of a team", When: "when a team keeps its plans in one repository",
					Owners: tracking, Access: Writes, InRepo: true, Unavailable: true, Subs: []Command{
						{Name: "create", Summary: "turn an empty git remote into a plan repo", When: "once per team, before anyone connects",
							Access: Writes, InRepo: true, Unavailable: true},
						{Name: "connect", Summary: "connect this repository to a plan repo", When: "once per code repository of the team",
							Access: Writes, InRepo: true, Unavailable: true},
					}},
			}},
		// Its SQL decides whether it writes, and the table cannot see it.
		{Name: "query", Summary: "run one SQL statement on a plan", When: "to read or change the rows of a plan",
			Owners: []string{planning, continueID, brief, design}, Access: WritesPlans, InRepo: true, OwnArgs: true},
		// It pushes the claim.
		{Name: "claim", Summary: "claim a ticket for this session", When: "before you start work on a shared ticket",
			Owners: tracking, Access: Writes, InRepo: true, OwnArgs: true, NoOldName: true, Unavailable: true},
		{Name: "inbox", Summary: "show what changed for this session", When: "to see what others changed since you last looked",
			Owners: tracking, Access: Reads, InRepo: true, OwnArgs: true, NoOldName: true, Unavailable: true},
		// Its stdin names the tools it runs, also those that write, and the table cannot see it. A
		// runtime starts the server itself, so no guard has to let a shell call of it pass.
		{Name: "mcp", Summary: "serve the tracking tools over stdio", When: "never by hand: a runtime starts the server",
			Owners: tracking, Access: Writes, InRepo: true, OwnArgs: true, NoOldName: true, RuntimeRun: true, Unavailable: true},
	}
}
