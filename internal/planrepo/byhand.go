package planrepo

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Files that somebody deletes in the clone are not the way to remove something: a record comes back, because no
// other machine would hear of it, and a body or a page goes away for everyone. The messages say so, and name the
// command that does it.

// plainID is an id that needs no quoting in SQL and in a shell.
var plainID = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// removed are the notes on bodies and pages that were gone before the command began.
func (s *Sync) removed(r refs, files []CommitFile) (notes []string) {
	if !s.before {
		return nil
	}
	var names []string
	for _, f := range files {
		again := func(o CommitFile) bool { return !o.Deleted && strings.EqualFold(o.Path, f.Path) }
		// Of the records only an event that a snapshot holds is deleted, which nobody needs to hear about.
		if f.Deleted && kindOf(f.Path) != recordFile && !slices.ContainsFunc(files, again) { // else it only got another spelling
			names = append(names, f.Path)
		}
	}
	for i, name := range names {
		if i == notesShown {
			return append(notes, fmt.Sprintf("%d more files were deleted on this machine, and agi deletes them for everyone. git -C %s show --stat %.12s names what was there", len(names)-i, s.c.Root, r.local))
		}
		notes = append(notes, fmt.Sprintf("%s was deleted on this machine, and agi deletes it for everyone. git -C %s show %.12s:%s still shows it. %s",
			plainPath(name), s.c.Root, r.local, name, insteadOf([]string{name})))
	}
	return notes
}

// insteadOf names the command that removes the first of the files names, or puts their plan away.
func insteadOf(names []string) string {
	const rule = "Do not delete files in the clone by hand. "
	name := knownName(names[0])
	for _, n := range names {
		if n = knownName(n); path.Base(n) == "plan.json" && strings.Count(n, "/") == 3 {
			name = n // all of the plan went
		}
	}
	parts := strings.Split(name, "/")
	if kindOf(name) == pageFile && parts[0] == PRDsDir {
		return rule + "To remove a PRD for everyone, run agi run prd remove <id>"
	}
	if kindOf(name) == pageFile {
		return rule + "To remove a sprint page or the roadmap for everyone, run agi run sprint remove " + ShellWord(name)
	}
	if len(parts) < 4 || parts[0] != PlansDir {
		return strings.TrimSpace(rule)
	}
	query := func(sql string) string {
		plan := parts[1] + "/" + parts[2]
		if !plainID.MatchString(parts[2]) {
			plan = "<plan>"
		}
		return fmt.Sprintf("agi run query --plan %s \"%s\"", plan, sql)
	}
	table, isBody := parts[3], kindOf(name) == bodyText
	id, err := url.PathUnescape(strings.TrimSuffix(parts[len(parts)-1], path.Ext(name)))
	if err != nil || !plainID.MatchString(id) {
		id = "<id>"
	}
	switch {
	case len(parts) == 4 && isBody:
		return rule + "To clear a body, run " + query("UPDATE plan SET body = NULL")
	case len(parts) == 4:
		return rule + "To put a plan away, run " + query("UPDATE plan SET state = 'archived'") + ", or set it to cancelled"
	case isBody:
		return rule + "To clear a body, run " + query(fmt.Sprintf("UPDATE %s SET body = NULL WHERE id = '%s'", table, id))
	case table == "progress":
		return rule + "Events are the history of the plan and stay"
	case slices.Contains([]string{"tickets", "epics", "facts", "decisions", "findings"}, table):
		return rule + "To remove a record for everyone, run " + query(fmt.Sprintf("DELETE FROM %s WHERE id = '%s'", table, id))
	}
	return rule + "To remove a record for everyone, run a DELETE FROM " + table + " with " + query("...")
}
