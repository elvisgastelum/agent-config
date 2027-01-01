package web

import "github.com/elvisgastelum/agent-config/internal/guide/book"

// installTexts are the words of the ways to install agi. It has none yet.
type installTexts struct {
	script installScript
}

// installScript are the words of the install commands in guide.js.
type installScript struct{}

var installTextsOf = map[book.Lang]installTexts{
	book.English: {},
	book.Spanish: {},
}
