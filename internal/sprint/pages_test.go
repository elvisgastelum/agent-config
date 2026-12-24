package sprint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePage(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fm(done int) string {
	return "---\nvelocity_done: " + itoa(done) + "\nvelocity_in_progress: 2\nother: x\n---\nbody\n"
}

func itoa(n int) string {
	s := ""
	if n == 0 {
		return "0"
	}
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

func vpage(label string, year, num, done int) Page {
	d := done
	return Page{Label: label, Year: year, Num: num, VelocityDone: &d}
}

func TestReadPages(t *testing.T) {
	dir := t.TempDir()
	writePage(t, dir, "sprint-2026-02.md", fm(10))
	writePage(t, dir, "sprint-2026-01.md", "---\nvelocity_done: \"13\"\nvelocity_in_progress: '5'\n---\n")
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
	if pages[0].Label != "sprint-2026-01" || *pages[0].VelocityDone != 13 || *pages[0].VelocityInProgress != 5 {
		t.Errorf("page 0 = %+v", pages[0])
	}
	if pages[1].Label != "sprint-2026-02" || *pages[1].VelocityDone != 10 {
		t.Errorf("page 1 = %+v", pages[1])
	}
	if pages[2].VelocityDone != nil {
		t.Errorf("page without frontmatter has velocity: %+v", pages[2])
	}
}

func TestReadPagesBadVelocity(t *testing.T) {
	for _, tc := range []struct{ key, val string }{
		{"velocity_done", "abc"}, {"velocity_done", "-1"}, {"velocity_done", "1.5"},
		{"velocity_in_progress", "x"},
	} {
		dir := t.TempDir()
		writePage(t, dir, "sprint-2026-01.md", "---\n"+tc.key+": "+tc.val+"\n---\n")
		_, err := ReadPages(dir)
		want := filepath.Join(dir, "sprint-2026-01.md") + ": " + tc.key + " must be a whole number of points, got \"" + tc.val + "\""
		if err == nil || err.Error() != want {
			t.Errorf("%s=%s: err = %v, want %q", tc.key, tc.val, err, want)
		}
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
	if _, err := ReadPages(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Error("want a read error")
	}
}

func TestNext(t *testing.T) {
	cases := []struct {
		name   string
		pages  []Page
		year   int
		label  string
		source string
		points *float64
		used   int
	}{
		{"no pages", nil, 2026, "sprint-2026-01", "estimate", nil, 0},
		{"year rollover", []Page{vpage("sprint-2025-06", 2025, 6, 4), vpage("sprint-2025-07", 2025, 7, 5)}, 2026, "sprint-2026-01", "estimate", nil, 2},
		{"pilot pages ignored", func() []Page {
			dir := t.TempDir()
			writePage(t, dir, "sprint-pilot.md", fm(1))
			writePage(t, dir, "sprint-2026-pilot.md", fm(1))
			p, err := ReadPages(dir)
			if err != nil {
				t.Fatal(err)
			}
			return p
		}(), 2026, "sprint-2026-01", "estimate", nil, 0},
		{"estimate with fewer than 3", []Page{vpage("sprint-2026-01", 2026, 1, 13), vpage("sprint-2026-02", 2026, 2, 10)}, 2026, "sprint-2026-03", "estimate", nil, 2},
		{"page without velocity still numbers", []Page{{Label: "sprint-2026-01", Year: 2026, Num: 1}}, 2026, "sprint-2026-02", "estimate", nil, 0},
		{"mean of last 3 over 4 pages", []Page{
			vpage("sprint-2026-04", 2026, 4, 12), vpage("sprint-2026-01", 2026, 1, 100),
			vpage("sprint-2026-02", 2026, 2, 13), vpage("sprint-2026-03", 2026, 3, 10),
		}, 2026, "sprint-2026-05", "mean_of_last_3", fp(11.7), 3},
		{"mean of 3 rounds to one decimal", []Page{
			vpage("sprint-2026-01", 2026, 1, 1), vpage("sprint-2026-02", 2026, 2, 1), vpage("sprint-2026-03", 2026, 3, 2),
		}, 2026, "sprint-2026-04", "mean_of_last_3", fp(1.3), 3},
		{"next year sees all earlier pages", []Page{
			vpage("sprint-2025-01", 2025, 1, 3), vpage("sprint-2025-02", 2025, 2, 6), vpage("sprint-2025-03", 2025, 3, 9),
		}, 2026, "sprint-2026-01", "mean_of_last_3", fp(6), 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := Next(tc.pages, tc.year)
			if err != nil {
				t.Fatal(err)
			}
			if r.Label != tc.label || r.Capacity.Source != tc.source || len(r.Capacity.Pages) != tc.used {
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

func TestNextOnlyEarlierPagesCount(t *testing.T) {
	// A sprint-2027 page cannot feed the capacity of sprint-2026-xx.
	pages := []Page{
		vpage("sprint-2026-01", 2026, 1, 1), vpage("sprint-2026-02", 2026, 2, 1), vpage("sprint-2026-03", 2026, 3, 1),
		vpage("sprint-2027-01", 2027, 1, 50),
	}
	r, err := Next(pages, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if r.Label != "sprint-2026-04" || *r.Capacity.Points != 1 {
		t.Errorf("got %+v", r)
	}
}

func TestNextLastNumber(t *testing.T) {
	_, err := Next([]Page{{Label: "sprint-2026-99", Year: 2026, Num: 99}}, 2026)
	if err == nil || !strings.Contains(err.Error(), "sprint-2026-99 is the last sprint number of 2026") {
		t.Errorf("err = %v", err)
	}
}
