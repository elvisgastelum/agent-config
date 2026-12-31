package book

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

const questionsSuffix = ".questions.yaml"

var (
	pageName  = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	fileWord  = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`) // a part of the name of a diagram
	yamlError = regexp.MustCompile(`^(?:yaml: )?line (\d+): (.*)$`)
)

// loader collects the pages and all faults.
type loader struct {
	fsys      fs.FS
	root      string // the folder of the sections in fsys
	lang      Lang
	english   *Book                // the book to translate, nil for the English one
	generated map[string]Generated // by section/name, until a page takes it
	pages     []Page
	errs      []error
}

func (l *loader) fault(file, format string, args ...any) {
	l.errs = append(l.errs, fmt.Errorf("%s: "+format, append([]any{file}, args...)...))
}

// New builds the English book of the pages folder and the generated Markdown. It returns the faults of
// all files together, and no book when there is one.
func New(pages fs.FS, generated ...Generated) (*Book, error) {
	l := &loader{fsys: pages, root: ".", lang: English}
	return l.book(generated)
}

// Translate builds the book in the language from its folder in translations and the Markdown generated
// in that language. A page that is not translated stays as it is in the English book.
func Translate(english *Book, lang Lang, translations fs.FS, generated ...Generated) (*Book, error) {
	l := &loader{fsys: translations, root: string(lang), lang: lang, english: english}
	return l.book(generated)
}

func (l *loader) book(generated []Generated) (*Book, error) {
	l.generated = map[string]Generated{}
	var keys []string
	for _, g := range generated {
		if key, ok := l.checkGenerated(g); ok {
			l.generated[key], keys = g, append(keys, key)
		}
	}
	entries, err := fs.ReadDir(l.fsys, l.root)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		s := Section(e.Name())
		if !e.IsDir() || s == Commands || !slices.Contains(Sections(), s) {
			l.fault(path.Join(l.root, e.Name()), "only the folders start, workflows, items and concepts belong here")
			continue
		}
		l.section(s)
	}
	if l.english != nil {
		l.untranslated()
	}
	for _, key := range keys {
		if g, ok := l.generated[key]; ok {
			l.generatedPage(g)
		}
	}
	l.checkNames()
	if err := errors.Join(l.errs...); err != nil {
		return nil, err
	}
	slices.SortFunc(l.pages, func(a, b Page) int {
		return cmp.Or(
			cmp.Compare(slices.Index(Sections(), a.Section), slices.Index(Sections(), b.Section)),
			cmp.Compare(cmp.Or(a.order, math.MaxInt), cmp.Or(b.order, math.MaxInt)),
			cmp.Compare(a.Name, b.Name))
	})
	return &Book{Lang: l.lang, Pages: l.pages, english: l.english}, nil
}

func (l *loader) generatedFile(g Generated) string {
	return path.Join(l.root, string(g.Section), g.Name+".md (generated)")
}

// checkGenerated returns the key of g, and false when g cannot be used.
func (l *loader) checkGenerated(g Generated) (string, bool) {
	file, key := l.generatedFile(g), string(g.Section)+"/"+g.Name
	before := len(l.errs)
	if !slices.Contains(Sections(), g.Section) {
		l.fault(file, "unknown section %q", g.Section)
	}
	for _, name := range append([]string{g.Name}, g.Aliases...) {
		if !pageName.MatchString(name) {
			l.fault(file, "the name %q must be lower case words joined by hyphens", name)
		}
	}
	if strings.TrimSpace(g.Title) == "" || strings.TrimSpace(g.Summary) == "" {
		l.fault(file, "the title or the summary is blank")
	}
	if _, ok := l.generated[key]; ok {
		l.fault(file, "the name is repeated: two Generated are for %s", key)
	}
	return key, len(l.errs) == before
}

// section reads the folder of the section.
func (l *loader) section(s Section) {
	dir := path.Join(l.root, string(s))
	entries, err := fs.ReadDir(l.fsys, dir)
	if err != nil {
		l.errs = append(l.errs, err)
		return
	}
	files := map[string]bool{}
	for _, e := range entries {
		files[e.Name()] = !e.IsDir()
	}
	diagrams := map[string][]string{} // by page name
	var names []string
	for _, e := range entries {
		file := e.Name()
		md, isMD := strings.CutSuffix(file, ".md")
		asked, isQuestions := strings.CutSuffix(file, questionsSuffix)
		drawn, isSVG := strings.CutSuffix(file, ".svg")
		page, label, labelled := strings.Cut(drawn, ".")
		switch {
		case e.IsDir():
		case isMD:
			if !pageName.MatchString(md) {
				l.fault(path.Join(dir, file), "the name must be lower case words joined by hyphens")
			}
			names = append(names, md)
			continue
		case isQuestions && files[asked+".md"]:
			continue
		case isSVG && files[page+".md"] && fileWord.MatchString(page) && (!labelled || fileWord.MatchString(label)):
			diagrams[page] = append(diagrams[page], file)
			continue
		}
		l.fault(path.Join(dir, file), "this is no page, and no questions file or diagram of a page")
	}
	for _, name := range names {
		l.page(s, name, files[name+questionsSuffix], diagrams[name])
	}
}

// page reads the page of the name, with what was generated for it.
func (l *loader) page(s Section, name string, asked bool, diagrams []string) {
	dir := path.Join(l.root, string(s))
	p := Page{Section: s, Name: name, Lang: l.lang, file: path.Join(dir, name+".md")}
	var body string
	var ok bool
	if l.english == nil {
		body, ok = l.frontMatter(&p)
	} else {
		english, found := l.english.page(s, name)
		if !found || english.source == "" {
			l.fault(p.file, "the English guide has no page of this name with text: remove this file")
			return
		}
		body, ok = l.translatedFrontMatter(&p, english)
		if ok && p.Outdated && p.Title == "" && strings.TrimSpace(body) == "" {
			return // it has only the mark, so untranslated takes the English page
		}
	}
	key := string(s) + "/" + name
	g, generated := l.generated[key]
	delete(l.generated, key)
	p.aliases, p.Outdated = g.Aliases, p.Outdated || g.Outdated

	switch {
	case ok && !p.Draft:
		if strings.TrimSpace(body) == "" {
			mark := "draft: true`"
			if l.english != nil {
				mark = "outdated: true` and nothing else"
			}
			l.fault(p.file, "the page has no text: write it, or add `%s", mark)
		}
		p.XHTML = l.render(&p, p.file, body)
	case p.Draft && generated:
		p.XHTML = "<p>" + html.EscapeString(g.Summary) + "</p>\n"
	}
	// After the page's own headings, so that those keep their ids.
	if generated {
		p.XHTML += l.render(&p, l.generatedFile(g), g.Markdown)
	}
	if !p.Draft {
		parts := []string{p.Title, p.Summary, strings.TrimSpace(body)}
		if asked {
			file := path.Join(dir, name+questionsSuffix)
			l.questions(&p, file)
			parts = append(parts, l.read(file))
		}
		for _, f := range diagrams {
			data := l.read(path.Join(dir, f))
			p.Files = append(p.Files, File{Name: f, Data: []byte(data)})
			parts = append(parts, f, data)
		}
		if l.english == nil {
			p.source = sourceOf(parts)
		}
	}
	l.pages = append(l.pages, p)
}

// sourceOf is a short name for the content of an English page. A translation names it, so a change of
// the English page shows.
func sourceOf(parts []string) string {
	h := sha256.New()
	for _, part := range parts {
		fmt.Fprintf(h, "%d\n%s\n", len(part), part)
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:12]
}

// untranslated adds the English page of each page that this language has no text for.
func (l *loader) untranslated() {
	have := map[string]bool{}
	for _, p := range l.pages {
		have[string(p.Section)+"/"+p.Name] = true
	}
	for _, p := range l.english.Pages {
		key := string(p.Section) + "/" + p.Name
		if _, generated := l.generated[key]; have[key] || p.source == "" && generated {
			continue
		}
		delete(l.generated, key)
		if p.source != "" {
			file := path.Join(l.root, key+".md")
			if _, err := fs.Stat(l.fsys, file); err != nil {
				p.fault = file + ": the page is not translated: write it, or add the file with `outdated: true` alone in its front matter"
			}
		}
		l.pages = append(l.pages, p)
	}
}

// generatedPage adds the page of g, which no file has.
func (l *loader) generatedPage(g Generated) {
	p := Page{
		Section: g.Section, Name: g.Name, Title: g.Title, Summary: g.Summary, Lang: l.lang, Draft: g.Section != Commands,
		file: l.generatedFile(g), order: g.Order, aliases: g.Aliases, Outdated: g.Outdated,
	}
	if l.english != nil {
		if english, ok := l.english.page(g.Section, g.Name); ok {
			p.order = english.order
		}
	}
	p.XHTML = l.render(&p, p.file, g.Markdown)
	l.pages = append(l.pages, p)
}

// read returns the text of the file with LF line ends.
func (l *loader) read(file string) string {
	data, err := fs.ReadFile(l.fsys, file)
	if err != nil {
		l.errs = append(l.errs, err)
	}
	return string(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))
}

// split returns the lines of the front matter of the file and the text below it. An empty line stands
// for each line above either, so that line numbers stay those of the file.
func (l *loader) split(file string) (front, body string, ok bool) {
	lines := strings.Split(l.read(file), "\n")
	end := slices.Index(lines[1:], "---") + 1
	if lines[0] != "---" || end == 0 {
		l.fault(file+":1", "the front matter must stand between two lines ---")
		return "", "", false
	}
	return "\n" + strings.Join(lines[1:end], "\n"), strings.Repeat("\n", end+1) + strings.Join(lines[end+1:], "\n"), true
}

// frontMatter reads the front matter of the English page into p and returns the text below it.
func (l *loader) frontMatter(p *Page) (body string, ok bool) {
	head, body, ok := l.split(p.file)
	if !ok {
		return "", false
	}
	var front struct {
		Title, Summary string
		Order          int
		Draft          bool
	}
	valid := l.decode(p.file, head, &front)
	p.order, p.Draft = front.Order, front.Draft
	l.titles(p, front.Title, front.Summary, valid)
	if valid && p.order < 1 {
		l.fault(p.file, "the order must be 1 or more")
	}
	return body, true
}

// translatedFrontMatter is frontMatter for a translation of the English page.
func (l *loader) translatedFrontMatter(p *Page, english Page) (body string, ok bool) {
	head, body, ok := l.split(p.file)
	if !ok {
		return "", false
	}
	var front struct {
		Title, Summary, Source string
		Outdated               bool
	}
	valid := l.decode(p.file, head, &front)
	p.order, p.Outdated = english.order, front.Outdated
	if front.Outdated && strings.TrimSpace(body) == "" {
		if valid && front.Title+front.Summary+front.Source != "" {
			l.fault(p.file, "a page without text takes only `outdated: true`")
		}
		return body, true
	}
	l.titles(p, front.Title, front.Summary, valid)
	switch current := front.Source == english.source; {
	case !valid:
	case !current && !front.Outdated:
		p.Outdated = true
		p.fault = fmt.Sprintf("%s: the English page is not the one this translates: bring the translation up to date and write `source: %s`, "+
			"or, when you cannot, add `outdated: true`", p.file, english.source)
	case current && front.Outdated:
		p.fault = p.file + ": the translation is up to date: remove `outdated: true`"
	}
	return body, true
}

// titles sets the title and the summary of p.
func (l *loader) titles(p *Page, title, summary string, valid bool) {
	p.Title, p.Summary = strings.TrimSpace(title), strings.TrimSpace(summary)
	if valid && p.Title == "" {
		l.fault(p.file, "the title is missing or blank")
	}
	if valid && p.Summary == "" {
		l.fault(p.file, "the summary is missing or blank")
	}
}

// decode reads the yaml of the file into out, which takes no other keys.
func (l *loader) decode(file, data string, out any) bool {
	dec := yaml.NewDecoder(strings.NewReader(data))
	dec.KnownFields(true)
	err := dec.Decode(out)
	if errors.Is(err, io.EOF) {
		return true
	}
	if err == nil {
		if errors.Is(dec.Decode(new(yaml.Node)), io.EOF) {
			return true
		}
		l.fault(file, "only one YAML document, remove the line ---")
		return false
	}
	faults := []string{err.Error()}
	var typeErr *yaml.TypeError
	if errors.As(err, &typeErr) {
		faults = typeErr.Errors
	}
	for _, f := range faults {
		at := file
		if m := yamlError.FindStringSubmatch(f); m != nil {
			line, _ := strconv.Atoi(m[1])
			at, f = fmt.Sprintf("%s:%d", file, line), m[2]
		}
		l.fault(at, "%s", f)
	}
	return false
}

// questions reads the questions file of p.
func (l *loader) questions(p *Page, file string) {
	if !l.decode(file, l.read(file), &p.Questions) {
		return
	}
	if len(p.Questions) == 0 {
		l.fault(file, "the file needs at least one question")
	}
	for i, q := range p.Questions {
		fault := func(what string) { l.fault(file, "question %d: %s", i+1, what) }
		if strings.TrimSpace(q.Question) == "" {
			fault("the question is blank")
		}
		if len(q.Answers) < 2 || len(q.Answers) > 4 {
			fault("it needs two to four answers")
		}
		correct := 0
		for _, a := range q.Answers {
			if strings.TrimSpace(a.Text) == "" || strings.TrimSpace(a.Explanation) == "" {
				fault("an answer has a blank text or explanation")
			}
			if a.Correct {
				correct++
			}
		}
		if correct != 1 {
			fault("exactly one answer must be correct")
		}
	}
}

// checkNames refuses a name that two pages have. The commands have their own names.
func (l *loader) checkNames() {
	others, commandPages := map[string]string{}, map[string]string{} // the file, by name
	for _, p := range l.pages {
		taken := others
		if p.Section == Commands {
			taken = commandPages
		}
		for _, name := range append([]string{p.Name}, p.aliases...) {
			if file, ok := taken[name]; ok {
				l.fault(p.file, "the name %q is also that of %s", name, file)
				continue
			}
			taken[name] = p.file
		}
	}
}
