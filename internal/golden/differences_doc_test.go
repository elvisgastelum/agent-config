package golden

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var updateDoc = flag.Bool("update", false, "rewrite the pages of docs/differences and their links in docs/intentional-differences.md")

const (
	docBegin        = "<!-- BEGIN GENERATED: testdata/differences -->"
	docEnd          = "<!-- END GENERATED: testdata/differences -->"
	pageMarker      = "<!-- Generated from testdata/differences/"
	regenerateDocs  = "go test ./internal/golden -run TestIntentionalDifferencesDoc -update"
	differencesDoc  = "intentional-differences.md"
	differencesDocs = "differences"
)

// pagePath is the page of a differences file, both slash-relative (to the differences and docs dirs).
func pagePath(rel string) string {
	return differencesDocs + "/" + strings.TrimSuffix(rel, ".yaml") + ".md"
}

// renderDifferences renders one page per differences file and the block of links to them,
// listing every entry whatever the running OS.
func renderDifferences(dir string) (map[string]string, string, []Entry, error) {
	acceptAll := func([]string) bool { return true }
	var all []Entry
	var files []string
	for _, sub := range []string{dir, filepath.Join(dir, "windows")} {
		entries, err := loadDifferences(sub, acceptAll)
		if err != nil {
			return nil, "", nil, err
		}
		all = append(all, entries...)
		matches, err := filepath.Glob(filepath.Join(sub, "*.yaml"))
		if err != nil {
			return nil, "", nil, err
		}
		for _, m := range matches {
			rel, err := filepath.Rel(dir, m)
			if err != nil {
				return nil, "", nil, err
			}
			files = append(files, filepath.ToSlash(rel))
		}
	}
	slices.Sort(files)

	pages := map[string]string{}
	var index strings.Builder
	index.WriteString(docBegin + "\n\n")
	for _, f := range files {
		page := pagePath(f)
		fmt.Fprintf(&index, "- [%s](%s)\n", f, page)

		var b strings.Builder
		up := strings.Repeat("../", strings.Count(page, "/"))
		fmt.Fprintf(&b, "%s%s by TestIntentionalDifferencesDoc. Do not edit. -->\n\n", pageMarker, f)
		fmt.Fprintf(&b, "# Listed differences: %s\n\n", f)
		fmt.Fprintf(&b, "Part of the [intentional differences](%s%s) from TypeScript 0.26.\n\n", up, differencesDoc)
		type group struct {
			reason, decision string
			paths            []string
		}
		var groups []*group
		for _, e := range all {
			rel, _ := filepath.Rel(dir, e.File)
			if filepath.ToSlash(rel) != f {
				continue
			}
			var g *group
			for _, c := range groups {
				if c.reason == e.Reason && c.decision == e.Decision {
					g = c
				}
			}
			if g == nil {
				g = &group{reason: e.Reason, decision: e.Decision}
				groups = append(groups, g)
			}
			g.paths = append(g.paths, e.Path)
		}
		if len(groups) == 0 {
			b.WriteString("No listed entries.\n")
		}
		for _, g := range groups {
			fmt.Fprintf(&b, "- %s (decision: %s)\n", strings.Join(strings.Fields(g.reason), " "), g.decision)
			for _, p := range g.paths {
				fmt.Fprintf(&b, "  - `%s`\n", p)
			}
		}
		pages[page] = b.String()
	}
	index.WriteString("\n" + docEnd)
	return pages, index.String(), all, nil
}

// checkDifferencesDoc compares docs with the differences of dir and returns the problems. With
// update it fixes them, except missing markers and stray files it did not generate.
func checkDifferencesDoc(dir, docs string, update bool) ([]string, error) {
	pages, index, _, err := renderDifferences(dir)
	if err != nil {
		return nil, err
	}
	var problems []string
	report := func(file, what string) {
		problems = append(problems, fmt.Sprintf("%s %s; regenerate with: %s", filepath.ToSlash(file), what, regenerateDocs))
	}

	for _, page := range slices.Sorted(maps.Keys(pages)) {
		file := filepath.Join(docs, filepath.FromSlash(page))
		data, err := os.ReadFile(file)
		missing := errors.Is(err, fs.ErrNotExist)
		if err != nil && !missing {
			return nil, err
		}
		switch {
		case !missing && string(data) == pages[page]:
		case update:
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(file, []byte(pages[page]), 0o644); err != nil {
				return nil, err
			}
		case missing:
			report(file, "is missing")
		default:
			report(file, "is stale")
		}
	}

	err = filepath.WalkDir(filepath.Join(docs, differencesDocs), func(file string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(docs, file)
		if err != nil {
			return err
		}
		if _, ok := pages[filepath.ToSlash(rel)]; ok {
			return nil
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		generated := strings.HasPrefix(string(data), pageMarker)
		if generated && update {
			return os.Remove(file)
		}
		if generated {
			report(file, "is an orphan: it has no differences file")
		} else {
			report(file, "is an orphan that was not generated: move or delete it by hand, then")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	docPath := filepath.Join(docs, differencesDoc)
	data, err := os.ReadFile(docPath)
	if err != nil {
		return nil, err
	}
	doc := string(data)
	start := strings.Index(doc, docBegin)
	end := strings.Index(doc, docEnd)
	switch {
	case start < 0 || end < start:
		report(docPath, fmt.Sprintf("lacks the %q and %q lines: restore them, then", docBegin, docEnd))
	case doc[start:end+len(docEnd)] == index:
	case update:
		doc = doc[:start] + index + doc[end+len(docEnd):]
		if err := os.WriteFile(docPath, []byte(doc), 0o644); err != nil {
			return nil, err
		}
	default:
		report(docPath, "has an out-of-date list of pages")
	}
	return problems, nil
}

// TestIntentionalDifferencesDoc keeps docs/differences and its links in step with testdata/differences.
func TestIntentionalDifferencesDoc(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "differences")
	docs := filepath.Join("..", "..", "docs")
	problems, err := checkDifferencesDoc(dir, docs, *updateDoc)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}

	_, _, entries, err := renderDifferences(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		rel, err := filepath.Rel(dir, e.File)
		if err != nil {
			t.Fatal(err)
		}
		page := filepath.Join(docs, filepath.FromSlash(pagePath(filepath.ToSlash(rel))))
		data, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "`"+e.Path+"`") {
			t.Errorf("%s does not list the path `%s`", page, e.Path)
		}
	}

	docPath := filepath.Join(docs, differencesDoc)
	data, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	start := strings.Index(doc, docBegin)
	end := strings.Index(doc, docEnd)
	if start < 0 || end < start {
		t.Fatalf("%s lacks the %q and %q lines", docPath, docBegin, docEnd)
	}
	hand := strings.ToLower(doc[:start] + doc[end+len(docEnd):])
	for _, want := range []string{"agi run hook", "statusline", "shim", "fail-closed", "install.sh", "self-update", "--json", "finish-upgrade"} {
		if !strings.Contains(hand, want) {
			t.Errorf("the hand-written part of %s must mention %q", docPath, want)
		}
	}
}

const (
	testEntry = "  - path: a/01/stdout\n    reason: Go differs\n    decision: parity\n"
	testHead  = "# Title\n\nBefore.\n\n"
	testTail  = "\n\nAfter.\n"
)

func writeFile(t *testing.T, file, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// differencesDirs makes a differences dir and a docs dir whose pages are not yet generated.
func differencesDirs(t *testing.T) (dir, docs string) {
	t.Helper()
	dir, docs = t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(dir, "plain.yaml"), "differences:\n"+testEntry)
	writeFile(t, filepath.Join(dir, "empty.yaml"), "")
	writeFile(t, filepath.Join(dir, "windows", "win.yaml"), "goos: [windows]\ndifferences:\n"+testEntry)
	writeFile(t, filepath.Join(docs, differencesDoc), testHead+docBegin+"\n"+docEnd+testTail)
	return dir, docs
}

func checkDocs(t *testing.T, dir, docs string, update bool) []string {
	t.Helper()
	problems, err := checkDifferencesDoc(dir, docs, update)
	if err != nil {
		t.Fatal(err)
	}
	return problems
}

func TestDifferencesDocUpdate(t *testing.T) {
	dir, docs := differencesDirs(t)
	if p := checkDocs(t, dir, docs, true); len(p) != 0 {
		t.Fatalf("update: %q", p)
	}
	if p := checkDocs(t, dir, docs, false); len(p) != 0 {
		t.Fatalf("check: %q", p)
	}
	want := testHead + docBegin + "\n\n" +
		"- [empty.yaml](differences/empty.md)\n" +
		"- [plain.yaml](differences/plain.md)\n" +
		"- [windows/win.yaml](differences/windows/win.md)\n" +
		"\n" + docEnd + testTail
	if got := readFile(t, filepath.Join(docs, differencesDoc)); got != want {
		t.Errorf("summary:\n%s", got)
	}
	want = pageMarker + "windows/win.yaml by TestIntentionalDifferencesDoc. Do not edit. -->\n\n" +
		"# Listed differences: windows/win.yaml\n\n" +
		"Part of the [intentional differences](../../intentional-differences.md) from TypeScript 0.26.\n\n" +
		"- Go differs (decision: parity)\n  - `a/01/stdout`\n"
	if got := readFile(t, filepath.Join(docs, "differences", "windows", "win.md")); got != want {
		t.Errorf("windows page:\n%s", got)
	}
	if got := readFile(t, filepath.Join(docs, "differences", "empty.md")); !strings.HasSuffix(got, "\n\nNo listed entries.\n") {
		t.Errorf("empty page:\n%s", got)
	}
}

func TestDifferencesDocProblems(t *testing.T) {
	dir, docs := differencesDirs(t)
	checkDocs(t, dir, docs, true)
	missing := filepath.Join(docs, "differences", "empty.md")
	stale := filepath.Join(docs, "differences", "plain.md")
	orphan := filepath.Join(docs, "differences", "windows", "gone.md")
	stray := filepath.Join(docs, "differences", "notes.md")
	if err := os.Remove(missing); err != nil {
		t.Fatal(err)
	}
	writeFile(t, stale, readFile(t, stale)+"extra\n")
	writeFile(t, orphan, pageMarker+"windows/gone.yaml -->\n")
	writeFile(t, stray, "by hand\n")

	problems := checkDocs(t, dir, docs, false)
	if len(problems) != 4 {
		t.Fatalf("problems: %q", problems)
	}
	for _, file := range []string{missing, stale, orphan, stray} {
		name := filepath.ToSlash(file)
		if !slices.ContainsFunc(problems, func(p string) bool {
			return strings.HasPrefix(p, name+" ") && strings.HasSuffix(p, regenerateDocs)
		}) {
			t.Errorf("no problem for %s: %q", name, problems)
		}
	}

	if p := checkDocs(t, dir, docs, true); len(p) != 1 || !strings.HasPrefix(p[0], filepath.ToSlash(stray)+" ") {
		t.Errorf("update: %q", p)
	}
	if _, err := os.Stat(orphan); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("orphan page survived: %v", err)
	}
	if got := readFile(t, stray); got != "by hand\n" {
		t.Errorf("stray file: %q", got)
	}
}

func TestDifferencesDocIndex(t *testing.T) {
	dir, docs := differencesDirs(t)
	checkDocs(t, dir, docs, true)
	docPath := filepath.Join(docs, differencesDoc)
	before := readFile(t, docPath)

	writeFile(t, filepath.Join(dir, "plain.yaml"), "differences:\n"+testEntry+strings.Replace(testEntry, "a/01", "b/01", 1))
	if p := checkDocs(t, dir, docs, false); len(p) != 1 || !strings.Contains(p[0], "plain.md is stale") {
		t.Errorf("new entry: %q", p)
	}
	checkDocs(t, dir, docs, true)
	if got := readFile(t, docPath); got != before {
		t.Errorf("a new entry changed the summary:\n%s", got)
	}

	writeFile(t, filepath.Join(dir, "new.yaml"), "")
	checkDocs(t, dir, docs, true)
	after := readFile(t, docPath)
	if got := strings.Replace(after, "- [new.yaml](differences/new.md)\n", "", 1); got != before || after == before {
		t.Errorf("a new file must add one line:\n%s", after)
	}

	conflict := strings.Replace(after, "- [new.yaml]", "<<<<<<< HEAD\n=======\n>>>>>>> main\n- [new.yaml]", 1)
	writeFile(t, docPath, conflict)
	if p := checkDocs(t, dir, docs, false); len(p) != 1 || !strings.Contains(p[0], differencesDoc) {
		t.Errorf("conflict: %q", p)
	}
	checkDocs(t, dir, docs, true)
	if got := readFile(t, docPath); got != after {
		t.Errorf("conflict markers not repaired:\n%s", got)
	}

	writeFile(t, docPath, "no markers\n")
	if p := checkDocs(t, dir, docs, true); len(p) != 1 || !strings.Contains(p[0], "lacks") {
		t.Errorf("missing markers: %q", p)
	}
}
