package web

import "github.com/elvisgastelum/agent-config/internal/guide/book"

// homeTexts are the words of the home page.
type homeTexts struct {
	Name, Summary     string // in the navigation, the lists and the description
	Title, Lead, Text string
	Start, Inside     string
	ToRead            string // after the link to the EPUB
}

var homeTextsOf = map[book.Lang]homeTexts{
	book.English: {
		Name:    "Home",
		Summary: "What agi does, how to start, and every item and command.",
		Title:   "The guide to agi",
		Lead:    "agi is a command-line tool that gives your coding agents ready-made ways of working. It sets up Claude Code, OpenCode, Codex and Pi.",
		Text: "You choose an item, such as one that plans the work before any code is written. agi writes the files your agent needs for it. " +
			"You can see every change before it is made, and you can take the item out again.",
		Start:  "Where to start",
		Inside: "What is in this guide",
		ToRead: "to read this guide on an e-reader.",
	},
	book.Spanish: {
		Name:    "Inicio",
		Summary: "Qué hace agi, cómo empezar, y todos los elementos y comandos.",
		Title:   "La guía de agi",
		Lead:    "agi es una herramienta de línea de comandos que les da a tus agentes de código formas de trabajo ya preparadas. Configura Claude Code, OpenCode, Codex y Pi.",
		Text: "Tú eliges un elemento, por ejemplo uno que planea el trabajo antes de escribir código. agi escribe los archivos que tu agente necesita para usarlo. " +
			"Puedes ver cada cambio antes de que se haga, y puedes quitar el elemento cuando quieras.",
		Start:  "Por dónde empezar",
		Inside: "Qué hay en esta guía",
		ToRead: "para leer esta guía en un lector de libros electrónicos.",
	},
}
