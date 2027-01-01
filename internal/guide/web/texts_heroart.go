package web

import "github.com/elvisgastelum/agent-config/internal/guide/book"

// heroArtTexts are the words of the art of the hero: the label of each of its three steps.
type heroArtTexts struct{ Wave1, Wave2, Ship string }

var heroArtTextsOf = map[book.Lang]heroArtTexts{
	book.English: {Wave1: "wave 1", Wave2: "wave 2", Ship: "ship"},
	book.Spanish: {Wave1: "ola 1", Wave2: "ola 2", Ship: "entrega"},
}
