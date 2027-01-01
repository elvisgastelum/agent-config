package web

import "github.com/elvisgastelum/agent-config/internal/guide/book"

// searchTexts are the words of the search.
type searchTexts struct {
	Button string // opens the search

	script searchScript
}

// searchScript are the words of the search in guide.js. {n} stands for a number.
type searchScript struct {
	Close   string `json:"close"`
	Search  string `json:"search"`
	Loading string `json:"loading"`
	Failed  string `json:"failed"`
	In      string `json:"in"`
	None    string `json:"none"`
	One     string `json:"one"`
	Many    string `json:"many"`
	First   string `json:"first"`
}

var searchTextsOf = map[book.Lang]searchTexts{
	book.English: {
		Button: "Search",
		script: searchScript{
			Close:   "Close",
			Search:  "Search the guide",
			Loading: "Loading …",
			Failed:  "The search did not load. Type again to try once more.",
			In:      "in",
			None:    "No pages found",
			One:     "1 page found",
			Many:    "{n} pages found",
			First:   ", the first {n} shown",
		},
	},
	book.Spanish: {
		Button: "Buscar",
		script: searchScript{
			Close:   "Cerrar",
			Search:  "Buscar en la guía",
			Loading: "Cargando …",
			Failed:  "No se pudo cargar la búsqueda. Escribe otra vez para volver a intentarlo.",
			In:      "en",
			None:    "No se encontraron páginas",
			One:     "1 página encontrada",
			Many:    "{n} páginas encontradas",
			First:   "; se muestran las primeras {n}",
		},
	},
}
