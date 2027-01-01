package web

import "github.com/elvisgastelum/agent-config/internal/guide/book"

// footerTexts are the words of the footer.
type footerTexts struct {
	Version string // before the version of agi
}

var footerTextsOf = map[book.Lang]footerTexts{
	book.English: {
		Version: "This guide is for agi",
	},
	book.Spanish: {
		Version: "Esta guía es para agi",
	},
}
