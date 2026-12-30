// Package epub writes the guide for people as an EPUB 3 file.
package epub

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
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
	guideTitle = "The agi guide"
	mimetype   = "application/epub+zip"
	folder     = "EPUB/" // of everything but mimetype and META-INF
)

var mediaTypes = map[string]string{
	".xhtml": "application/xhtml+xml", ".svg": "image/svg+xml", ".css": "text/css", ".ncx": "application/x-dtbncx+xml",
}

// Options is what the file says about itself.
type Options struct {
	Version string    // of agi, as the title page shows it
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
	Order       int // the playOrder, from 1
}

// group is the pages of one section in the table of contents.
type group struct {
	Number int // from 1
	Title  string
	Pages  []point
}

// Write writes the book to w as an EPUB. It leaves out drafts without text and all questions.
func Write(w io.Writer, b *book.Book, o Options) error {
	if strings.TrimSpace(o.Version) == "" || o.Date.IsZero() {
		return errors.New("the version and the date are required")
	}
	kept := &book.Book{}
	for _, p := range b.Pages {
		if !p.Draft || strings.TrimSpace(p.XHTML) != "" {
			kept.Pages = append(kept.Pages, p)
		}
	}
	if len(kept.Pages) == 0 {
		return errors.New("the book has no page with text")
	}
	date := o.Date.UTC().Format(time.DateOnly)

	var groups []group
	var content []entry // the pages and their diagrams
	var section book.Section
	for i, p := range kept.Pages {
		if p.Section != section {
			section = p.Section
			groups = append(groups, group{Number: len(groups) + 1, Title: section.Title()})
		}
		g := &groups[len(groups)-1]
		g.Pages = append(g.Pages, point{Title: p.Title, File: pageFile(p), Order: i + 1})
		content = append(content, entry{pageFile(p), execute("page", map[string]string{
			"Title": p.Title, "Section": section.Title(), "Summary": p.Summary,
			"XHTML": codeLines(kept.RewriteLinks(p.XHTML, pageFile)),
		})})
		for _, f := range p.Files {
			content = append(content, entry{f.Name, f.Data})
		}
	}

	nav := entry{"nav.xhtml", execute("nav", groups)}
	style := entry{"style.css", []byte(styleSheet)}
	title := entry{"title.xhtml", execute("title", map[string]string{"Title": guideTitle, "Version": o.Version, "Date": date})}
	id := identifier(append([]entry{nav, style, title}, content...))
	ncx := entry{"toc.ncx", execute("ncx", map[string]any{"ID": id, "Title": guideTitle, "Groups": groups})}

	manifest := append([]entry{nav, ncx, style, title}, content...)
	spine := []string{title.Name, nav.Name}
	for _, g := range groups {
		for _, p := range g.Pages {
			spine = append(spine, p.File)
		}
	}
	opf := entry{"package.opf", execute("package", map[string]any{
		"ID": id, "Title": guideTitle, "Date": date, "Manifest": manifest, "Spine": spine,
	})}
	return writeZip(w, append([]entry{opf, nav, ncx, style, title}, content...))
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
