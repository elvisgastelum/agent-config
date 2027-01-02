package web

import (
	"bytes"
	"embed"
	"html/template"
	"io/fs"
	"strings"
)

// assets are the files of the site that no book has, one file for each area:
//
//	assets/templates  the HTML of each area; page.html is the shell that calls the others by file name
//	assets/css        the parts of guide.css, named NN-area.css
//	assets/js         the parts of guide.js, named NN-area.js
//	assets/static     files the site has as they are
//
// The number in front of a name sets the order of the parts, and a new file is picked up by itself.
// An empty file is a stub for an area that has nothing yet, and adds nothing. The top-level names of
// a part of a script are visible in all parts and in theme.js, so a part keeps its names in a block.
//
//go:embed assets
var assets embed.FS

var pageTemplate = template.Must(template.New("page.html").
	Funcs(template.FuncMap{"parts": parts, "plain": plain}).
	ParseFS(assets, "assets/templates/*.html"))

// joined returns the files of dir in the order of their names, with an empty line between them.
// Each file ends with a newline. An empty file adds nothing.
func joined(files fs.FS, dir string) ([]byte, error) {
	entries, err := fs.ReadDir(files, dir)
	if err != nil {
		return nil, err
	}
	var all [][]byte
	for _, e := range entries {
		data, err := fs.ReadFile(files, dir+"/"+e.Name())
		if err != nil {
			return nil, err
		}
		if len(data) > 0 {
			all = append(all, data)
		}
	}
	return bytes.Join(all, []byte("\n")), nil
}

// sharedFiles adds the files that the pages of all languages share.
func sharedFiles(add func(name string, data []byte, err error)) {
	css, err := joined(assets, "assets/css")
	add("guide.css", css, err)
	js, err := joined(assets, "assets/js")
	add("guide.js", js, err)
	err = fs.WalkDir(assets, "assets/static", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := assets.ReadFile(name)
		add(strings.TrimPrefix(name, "assets/static/"), data, err)
		return nil
	})
	if err != nil {
		add("assets/static", nil, err)
	}
}
