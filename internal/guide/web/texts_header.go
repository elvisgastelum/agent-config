package web

import "github.com/elvisgastelum/agent-config/internal/guide/book"

// headerTexts are the words of the header.
type headerTexts struct {
	Contents, Language, Dark, DarkTheme string

	script headerScript
}

// headerScript are the words of the header in guide.js.
type headerScript struct{}

var headerTextsOf = map[book.Lang]headerTexts{
	book.English: {
		Contents:  "Contents",
		Language:  "This page in another language",
		Dark:      "Dark",
		DarkTheme: "Dark theme",
	},
	book.Spanish: {
		Contents:  "Contenido",
		Language:  "Esta página en otro idioma",
		Dark:      "Oscuro",
		DarkTheme: "Tema oscuro",
	},
}
