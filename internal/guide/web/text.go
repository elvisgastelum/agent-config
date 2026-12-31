package web

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// part is a piece of a plain text. A piece between backticks is code.
type part struct {
	Text string
	Code bool
}

// parts splits text at its backticks. A last backtick without a partner stays as it is.
func parts(text string) []part {
	pieces := strings.Split(text, "`")
	if n := len(pieces); n%2 == 0 {
		pieces = append(pieces[:n-2], pieces[n-2]+"`"+pieces[n-1])
	}
	var out []part
	for i, p := range pieces {
		if p != "" {
			out = append(out, part{Text: p, Code: i%2 == 1})
		}
	}
	return out
}

// plain is text without the backticks around code.
func plain(text string) string {
	var out strings.Builder
	for _, p := range parts(text) {
		out.WriteString(p.Text)
	}
	return out.String()
}

// indexPage is what the search knows of a page. Its texts are plain text.
type indexPage struct {
	Path     string         `json:"path"`
	Section  string         `json:"section"`
	Title    string         `json:"title"`
	Summary  string         `json:"summary"`
	Headings []indexHeading `json:"headings"`
	Text     string         `json:"text"`
}

type indexHeading struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// searchIndex returns the JSON file the search of the edition reads. Its paths start at the folder of the edition.
func searchIndex(ed edition) ([]byte, error) {
	pages := []indexPage{}
	for _, e := range ed.entries {
		if !e.isPage() || !e.listed {
			continue
		}
		headings, text, err := textOf(e.page.XHTML)
		if err != nil {
			return nil, errors.New(e.path + ": " + err.Error())
		}
		pages = append(pages, indexPage{
			Path: strings.TrimPrefix(e.path, ed.folder), Section: e.section.Title(ed.Book.Lang), Title: plain(e.Title), Summary: plain(e.Summary), Headings: headings, Text: text,
		})
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false) // a file of its own, not part of a page
	err := enc.Encode(pages)
	return out.Bytes(), err
}

// textOf returns the headings of xhtml and the text between them.
func textOf(xhtml string) ([]indexHeading, string, error) {
	headings := []indexHeading{}
	var heading *indexHeading // the open one
	var text strings.Builder
	d := xml.NewDecoder(strings.NewReader("<div>" + xhtml + "</div>"))
	for {
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			return headings, strings.Join(strings.Fields(text.String()), " "), nil
		}
		if err != nil {
			return nil, "", err
		}
		switch t := token.(type) {
		case xml.StartElement:
			for _, a := range t.Attr {
				if isHeading(t.Name) && a.Name.Local == "id" {
					headings = append(headings, indexHeading{ID: a.Value})
					heading = &headings[len(headings)-1]
				}
			}
		case xml.EndElement:
			if isHeading(t.Name) {
				heading = nil
			}
		case xml.CharData:
			if heading != nil {
				heading.Text += string(t)
			} else {
				text.Write(t)
			}
		}
	}
}

func isHeading(name xml.Name) bool {
	return len(name.Local) == 2 && name.Local[0] == 'h' && name.Local[1] >= '1' && name.Local[1] <= '6'
}
