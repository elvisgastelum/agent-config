package epub

import (
	"encoding/xml"
	"strings"
)

// escape returns text as it stands in XML.
func escape(text string) string {
	var out strings.Builder
	_ = xml.EscapeText(&out, []byte(text)) // a Builder takes all writes
	return out.String()
}

const container = `<?xml version="1.0" encoding="UTF-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
<rootfiles>
<rootfile full-path="EPUB/package.opf" media-type="application/oebps-package+xml"/>
</rootfiles>
</container>
`

// templateTexts has the templates of the files. In each, .T are the words of the language, which head needs too:
// it takes a page.
const templateTexts = `{{define "head"}}<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" lang="{{.T.Lang}}" xml:lang="{{.T.Lang}}">
<head>
<title>{{esc .Title}}</title>
<link rel="stylesheet" type="text/css" href="style.css"/>
</head>
<body>
{{end}}

{{- define "foot"}}</body>
</html>
{{end}}

{{- define "title"}}{{template "head" .}}<section epub:type="titlepage">
<h1>{{esc .Title}}</h1>
<p>{{.T.Version}} {{esc .Version}}</p>
<p>{{esc .Date}}</p>
</section>
{{template "foot"}}{{end}}

{{- define "page"}}{{template "head" .}}<p class="section">{{esc .Section}}</p>
{{with .Note}}<p class="note">{{esc .}}</p>
{{end}}{{with .Lang}}<div lang="{{.}}" xml:lang="{{.}}">
{{end}}<h1>{{esc .Title}}</h1>
<p class="summary">{{esc .Summary}}</p>
{{.XHTML}}{{if .Lang}}</div>
{{end}}{{template "foot"}}{{end}}

{{- define "nav"}}{{template "head" .}}<h1>{{esc .Title}}</h1>
<nav epub:type="toc">
<ol>
{{range .Groups}}<li><span>{{esc .Title}}</span>
<ol>
{{range .Pages}}<li><a href="{{esc .File}}">{{esc .Title}}</a></li>
{{end}}</ol>
</li>
{{end}}</ol>
</nav>
{{template "foot"}}{{end}}

{{- define "ncx"}}<?xml version="1.0" encoding="UTF-8"?>
<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1" xml:lang="{{.T.Lang}}">
<head>
<meta name="dtb:uid" content="{{esc .ID}}"/>
<meta name="dtb:depth" content="2"/>
<meta name="dtb:totalPageCount" content="0"/>
<meta name="dtb:maxPageNumber" content="0"/>
</head>
<docTitle><text>{{esc .Title}}</text></docTitle>
<navMap>
{{range $g := .Groups}}{{with index $g.Pages 0}}<navPoint id="s{{$g.Number}}" playOrder="{{.Order}}">
<navLabel><text>{{esc $g.Title}}</text></navLabel>
<content src="{{esc .File}}"/>
{{end}}{{range $g.Pages}}<navPoint id="p{{.Order}}" playOrder="{{.Order}}">
<navLabel><text>{{esc .Title}}</text></navLabel>
<content src="{{esc .File}}"/>
</navPoint>
{{end}}</navPoint>
{{end}}</navMap>
</ncx>
{{end}}

{{- define "package"}}<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id" xml:lang="{{.T.Lang}}">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:identifier id="id">{{esc .ID}}</dc:identifier>
<dc:title>{{esc .Title}}</dc:title>
<dc:language>{{.T.Lang}}</dc:language>
<dc:date>{{esc .Date}}</dc:date>
<meta property="dcterms:modified">{{esc .Date}}T00:00:00Z</meta>
<meta name="cover" content="cover.png"/>
</metadata>
<manifest>
{{range .Manifest}}<item id="{{esc .Name}}" href="{{esc .Name}}" media-type="{{esc .MediaType}}"{{if eq .Name "nav.xhtml"}} properties="nav"{{else if eq .Name "cover.png"}} properties="cover-image"{{end}}/>
{{end}}</manifest>
<spine toc="toc.ncx">
{{range .Spine}}<itemref idref="{{esc .}}"/>
{{end}}</spine>
</package>
{{end}}`

// styleSheet suits a small screen and leaves the fonts and the sizes to the reader.
const styleSheet = `body { margin: 1em; line-height: 1.4; }
h1, h2, h3, h4, h5, h6 { line-height: 1.2; page-break-after: avoid; break-after: avoid; }
.section { font-size: 0.85em; margin-bottom: 0; }
.section + h1 { margin-top: 0; }
.summary { font-style: italic; }
.note { border-left: 0.2em solid; padding-left: 0.6em; }
nav ol { list-style: none; padding-left: 0; }
nav ol ol { padding-left: 1em; }
nav span { font-weight: bold; }
nav li { margin: 0.4em 0; }
code, pre { font-family: monospace, monospace; font-size: 0.9em; -webkit-hyphens: none; hyphens: none; } /* twice monospace: once, browsers make it smaller */
pre code { font-size: 1em; }
code { overflow-wrap: break-word; word-wrap: break-word; }
pre { white-space: pre-wrap; border-left: 0.2em solid; padding-left: 0.6em; }
.line { display: block; padding-left: 1.5em; text-indent: -1.5em; }
table { border-collapse: collapse; width: 100%; font-size: 0.85em; margin: 1em 0; }
th, td { border: 1px solid; padding: 0.3em 0.4em; text-align: left; vertical-align: top; overflow-wrap: break-word; word-wrap: break-word; }
th { min-width: 3em; }
td code { word-break: break-word; overflow-wrap: anywhere; } /* long code may break anywhere, words may not */
tr { page-break-inside: avoid; break-inside: avoid; }
img { max-width: 100%; background-color: #fff; color-scheme: light; } /* a diagram keeps a white ground on a dark page */
`
