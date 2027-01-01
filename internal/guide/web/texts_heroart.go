package web

import "github.com/elvisgastelum/agent-config/internal/guide/book"

// heroArtTexts are the words of the art of the hero. It has none yet.
type heroArtTexts struct{}

var heroArtTextsOf = map[book.Lang]heroArtTexts{
	book.English: {},
	book.Spanish: {},
}
