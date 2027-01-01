package web

import "github.com/elvisgastelum/agent-config/internal/guide/book"

// footerTexts are the words of the footer.
type footerTexts struct {
	Version string // before the version of agi
	Links   string // the name of the list of links
	GitHub  string // the link to the code
}

var footerTextsOf = map[book.Lang]footerTexts{
	book.English: {
		Version: "This guide is for agi",
		Links:   "Site links",
		GitHub:  "Code on GitHub",
	},
	book.Spanish: {
		Version: "Esta guía es para agi",
		Links:   "Enlaces del sitio",
		GitHub:  "Código en GitHub",
	},
}
