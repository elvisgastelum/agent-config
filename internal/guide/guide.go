package guide

import "github.com/elvisgastelum/agent-config/internal/guide/workflows"

// Text returns the whole text of the guide: the overview with the lines of the workflow index.
func Text() string {
	var lines []Workflow
	for _, e := range workflows.Index() {
		lines = append(lines, Workflow{Page: e.Page, Summary: e.Summary, Item: e.Item})
	}
	return Overview(lines)
}
