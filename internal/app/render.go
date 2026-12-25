package app

import (
	"fmt"
	"strings"
)

// StatusText is the text `agi status` prints for entries, then for the items this version does
// not have; the CLI and the TUI both print it.
func StatusText(entries []StatusEntry, unknown []UnknownItem, tildify func(string) string) string {
	if len(entries) == 0 && len(unknown) == 0 {
		return "Nothing installed."
	}
	lines := make([]string, 0, len(entries)+2*len(unknown)+1)
	for _, e := range entries {
		lines = append(lines, fmt.Sprintf("%-8s %-9s %s  %s",
			e.State, e.Record.Runtime, e.Record.Label, tildify(e.Record.Path)))
	}
	if len(entries) > 0 && len(unknown) > 0 {
		lines = append(lines, "")
	}
	for _, u := range unknown {
		lines = append(lines, fmt.Sprintf("%s: %d file(s)", EntryLabel(u.Key, tildify), u.Files),
			"  uninstall: "+UninstallCommand(u.Item, u.Project))
	}
	return strings.Join(lines, "\n")
}

// DoctorText is the text `agi doctor` prints for checks; the CLI and the TUI both print it.
func DoctorText(checks []Check) string {
	lines := make([]string, 0, len(checks))
	for _, c := range checks {
		mark := "warn"
		if c.OK {
			mark = "ok  "
		}
		lines = append(lines, fmt.Sprintf("%s %-18s %s", mark, c.Name, c.Detail))
	}
	return strings.Join(lines, "\n")
}
