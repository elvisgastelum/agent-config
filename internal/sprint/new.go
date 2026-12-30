package sprint

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/content"
)

// RoadmapName is the file of the roadmap, beside the sprint pages.
const RoadmapName = "roadmap.md"

// fill replaces the first of each old text with its value.
func fill(text string, steps [][2]string) ([]byte, error) {
	for _, s := range steps {
		if !strings.Contains(text, s[0]) {
			return nil, fmt.Errorf("the template has no %q", strings.TrimSpace(s[0]))
		}
		text = strings.Replace(text, s[0], s[1], 1)
	}
	return []byte(strings.TrimRight(text, "\n") + "\n"), nil
}

// NewPage is the text of the page of a new sprint: the template with its label, dates and capacity, and without the
// velocity, which is written when the sprint closes. A capacity that somebody has to estimate stays open.
func NewPage(n *NextResult) ([]byte, error) {
	summary := strings.TrimRight(content.MustRender("sprint/templates/partner-summary.md.tmpl", nil), "\n")
	text := content.MustRender("sprint/templates/sprint.md.tmpl", struct{ PartnerSummary string }{summary})
	start, end := dateText(n.Start), dateText(n.End)
	title := fmt.Sprintf("Sprint %s · %s – %s\n", strings.TrimPrefix(n.Label, "sprint-"), start, end)
	const titleLine = "Sprint <AAAA-NN> · <fecha inicio> – <fecha fin>\n"
	steps := [][2]string{
		{"title: " + titleLine, "title: " + title},
		{"\n# " + titleLine, "\n# " + title},
		{"sprint: <etiqueta del sprint>\n", "sprint: " + n.Label + "\n"},
		{"start: <AAAA-MM-DD>\n", "start: " + start + "\n"},
		{"end: <AAAA-MM-DD>\n", "end: " + end + "\n"},
		{"capacity_source: <estimate | mean_of_last_3>\n", "capacity_source: " + n.Capacity.Source + "\n"},
		{"velocity_done: <puntos hechos al cierre>\n", ""},
		{"velocity_in_progress: <puntos en curso al cierre>\n", ""},
		{"closed: <AAAA-MM-DD>\n", ""},
	}
	if n.Capacity.Points != nil {
		steps = append(steps, [2]string{"capacity: <puntos planeados>\n", "capacity: " + strconv.FormatFloat(*n.Capacity.Points, 'f', -1, 64) + "\n"})
	}
	return fill(text, steps)
}

// NewRoadmap is the text of a new roadmap: the template with its date.
func NewRoadmap(now time.Time) ([]byte, error) {
	return fill(content.MustRender("sprint/templates/roadmap.md.tmpl", nil), [][2]string{{"<AAAA-MM-DD>", now.Format(time.DateOnly)}})
}
