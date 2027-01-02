package web

import (
	"encoding/json"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// texts are the words of the site itself in one language. Each area of the site has its own in texts_<area>.go.
type texts struct {
	Site, Skip string
	EPUB       string                  // the link to the download, on the home page and in the footer
	Sections   map[book.Section]string // what each section is for

	Header  headerTexts
	Search  searchTexts
	Home    homeTexts
	HeroArt heroArtTexts
	Install installTexts
	Reading readingTexts
	Quiz    quizTexts
	Footer  footerTexts
}

// script are the words of guide.js, from all areas. encoding/json drops a key that two areas use,
// without an error, so the keys must differ between areas. A test checks it.
type script struct {
	searchScript
	copyScript
	quizScript
	headerScript
	installScript
}

// Script is the words of guide.js, as it reads them from the page.
func (t texts) Script() (string, error) {
	data, err := json.Marshal(script{t.Search.script, t.Reading.script, t.Quiz.script, t.Header.script, t.Install.script})
	return string(data), err
}

var textsOf = func() map[book.Lang]texts {
	all := map[book.Lang]texts{}
	for _, lang := range book.Langs() {
		t := siteTextsOf[lang]
		t.Header, t.Search, t.Home = headerTextsOf[lang], searchTextsOf[lang], homeTextsOf[lang]
		t.HeroArt, t.Install = heroArtTextsOf[lang], installTextsOf[lang]
		t.Reading, t.Quiz, t.Footer = readingTextsOf[lang], quizTextsOf[lang], footerTextsOf[lang]
		all[lang] = t
	}
	return all
}()

// siteTextsOf are the words that belong to no single area.
var siteTextsOf = map[book.Lang]texts{
	book.English: {
		Site: "agi guide",
		Skip: "Skip to the text",
		EPUB: "Download as EPUB",
		Sections: map[book.Section]string{
			book.Start:     "What agi is for, and your first steps with it.",
			book.Workflows: "Ways to work with coding agents. Each page says when the workflow fits and what you do.",
			book.Items:     "What agi can install. Each page says what the item adds, which settings it has and how to remove it.",
			book.Concepts:  "Ideas that many pages use, explained once.",
			book.Commands:  "Every command, with its arguments and what it changes.",
		},
	},
	book.Spanish: {
		Site: "Guía de agi",
		Skip: "Ir al texto",
		EPUB: "Descargar en EPUB",
		Sections: map[book.Section]string{
			book.Start:     "Para qué sirve agi y tus primeros pasos.",
			book.Workflows: "Formas de trabajar con agentes de código. Cada página dice cuándo conviene el flujo de trabajo y qué haces tú.",
			book.Items:     "Lo que agi puede instalar. Cada página dice qué agrega el elemento, qué opciones de configuración tiene y cómo quitarlo.",
			book.Concepts:  "Ideas que usan muchas páginas, explicadas una sola vez.",
			book.Commands:  "Todos los comandos, con sus argumentos y lo que cambia cada uno.",
		},
	},
}
