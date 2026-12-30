package sprint

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func writePage(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fm(done int) string {
	return "---\nvelocity_done: " + strconv.Itoa(done) + "\nvelocity_in_progress: 2\nother: x\n---\nbody\n"
}

func vpage(label string, year, num, done int) Page {
	d := done
	return Page{Label: label, Year: year, Num: num, VelocityDone: &d}
}

func day(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

func TestReadPages(t *testing.T) {
	dir := t.TempDir()
	writePage(t, dir, "sprint-2026-02.md", fm(10))
	writePage(t, dir, "sprint-2026-01.md", "---\nvelocity_done: \"13\"\nvelocity_in_progress: '5'\nstart: 2026-01-05\nend: \"2026-01-18\"\n---\n")
	writePage(t, dir, "sprint-2026-03.md", "no frontmatter\n")
	writePage(t, dir, "sprint-pilot.md", fm(99))
	writePage(t, dir, "sprint-2026-pilot.md", fm(99))
	writePage(t, dir, "roadmap.md", fm(99))
	if err := os.Mkdir(filepath.Join(dir, "sprint-2026-09.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	pages, err := ReadPages(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 3 {
		t.Fatalf("pages = %+v", pages)
	}
	if p := pages[0]; p.Label != "sprint-2026-01" || *p.VelocityDone != 13 || *p.VelocityInProgress != 5 ||
		p.Start != day("2026-01-05") || p.End != day("2026-01-18") {
		t.Errorf("page 0 = %+v", p)
	}
	if pages[1].Label != "sprint-2026-02" || *pages[1].VelocityDone != 10 || !pages[1].End.IsZero() {
		t.Errorf("page 1 = %+v", pages[1])
	}
	if pages[2].VelocityDone != nil {
		t.Errorf("page without frontmatter has velocity: %+v", pages[2])
	}
	if p := OpenPage(pages); p == nil || p.Label != "sprint-2026-03" {
		t.Errorf("open = %+v", p)
	}
}

func TestReadPagesBadValue(t *testing.T) {
	const points, dates = " must be a whole number of points, got ", " must be a date as YYYY-MM-DD, got "
	for _, tc := range []struct{ key, val, want string }{
		{"velocity_done", "abc", points}, {"velocity_done", "-1", points}, {"velocity_done", "1.5", points},
		{"velocity_in_progress", "x", points}, {"start", "tomorrow", dates}, {"end", "2026-13-01", dates},
	} {
		dir := t.TempDir()
		writePage(t, dir, "sprint-2026-01.md", "---\n"+tc.key+": "+tc.val+"\n---\n")
		_, err := ReadPages(dir)
		want := filepath.Join(dir, "sprint-2026-01.md") + ": " + tc.key + tc.want + "\"" + tc.val + "\""
		if err == nil || err.Error() != want {
			t.Errorf("%s=%s: err = %v, want %q", tc.key, tc.val, err, want)
		}
	}
}

func TestReadPagesConflict(t *testing.T) {
	dir := t.TempDir()
	writePage(t, dir, "sprint-2026-01.md", "---\n<<<<<<< this machine 0123abcd\nvelocity_done: 1\n=======\nvelocity_done: 2\n>>>>>>> plan repo 0123abcd\n---\n")
	_, err := ReadPages(dir)
	if err == nil || !strings.Contains(err.Error(), "holds two versions between marker lines") {
		t.Errorf("err = %v", err)
	}
}

func TestReadPagesBOM(t *testing.T) {
	dir := t.TempDir()
	writePage(t, dir, "sprint-2026-01.md", "\ufeff---\nvelocity_done: 13\n---\nbody\n")
	pages, err := ReadPages(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 || pages[0].VelocityDone == nil || *pages[0].VelocityDone != 13 {
		t.Errorf("pages = %+v", pages)
	}
}

func TestReadPagesUnclosedFrontmatter(t *testing.T) {
	dir := t.TempDir()
	writePage(t, dir, "sprint-2026-01.md", "---\nvelocity_done: TBD\nbody\n")
	pages, err := ReadPages(dir)
	if err != nil {
		t.Fatalf("err = %v, want none", err)
	}
	if len(pages) != 1 || pages[0].VelocityDone != nil {
		t.Errorf("pages = %+v", pages)
	}
}

func TestReadPagesMissingDir(t *testing.T) {
	if pages, err := ReadPages(filepath.Join(t.TempDir(), "nope")); err != nil || pages != nil {
		t.Errorf("%v %v", pages, err)
	}
}

func TestNextStart(t *testing.T) {
	ended := func(dates ...string) (out []Page) {
		for _, d := range dates {
			out = append(out, Page{End: day(d)})
		}
		return out
	}
	today := time.Date(2026, 3, 20, 23, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		pages []Page
		days  int
		want  string
	}{
		{"no pages", nil, 14, "2026-03-20"},
		{"no page with an end", []Page{{}}, 14, "2026-03-20"},
		{"after the last end", ended("2026-03-25", "2026-03-10"), 14, "2026-03-26"},
		{"a week that ends today", ended("2026-03-13"), 7, "2026-03-14"},
		{"a week that is over", ended("2026-03-12"), 7, "2026-03-20"},
		{"two weeks that end today", ended("2026-03-06"), 14, "2026-03-07"},
		{"two weeks that are over", ended("2026-03-05"), 14, "2026-03-20"},
	} {
		if got := NextStart(tc.pages, today, tc.days); got != day(tc.want) {
			t.Errorf("%s: %s, want %s", tc.name, dateText(got), tc.want)
		}
	}
}

func TestNext(t *testing.T) {
	cases := []struct {
		name   string
		pages  []Page
		label  string
		source string
		points *float64
		used   int
	}{
		{"no pages", nil, "sprint-2026-01", "estimate", nil, 0},
		{"year rollover", []Page{vpage("sprint-2025-06", 2025, 6, 4), vpage("sprint-2025-07", 2025, 7, 5)}, "sprint-2026-01", "estimate", nil, 2},
		{"estimate with fewer than 3", []Page{vpage("sprint-2026-01", 2026, 1, 13), vpage("sprint-2026-02", 2026, 2, 10)}, "sprint-2026-03", "estimate", nil, 2},
		{"page without velocity still numbers", []Page{{Label: "sprint-2026-01", Year: 2026, Num: 1}}, "sprint-2026-02", "estimate", nil, 0},
		{"mean of last 3 over 4 pages", []Page{
			vpage("sprint-2026-04", 2026, 4, 12), vpage("sprint-2026-01", 2026, 1, 100),
			vpage("sprint-2026-02", 2026, 2, 13), vpage("sprint-2026-03", 2026, 3, 10),
		}, "sprint-2026-05", "mean_of_last_3", fp(11.7), 3},
		{"mean of 3 rounds to one decimal", []Page{
			vpage("sprint-2026-01", 2026, 1, 1), vpage("sprint-2026-02", 2026, 2, 1), vpage("sprint-2026-03", 2026, 3, 2),
		}, "sprint-2026-04", "mean_of_last_3", fp(1.3), 3},
		{"next year sees all earlier pages", []Page{
			vpage("sprint-2025-01", 2025, 1, 3), vpage("sprint-2025-02", 2025, 2, 6), vpage("sprint-2025-03", 2025, 3, 9),
		}, "sprint-2026-01", "mean_of_last_3", fp(6), 3},
		{"later pages do not count", []Page{
			vpage("sprint-2026-01", 2026, 1, 1), vpage("sprint-2026-02", 2026, 2, 1), vpage("sprint-2026-03", 2026, 3, 1),
			vpage("sprint-2027-01", 2027, 1, 50),
		}, "sprint-2026-04", "mean_of_last_3", fp(1), 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := Next(tc.pages, day("2026-12-28"), 14)
			if err != nil {
				t.Fatal(err)
			}
			// The year is the one of the first day, though the sprint ends in the next one.
			if r.Label != tc.label || r.Start != day("2026-12-28") || r.End != day("2027-01-10") ||
				r.Capacity.Source != tc.source || len(r.Capacity.Pages) != tc.used {
				t.Fatalf("got %+v", r)
			}
			switch {
			case tc.points == nil && r.Capacity.Points != nil:
				t.Errorf("points = %v, want nil", *r.Capacity.Points)
			case tc.points != nil && (r.Capacity.Points == nil || *r.Capacity.Points != *tc.points):
				t.Errorf("points = %v, want %v", r.Capacity.Points, *tc.points)
			}
		})
	}
}

func fp(f float64) *float64 { return &f }

func TestNextLastNumber(t *testing.T) {
	_, err := Next([]Page{{Label: "sprint-2026-99", Year: 2026, Num: 99}}, day("2026-03-01"), 7)
	if err == nil || !strings.Contains(err.Error(), "sprint-2026-99 is the last sprint number of 2026") {
		t.Errorf("err = %v", err)
	}
}
