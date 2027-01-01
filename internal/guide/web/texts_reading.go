package web

import "github.com/elvisgastelum/agent-config/internal/guide/book"

// readingTexts are the words of a page of the book or of a section.
type readingTexts struct {
	// The notes on a page. An English page needs none of the last three.
	Draft, DraftFacts, DraftEmpty, Untranslated, Outdated, ReadEnglish string

	Turn, Previous, Next string

	// Contents is the title of the list of headings. Table and Code name the boxes that scroll sideways.
	Contents, Table, Code string

	script copyScript
}

// copyScript are the words of the copy buttons in guide.js.
type copyScript struct {
	Copy      string `json:"copy"`
	Copied    string `json:"copied"`
	NotCopied string `json:"notCopied"`
}

var readingTextsOf = map[book.Lang]readingTexts{
	book.English: {
		Draft:      "This page is still being written.",
		DraftFacts: "For now it shows the facts that agi knows.",
		DraftEmpty: "It has no text yet.",
		Turn:       "Previous and next page",
		Previous:   "Previous",
		Next:       "Next",
		Contents:   "On this page",
		Table:      "Table",
		Code:       "Code",
		script: copyScript{
			Copy:      "Copy",
			Copied:    "Copied",
			NotCopied: "Not copied",
		},
	},
	book.Spanish: {
		Draft:        "Esta página todavía se está escribiendo.",
		DraftFacts:   "Por ahora muestra los datos que agi conoce.",
		DraftEmpty:   "Todavía no tiene texto.",
		Untranslated: "Esta página todavía no está en español. Aquí está en inglés.",
		Outdated:     "La página en inglés cambió después de esta traducción.",
		ReadEnglish:  "Leer la página en inglés",
		Turn:         "Página anterior y siguiente",
		Previous:     "Anterior",
		Next:         "Siguiente",
		Contents:     "En esta página",
		Table:        "Tabla",
		Code:         "Código",
		script: copyScript{
			Copy:      "Copiar",
			Copied:    "Copiado",
			NotCopied: "No se copió",
		},
	},
}
