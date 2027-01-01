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
	Text     string         `json:"text"` // before the first heading with an id
}

// indexHeading is a heading with an id. Body is the text after it, up to the next one of any level.
type indexHeading struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Body string `json:"body"`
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

// textOf returns the headings of xhtml that have an id, each with the text under it, and the text before the
// first of them. A heading without an id is part of the text around it. Spaces are collapsed.
func textOf(xhtml string) ([]indexHeading, string, error) {
	headings := []indexHeading{}
	inHeading := false
	var intro string
	var text strings.Builder // of the open heading, or of the body or intro
	// take empties text and returns it with its spaces collapsed.
	take := func() string {
		out := strings.Join(strings.Fields(text.String()), " ")
		text.Reset()
		return out
	}
	// closeBody gives the text so far to the last heading, or to the intro.
	closeBody := func() {
		if n := len(headings); n > 0 {
			headings[n-1].Body = take()
		} else {
			intro = take()
		}
	}
	d := xml.NewDecoder(strings.NewReader("<div>" + xhtml + "</div>"))
	for {
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			closeBody()
			return headings, intro, nil
		}
		if err != nil {
			return nil, "", err
		}
		switch t := token.(type) {
		case xml.StartElement:
			for _, a := range t.Attr {
				if isHeading(t.Name) && a.Name.Local == "id" {
					closeBody()
					headings = append(headings, indexHeading{ID: a.Value})
					inHeading = true
				}
			}
		case xml.EndElement:
			if inHeading && isHeading(t.Name) {
				headings[len(headings)-1].Text = take()
				inHeading = false
			}
		case xml.CharData:
			text.Write(t)
		}
	}
}

func isHeading(name xml.Name) bool {
	return len(name.Local) == 2 && name.Local[0] == 'h' && name.Local[1] >= '1' && name.Local[1] <= '6'
}
