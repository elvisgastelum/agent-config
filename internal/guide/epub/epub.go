// Package epub writes the guide for people as an EPUB 3 file.
package epub

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"path"
	"regexp"
	"strings"
	"text/template"
	"time"
	"uuid"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

const (
	mimetype = "application/epub+zip"
	folder   = "EPUB/" // of everything but mimetype and META-INF
)

// covers has cover.<language>.png for each language. It is the picture of the SVG file beside it, as a browser with
// internet draws it at 1600 by 2560 pixels: e-readers want a PNG, and the SVG loads its font.
//
//go:embed cover.*.png
var covers embed.FS

// introductions has introduction.<language>.xhtml for each language: the text below the title, with links to pages as
// in Page.XHTML.
//
//go:embed introduction.*.xhtml
var introductions embed.FS

// words are those of the file itself in the language Lang.
type words struct {
	Lang                                   book.Lang
	Title, Introduction, Contents, Version string
	Outdated, Untranslated                 string // the notes on a page
}

var wordsOf = map[book.Lang]words{
	book.English: {Lang: book.English, Title: "The Agent Config Guide", Introduction: "Introduction", Contents: "Contents", Version: "Version"},
	book.Spanish: {
		Lang: book.Spanish, Title: "La guía de Agent Config", Introduction: "Introducción", Contents: "Contenido", Version: "Versión",
		Outdated:     "La página en inglés cambió después de esta traducción.",
		Untranslated: "Esta página todavía no está en español. Aquí está en inglés.",
	},
}

var mediaTypes = map[string]string{
	".xhtml": "application/xhtml+xml", ".svg": "image/svg+xml", ".png": "image/png", ".css": "text/css", ".ncx": "application/x-dtbncx+xml",
}

// Options is what the file says about itself.
type Options struct {
	Version string    // of agi, as the introduction shows it
	Date    time.Time // only its day in UTC counts
}

// entry is a file of the folder.
type entry struct {
	Name string
	Data []byte
}

// MediaType is the type of the file in the manifest.
func (e entry) MediaType() string { return mediaTypes[path.Ext(e.Name)] }

// point is a page in the table of contents.
type point struct {
	Title, File string
	Order       int // the playOrder, from 2: the introduction is 1
}

// group is the pages of one section in the table of contents.
type group struct {
	Number int // from 1
	Title  string
	Pages  []point
}

// Write writes the book to w as an EPUB in its language: the cover, an introduction, the contents and the pages. It
// leaves out drafts without text and all questions.
func Write(w io.Writer, b *book.Book, o Options) error {
	if strings.TrimSpace(o.Version) == "" || o.Date.IsZero() {
		return errors.New("the version and the date are required")
	}
	t := wordsOf[b.Lang]
	kept := &book.Book{Lang: b.Lang}
	for _, p := range b.Pages {
		if !p.Draft || strings.TrimSpace(p.XHTML) != "" {
			kept.Pages = append(kept.Pages, p)
		}
	}
	if len(kept.Pages) == 0 {
		return errors.New("the book has no page with text")
	}
	image, err := covers.ReadFile("cover." + string(b.Lang) + ".png")
	if err != nil {
		return err
	}
	introduction, err := introductions.ReadFile("introduction." + string(b.Lang) + ".xhtml")
	if err != nil {
		return err
	}
	date := o.Date.UTC().Format(time.DateOnly)

	var groups []group
	var content []entry // the pages and their diagrams
	var section book.Section
	for i, p := range kept.Pages {
		if p.Section != section {
			section = p.Section
			groups = append(groups, group{Number: len(groups) + 1, Title: section.Title(b.Lang)})
		}
		g := &groups[len(groups)-1]
		g.Pages = append(g.Pages, point{Title: p.Title, File: pageFile(p), Order: i + 2})
		page := map[string]any{
			"T": t, "Title": p.Title, "Section": section.Title(b.Lang), "Summary": p.Summary,
			"XHTML": codeLines(kept.RewriteLinks(p.XHTML, pageFile)),
		}
		switch {
		case p.Lang != b.Lang:
			page["Note"], page["Lang"] = t.Untranslated, p.Lang
		case p.Outdated:
			page["Note"] = t.Outdated
		}
		content = append(content, entry{pageFile(p), execute("page", page)})
		for _, f := range p.Files {
			content = append(content, entry{f.Name, f.Data})
		}
	}

	nav := entry{"nav.xhtml", execute("nav", map[string]any{"T": t, "Title": t.Contents, "Groups": groups})}
	style := entry{"style.css", []byte(styleSheet)}
	cover := entry{"cover.png", image}
	front := entry{"cover.xhtml", execute("cover", map[string]any{"T": t, "Title": t.Title, "Class": "cover"})}
	intro := entry{"introduction.xhtml", execute("introduction", map[string]any{
		"T": t, "Title": t.Introduction, "XHTML": kept.RewriteLinks(string(introduction), pageFile), "Version": o.Version, "Date": date,
	})}
	id := identifier(append([]entry{nav, style, cover, front, intro}, content...))
	ncx := entry{"toc.ncx", execute("ncx", map[string]any{"T": t, "ID": id, "Title": t.Title, "Groups": groups})}

	manifest := append([]entry{nav, ncx, style, cover, front, intro}, content...)
	spine := []string{front.Name, intro.Name, nav.Name}
	for _, g := range groups {
		for _, p := range g.Pages {
			spine = append(spine, p.File)
		}
	}
	opf := entry{"package.opf", execute("package", map[string]any{
		"T": t, "ID": id, "Title": t.Title, "Date": date, "Manifest": manifest, "Spine": spine,
	})}
	return writeZip(w, append([]entry{opf}, manifest...))
}

// pageFile is the name of the file of a page.
func pageFile(p book.Page) string { return string(p.Section) + "-" + p.Name + ".xhtml" }

// codeBlock matches a code block. goldmark escapes all text and puts no tag in one.
var codeBlock = regexp.MustCompile(`(?s)(<pre><code[^>]*>)(.*?)(</code></pre>)`)

// codeLines wraps each line of the code blocks, so that the style sheet can indent a line that wraps.
func codeLines(xhtml string) string {
	return codeBlock.ReplaceAllStringFunc(xhtml, func(block string) string {
		m := codeBlock.FindStringSubmatch(block)
		out := m[1]
		for line := range strings.SplitAfterSeq(m[2], "\n") {
			if line != "" {
				out += `<span class="line">` + line + `</span>`
			}
		}
		return out + m[3]
	})
}

// execute returns the text of the template of the name.
func execute(name string, data any) []byte {
	var out bytes.Buffer
	if err := templates.ExecuteTemplate(&out, name, data); err != nil {
		panic(err) // the templates and their data are fixed, so this cannot happen
	}
	return out.Bytes()
}

var templates = template.Must(template.New("").Funcs(template.FuncMap{"esc": escape}).Parse(templateTexts))

// identifier is a UUID of the content, so the same content, version and day give the same one.
func identifier(files []entry) string {
	h := sha256.New()
	for _, f := range files {
		fmt.Fprintf(h, "%s\n%d\n", f.Name, len(f.Data))
		h.Write(f.Data)
	}
	sum := h.Sum(nil)
	sum[6] = sum[6]&0x0f | 0x80 // version 8
	sum[8] = sum[8]&0x3f | 0x80 // the variant of RFC 9562
	return "urn:uuid:" + uuid.UUID(sum[:16]).String()
}

// writeZip writes mimetype, the container and the files of the folder. All entries have the same
// time, so that the same input gives the same bytes.
func writeZip(w io.Writer, files []entry) error {
	// 1980-01-01 in the date field of the zip header. The field Modified would add an extra field,
	// which mimetype must not have, and tools would show its time in the local time zone.
	const day = 1<<5 | 1
	z := zip.NewWriter(w)
	// CreateRaw writes no data descriptor: the plain text of mimetype stands at a fixed place.
	first, err := z.CreateRaw(&zip.FileHeader{
		Name: "mimetype", Method: zip.Store, ModifiedDate: day,
		CRC32:            crc32.ChecksumIEEE([]byte(mimetype)),
		CompressedSize64: uint64(len(mimetype)), UncompressedSize64: uint64(len(mimetype)),
	})
	if err != nil {
		return err
	}
	if _, err := io.WriteString(first, mimetype); err != nil {
		return err
	}
	all := []entry{{"META-INF/container.xml", []byte(container)}}
	for _, f := range files {
		all = append(all, entry{folder + f.Name, f.Data})
	}
	for _, f := range all {
		out, err := z.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Deflate, ModifiedDate: day})
		if err != nil {
			return err
		}
		if _, err := out.Write(f.Data); err != nil {
			return err
		}
	}
	return z.Close()
}
