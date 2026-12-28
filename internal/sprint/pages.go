// Package sprint holds the logic of `agent-config run sprint next` and `run sprint tally`: the sprint
// pages of the company folder and the points of a sprint (docs/sprint.md).
package sprint

import (
	"bufio"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var pageName = regexp.MustCompile(`^sprint-(\d{4})-(\d{2})\.md$`)

// Page is one numbered sprint page. The velocity fields are nil when the page does not set them.
type Page struct {
	Label              string
	Year, Num          int
	VelocityDone       *int
	VelocityInProgress *int
}

// ReadPages reads the numbered sprint pages directly inside dir, oldest label first. Other
// files, sub-folders included, are ignored.
func ReadPages(dir string) ([]Page, error) {
	entries, err := os.ReadDir(dir)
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
		pages = append(pages, p)
	}
	sort.Slice(pages, func(i, j int) bool { return pages[i].Label < pages[j].Label })
	return pages, nil
}

// readFrontmatter returns the key: value pairs between a first line "---" and the next "---".
// A leading UTF-8 BOM is skipped, and a block that never closes is no frontmatter at all.
func readFrontmatter(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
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

// NextResult is the label of the next sprint page and its capacity.
type NextResult struct {
	Label    string
	Capacity Capacity
}

// Next names the next sprint page of year and works out its capacity from the pages before it.
func Next(pages []Page, year int) (*NextResult, error) {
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
	return &NextResult{Label: label, Capacity: c}, nil
}
