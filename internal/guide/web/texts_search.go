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
	None    string `json:"none"`
	One     string `json:"one"`
	Many    string `json:"many"`
	First   string `json:"first"`
	Hint    string `json:"hint"`
	Tip     string `json:"tip"`
}

var searchTextsOf = map[book.Lang]searchTexts{
	book.English: {
		Button: "Search",
		script: searchScript{
			Close:   "Close",
			Search:  "Search the guide",
			Loading: "Loading …",
			Failed:  "The search did not load. Type again to try once more.",
			None:    "No results found",
			One:     "1 result found",
			Many:    "{n} results found",
			First:   ", the first {n} shown",
			Hint:    "Find pages and their headings. Move with the arrow keys and open with Enter.",
			Tip:     "Check the spelling, or try fewer or other words.",
		},
	},
	book.Spanish: {
		Button: "Buscar",
		script: searchScript{
			Close:   "Cerrar",
			Search:  "Buscar en la guía",
			Loading: "Cargando …",
			Failed:  "No se pudo cargar la búsqueda. Escribe otra vez para volver a intentarlo.",
			None:    "No se encontraron resultados",
			One:     "1 resultado encontrado",
			Many:    "{n} resultados encontrados",
			First:   "; se muestran los primeros {n}",
			Hint:    "Encuentra páginas y sus apartados. Muévete con las flechas y abre con Enter.",
			Tip:     "Revisa la ortografía o prueba con menos palabras o con otras.",
		},
	},
}
