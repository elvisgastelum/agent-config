package planrepo

import (
	"regexp"
	"slices"
	"strings"
)

// RecordDirs are the folders of a plan that hold one JSON file per record or event. Only files in them are
// committed by a sync. A test of planstore compares them with the tables of a plan.
var RecordDirs = []string{
	"facts", "decisions", "epics", "tickets", "blocks", "findings",
	"design_tracks", "design_designs", "design_elements", "design_states", "design_requirements", "design_trace", "design_gates", "design_gaps",
	"figma_tracks", "figma_designs", "figma_elements", "figma_states", "figma_requirements", "figma_trace", "figma_gates", "figma_gaps", // their old names
	"progress/events",
}

type fileKind int

const (
	unknownFile fileKind = iota
	recordFile           // JSON that agi writes; a record never changes, and git never has to merge one
	bodyText             // the Markdown body of a record
	pageFile             // a PRD, a sprint page or the roadmap
)

var planMonth = regexp.MustCompile(`^(?:0[1-9]|1[0-2])-[0-9]{4}$`)

// kindOf is what the slash path rel of the plan repo holds by its name (see the layout in docs/plan-repo.md).
func kindOf(rel string) fileKind {
	parts := strings.Split(rel, "/")
	for _, p := range parts {
		if strings.HasPrefix(p, ".") || nameProblem(p) != "" {
			return unknownFile // temporary files of agi and of editors start with a dot
		}
	}
	if len(rel) > maxPathLen {
		return unknownFile
	}
	switch parts[0] {
	case "prds":
		if len(parts) >= 3 {
			return pageFile
		}
	case "sprints":
		if len(parts) >= 2 {
			return pageFile
		}
	case PlansDir:
		if len(parts) < 4 || !planMonth.MatchString(parts[1]) {
			return unknownFile
		}
		if _, ok := BodyRecord(strings.Join(parts[1:], "/")); ok {
			return bodyText
		}
		in, name := strings.Join(parts[3:len(parts)-1], "/"), parts[len(parts)-1]
		if in == "" && name == "plan.json" || strings.HasSuffix(name, ".json") && slices.Contains(RecordDirs, in) {
			return recordFile
		}
	}
	return unknownFile
}
