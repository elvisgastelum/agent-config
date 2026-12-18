package planningguard

import (
	"io"
	"regexp"
	"slices"
	"strings"
)

// commandTag matches a slash command the user typed, as the transcript records it.
var commandTag = regexp.MustCompile(`<command-name>/([^<]+)</command-name>`)

// maintenance lists the built-in Claude Code slash commands that are not actions: they look
// after the session (its context, model, cost, settings) and never end a run, so /prd then
// /compact keeps /prd the most recent action. Any other slash command, /brief or a plugin
// command, ends it.
var maintenance = map[string]bool{
	"add-dir": true, "agents": true, "bug": true, "clear": true, "compact": true, "config": true,
	"context": true, "cost": true, "doctor": true, "exit": true, "export": true, "feedback": true,
	"help": true, "hooks": true, "ide": true, "login": true, "logout": true, "mcp": true,
	"memory": true, "model": true, "output-style": true, "permissions": true,
	"privacy-settings": true, "release-notes": true, "resume": true, "rewind": true,
	"status": true, "statusline": true, "terminal-setup": true, "theme": true, "todos": true,
	"usage": true, "vim": true,
}

// MaintenanceCommands returns the names, without the slash, of the maintenance commands
// MostRecentAction skips, sorted. It is a copy: the list itself cannot be changed.
func MaintenanceCommands() []string {
	names := make([]string, 0, len(maintenance))
	for name := range maintenance {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// recentTracker follows the transcript for the latest action: the latest slash command the
// user typed decides, maintenance commands aside. A Skill call from the assistant of one of the
// tracked actions counts as that slash command, but a call of any other skill does not change
// it, so helper skills a run loads do not end it.
type recentTracker struct {
	actions []string
	last    string
}

// visit reads one transcript line; it never stops the scan.
func (t *recentTracker) visit(line []byte) bool {
	if !strings.Contains(string(line), "command-name") && !strings.Contains(string(line), "Skill") {
		return false
	}
	entry, ok := ParseLine(line)
	if !ok {
		return false
	}
	// A compact summary retells earlier turns, command tags included; it is not a new action.
	if Field(entry, "isMeta") == true || Field(entry, "isCompactSummary") == true {
		return false
	}
	content := Field(Field(entry, "message"), "content")
	switch Field(entry, "type") {
	case "user":
		if s, ok := content.(string); ok {
			for _, m := range commandTag.FindAllStringSubmatch(s, -1) {
				if !maintenance[m[1]] {
					t.last = m[1]
				}
			}
		}
	case "assistant":
		items, _ := content.([]any)
		for _, item := range items {
			if Field(item, "type") != "tool_use" || Field(item, "name") != "Skill" {
				continue
			}
			if skill, ok := Field(Field(item, "input"), "skill").(string); ok && slices.Contains(t.actions, skill) {
				t.last = skill
			}
		}
	}
	return false
}

// result is the most recent action when it is one of the tracked ones, else "".
func (t *recentTracker) result() string {
	if slices.Contains(t.actions, t.last) {
		return t.last
	}
	return ""
}

// MostRecentAction returns which of actions is the most recent action in the JSONL transcript,
// or "" when none of them is: when none was invoked, or another action came after the latest
// of them. The latest slash command the user typed decides: /prd then /brief gives "", /brief
// then /prd gives "prd". Maintenance commands do not count: /prd then /compact gives "prd". A
// Skill call of a tracked action counts as that action; a call of any other skill changes
// nothing. Lines that are not JSON are skipped.
func MostRecentAction(r io.Reader, actions ...string) string {
	t := recentTracker{actions: actions}
	ScanTranscript(r, t.visit)
	return t.result()
}

// MostRecentActionAt runs MostRecentAction over the transcript file at path; a missing,
// unreadable or non-regular file reads as an empty transcript, which gives "".
func MostRecentActionAt(path any, actions ...string) string {
	t := recentTracker{actions: actions}
	ReadTranscript(path, t.visit)
	return t.result()
}
