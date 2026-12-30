package sprint

import (
	"strings"
	"testing"
	"time"
)

func TestNewPage(t *testing.T) {
	for _, c := range []Capacity{
		{Source: "estimate"},
		{Source: "mean_of_last_3", Points: fp(11.7)},
	} {
		data, err := NewPage(&NextResult{Label: "sprint-2026-02", Start: day("2026-03-01"), End: day("2026-03-14"), Capacity: c})
		if err != nil {
			t.Fatal(err)
		}
		front, body, ok := strings.Cut(strings.TrimPrefix(string(data), "---\n"), "\n---\n")
		if !ok {
			t.Fatalf("no frontmatter:\n%s", data)
		}
		capacity := "capacity: 11.7"
		if c.Points == nil {
			capacity = "capacity: <puntos planeados>"
		}
		for _, want := range []string{"title: Sprint 2026-02 · 2026-03-01 – 2026-03-14", "sprint: sprint-2026-02",
			"start: 2026-03-01", "end: 2026-03-14", "capacity_source: " + c.Source, capacity} {
			if !strings.Contains("\n"+front+"\n", "\n"+want+"\n") {
				t.Errorf("frontmatter lacks %q:\n%s", want, front)
			}
		}
		if rest := strings.Replace(front, "capacity: <puntos planeados>", "", 1); strings.Contains(rest, "<") {
			t.Errorf("a placeholder is left:\n%s", front)
		}
		for _, no := range []string{"velocity_done", "velocity_in_progress", "closed:"} {
			if strings.Contains(front, no) {
				t.Errorf("frontmatter has %s:\n%s", no, front)
			}
		}
		if !strings.Contains(body, "\n# Sprint 2026-02 · 2026-03-01 – 2026-03-14\n") {
			t.Errorf("body = %s", body)
		}

		dir := t.TempDir()
		writePage(t, dir, "sprint-2026-02.md", string(data))
		pages, err := ReadPages(dir)
		if err != nil || len(pages) != 1 || pages[0].Start != day("2026-03-01") || pages[0].End != day("2026-03-14") ||
			pages[0].VelocityDone != nil || pages[0].VelocityInProgress != nil {
			t.Errorf("read back: %+v, %v", pages, err)
		}
	}
}

func TestNewRoadmap(t *testing.T) {
	data, err := NewRoadmap(time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if text := string(data); !strings.HasPrefix(text, "# Roadmap · actualizado 2026-03-01\n") || strings.Contains(text, "<AAAA") ||
		!strings.HasSuffix(text, "\n") || strings.HasSuffix(text, "\n\n") {
		t.Errorf("roadmap = %q", text)
	}
}
