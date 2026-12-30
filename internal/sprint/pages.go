// Package sprint holds the logic of `agi run sprint`: the sprint pages of the plan repo and the points of a sprint,
// which come from the tickets of its plans (docs/sprint.md).
package sprint

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

var pageName = regexp.MustCompile(`^sprint-(\d{4})-(\d{2})\.md$`)

// Page is one numbered sprint page. The velocity fields are nil, and the dates zero, when the page does not set them.
type Page struct {
	Label              string
	Year, Num          int
	VelocityDone       *int
	VelocityInProgress *int
	Start, End         time.Time
}

var labelRE = regexp.MustCompile(`^sprint-\d{4}-(\d{2})$`)

// ValidLabel reports whether label is sprint-YYYY-NN, the name of a sprint page.
func ValidLabel(label string) bool {
	m := labelRE.FindStringSubmatch(label)
	return m != nil && m[1] != "00"
}

// OpenPage is the newest page whose sprint is not closed, which means that it has no velocity_done, or nil.
func OpenPage(pages []Page) *Page {
	for i := len(pages) - 1; i >= 0; i-- {
		if pages[i].VelocityDone == nil {
			return &pages[i]
		}
	}
	return nil
}

// PageOf is the page of a sprint, or nil.
func PageOf(pages []Page, label string) *Page {
	if i := slices.IndexFunc(pages, func(p Page) bool { return p.Label == label }); i >= 0 {
		return &pages[i]
	}
	return nil
}

// ReadPages reads the numbered sprint pages directly inside dir, oldest label first. Other
// files, sub-folders included, are ignored, and a folder that is not there has no pages.
func ReadPages(dir string) ([]Page, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var pages []Page
	for _, e := range entries {
		m := pageName.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		num, _ := strconv.Atoi(m[2])
		if num < 1 {
			continue
		}
		year, _ := strconv.Atoi(m[1])
		path := filepath.Join(dir, e.Name())
		fm, err := readFrontmatter(path)
		if err != nil {
			return nil, err
		}
		p := Page{Label: strings.TrimSuffix(e.Name(), ".md"), Year: year, Num: num}
		if p.VelocityDone, err = wholeNumber(path, fm, "velocity_done"); err != nil {
			return nil, err
		}
		if p.VelocityInProgress, err = wholeNumber(path, fm, "velocity_in_progress"); err != nil {
			return nil, err
		}
		if p.Start, err = date(path, fm, "start"); err != nil {
			return nil, err
		}
		if p.End, err = date(path, fm, "end"); err != nil {
			return nil, err
		}
		pages = append(pages, p)
	}
	sort.Slice(pages, func(i, j int) bool { return pages[i].Label < pages[j].Label })
	return pages, nil
}

// readFrontmatter returns the key: value pairs between a first line "---" and the next "---".
// A leading UTF-8 BOM is skipped, and a block that never closes is no frontmatter at all.
func readFrontmatter(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if planrepo.HasConflictMarkers(string(data)) {
		return nil, fmt.Errorf("%s holds two versions between marker lines; edit it to the right text first", path)
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, len(data)+1)
	out := map[string]string{}
	if !sc.Scan() || strings.TrimRight(strings.TrimPrefix(sc.Text(), "\ufeff"), " \t\r") != "---" {
		return out, sc.Err()
	}
	closed := false
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimRight(line, " \t") == "---" {
			closed = true
			break
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = unquote(strings.TrimSpace(v))
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if !closed {
		return map[string]string{}, nil
	}
	return out, nil
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}

func wholeNumber(path string, fm map[string]string, key string) (*int, error) {
	v, ok := fm[key]
	if !ok {
		return nil, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || v != strconv.Itoa(n) {
		return nil, fmt.Errorf("%s: %s must be a whole number of points, got %q", path, key, v)
	}
	return &n, nil
}

func date(path string, fm map[string]string, key string) (time.Time, error) {
	v, ok := fm[key]
	if !ok || v == "" {
		return time.Time{}, nil
	}
	day, err := time.Parse(time.DateOnly, v)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s: %s must be a date as YYYY-MM-DD, got %q", path, key, v)
	}
	return day, nil
}

func dateText(day time.Time) string {
	if day.IsZero() {
		return ""
	}
	return day.Format(time.DateOnly)
}

// CapacityPage is a page with velocity that feeds the capacity.
type CapacityPage struct {
	Label        string `json:"label"`
	VelocityDone int    `json:"velocity_done"`
}

// Capacity says where the capacity of the next sprint comes from. Points is nil for "estimate".
type Capacity struct {
	Source string         `json:"source"`
	Points *float64       `json:"points"`
	Pages  []CapacityPage `json:"pages"`
}

// NextResult is the label of the next sprint page, its first and last day, and its capacity.
type NextResult struct {
	Label      string
	Start, End time.Time
	Capacity   Capacity
}

// NextStart is the first day of the sprint after pages: the day after the last one ended, or today when a sprint from
// then on would be over already or no page says when it ended.
func NextStart(pages []Page, today time.Time, days int) time.Time {
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	var last time.Time
	for _, p := range pages {
		if p.End.After(last) {
			last = p.End
		}
	}
	if start := last.AddDate(0, 0, 1); !last.IsZero() && !start.AddDate(0, 0, days-1).Before(today) {
		return start
	}
	return today
}

// Next names the sprint of so many days that begins on start, in the year of that day, and works out its capacity from the
// pages before it.
func Next(pages []Page, start time.Time, days int) (*NextResult, error) {
	year := start.Year()
	maxNum := 0
	for _, p := range pages {
		if p.Year == year && p.Num > maxNum {
			maxNum = p.Num
		}
	}
	if maxNum >= 99 {
		return nil, fmt.Errorf("sprint-%04d-99 is the last sprint number of %04d", year, year)
	}
	label := fmt.Sprintf("sprint-%04d-%02d", year, maxNum+1)

	sorted := append([]Page(nil), pages...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Label < sorted[j].Label })
	used := []CapacityPage{}
	for _, p := range sorted {
		if p.VelocityDone != nil && p.Label < label {
			used = append(used, CapacityPage{Label: p.Label, VelocityDone: *p.VelocityDone})
		}
	}
	c := Capacity{Source: "estimate", Pages: used}
	if len(used) >= 3 {
		last := used[len(used)-3:]
		sum := 0
		for _, p := range last {
			sum += p.VelocityDone
		}
		pts := math.Round(float64(sum)/3*10) / 10
		c.Source, c.Points, c.Pages = "mean_of_last_3", &pts, last
	}
	return &NextResult{Label: label, Start: start, End: start.AddDate(0, 0, days-1), Capacity: c}, nil
}
