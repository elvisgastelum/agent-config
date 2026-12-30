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
	EventsDir, SnapshotsDir,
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
	case PRDsDir:
		if len(parts) >= 3 {
			return pageFile
		}
	case SprintsDir:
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

// knownName is name with the folders and files that kindOf knows spelled as it knows them.
func knownName(name string) string {
	parts := strings.Split(name, "/")
	lower := func(i int, known func(part string) bool) {
		if i < len(parts) && known(strings.ToLower(parts[i])) {
			parts[i] = strings.ToLower(parts[i])
		}
	}
	if len(parts) == 1 {
		lower(0, func(p string) bool { return p == SettingsFile })
		return parts[0]
	}
	lower(0, func(p string) bool { return p == PlansDir || p == PRDsDir || p == SprintsDir })
	if parts[0] != PlansDir {
		return strings.Join(parts, "/")
	}
	if len(parts) == 4 {
		lower(3, func(p string) bool { return p == "plan.json" || p == "plan.md" })
		return strings.Join(parts, "/")
	}
	for i := 3; i < len(parts)-1; i++ {
		lower(i, func(p string) bool {
			at := strings.Join(append(slices.Clone(parts[3:i]), p), "/")
			return slices.ContainsFunc(RecordDirs, func(dir string) bool { return dir == at || strings.HasPrefix(dir, at+"/") })
		})
	}
	return strings.Join(parts, "/")
}
