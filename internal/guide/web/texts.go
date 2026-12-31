package web

import (
	"encoding/json"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// texts are the words of the site itself in one language.
type texts struct {
	Site, Skip, Contents, Search, Language string
	Dark, DarkTheme                        string

	Home, HomeSummary, HomeTitle, HomeLead, HomeText string
	Start, Inside                                    string
	EPUB, ToRead, Version                            string

	// The notes on a page. An English page needs none of the last three.
	Draft, DraftFacts, DraftEmpty, Untranslated, Outdated, ReadEnglish string

	Questions, Private, Check, Explained, Right, Wrong, Again string
	Turn, Previous, Next                                      string

	Sections map[book.Section]string // what each section is for

	script script
}

// script are the words of guide.js. {n} and {all} stand for numbers.
type script struct {
	Close     string `json:"close"`
	Search    string `json:"search"`
	Loading   string `json:"loading"`
	Failed    string `json:"failed"`
	In        string `json:"in"`
	None      string `json:"none"`
	One       string `json:"one"`
	Many      string `json:"many"`
	First     string `json:"first"`
	Copy      string `json:"copy"`
	Copied    string `json:"copied"`
	NotCopied string `json:"notCopied"`
	Right     string `json:"right"`
	Wrong     string `json:"wrong"`
	Again     string `json:"again"`
	Score     string `json:"score"`
}

// Script is the words of guide.js, as it reads them from the page.
func (t texts) Script() (string, error) {
	data, err := json.Marshal(t.script)
	return string(data), err
}

var textsOf = map[book.Lang]texts{
	book.English: {
		Site: "agi guide", Skip: "Skip to the text", Contents: "Contents", Search: "Search", Language: "This page in another language",
		Dark: "Dark", DarkTheme: "Dark theme",
		Home: "Home", HomeSummary: "What agi does, how to start, and every item and command.", HomeTitle: "The guide to agi",
		HomeLead: "agi is a command-line tool that gives your coding agents ready-made ways of working. It sets up Claude Code, OpenCode, Codex and Pi.",
		HomeText: "You choose an item, such as one that plans the work before any code is written. agi writes the files your agent needs for it. " +
			"You can see every change before it is made, and you can take the item out again.",
		Start: "Where to start", Inside: "What is in this guide",
		EPUB: "Download as EPUB", ToRead: "to read this guide on an e-reader.", Version: "This guide is for agi",
		Draft: "This page is still being written.", DraftFacts: "For now it shows the facts that agi knows.", DraftEmpty: "It has no text yet.",
		Questions: "Check what you understood", Private: "Your answers stay in this browser.", Check: "Check", Explained: "All answers explained",
		Right: "Right", Wrong: "Wrong", Again: "Start again",
		Turn: "Previous and next page", Previous: "Previous", Next: "Next",
		Sections: map[book.Section]string{
			book.Start:     "What agi is for, and your first steps with it.",
			book.Workflows: "Ways to work with coding agents. Each page says when the workflow fits and what you do.",
			book.Items:     "What agi can install. Each page says what the item adds, which settings it has and how to remove it.",
			book.Concepts:  "Ideas that many pages use, explained once.",
			book.Commands:  "Every command, with its arguments and what it changes.",
		},
		script: script{
			Close: "Close", Search: "Search the guide", Loading: "Loading …",
			Failed: "The search did not load. Type again to try once more.",
			In:     "in", None: "No pages found", One: "1 page found", Many: "{n} pages found", First: ", the first {n} shown",
			Copy: "Copy", Copied: "Copied", NotCopied: "Not copied",
			Right: "Right.", Wrong: "Wrong.", Again: "Pick another answer to try again.", Score: "{n} of {all} right",
		},
	},
	book.Spanish: {
		Site: "Guía de agi", Skip: "Ir al texto", Contents: "Contenido", Search: "Buscar", Language: "Esta página en otro idioma",
		Dark: "Oscuro", DarkTheme: "Tema oscuro",
		Home: "Inicio", HomeSummary: "Qué hace agi, cómo empezar, y todos los elementos y comandos.", HomeTitle: "La guía de agi",
		HomeLead: "agi es una herramienta de línea de comandos que les da a tus agentes de código formas de trabajo ya preparadas. Configura Claude Code, OpenCode, Codex y Pi.",
		HomeText: "Tú eliges un elemento, por ejemplo uno que planea el trabajo antes de escribir código. agi escribe los archivos que tu agente necesita para usarlo. " +
			"Puedes ver cada cambio antes de que se haga, y puedes quitar el elemento cuando quieras.",
		Start: "Por dónde empezar", Inside: "Qué hay en esta guía",
		EPUB: "Descargar en EPUB", ToRead: "para leer esta guía en un lector de libros electrónicos.", Version: "Esta guía es para agi",
		Draft: "Esta página todavía se está escribiendo.", DraftFacts: "Por ahora muestra los datos que agi conoce.", DraftEmpty: "Todavía no tiene texto.",
		Untranslated: "Esta página todavía no está en español. Aquí está en inglés.",
		Outdated:     "La página en inglés cambió después de esta traducción.", ReadEnglish: "Leer la página en inglés",
		Questions: "Comprueba lo que entendiste", Private: "Tus respuestas se quedan en este navegador.", Check: "Comprobar", Explained: "Explicación de cada respuesta",
		Right: "Correcta", Wrong: "Incorrecta", Again: "Empezar de nuevo",
		Turn: "Página anterior y siguiente", Previous: "Anterior", Next: "Siguiente",
		Sections: map[book.Section]string{
			book.Start:     "Para qué sirve agi y tus primeros pasos.",
			book.Workflows: "Formas de trabajar con agentes de código. Cada página dice cuándo conviene el flujo de trabajo y qué haces tú.",
			book.Items:     "Lo que agi puede instalar. Cada página dice qué agrega el elemento, qué opciones de configuración tiene y cómo quitarlo.",
			book.Concepts:  "Ideas que usan muchas páginas, explicadas una sola vez.",
			book.Commands:  "Todos los comandos, con sus argumentos y lo que cambia cada uno.",
		},
		script: script{
			Close: "Cerrar", Search: "Buscar en la guía", Loading: "Cargando …",
			Failed: "No se pudo cargar la búsqueda. Escribe otra vez para volver a intentarlo.",
			In:     "en", None: "No se encontraron páginas", One: "1 página encontrada", Many: "{n} páginas encontradas", First: "; se muestran las primeras {n}",
			Copy: "Copiar", Copied: "Copiado", NotCopied: "No se copió",
			Right: "Correcta.", Wrong: "Incorrecta.", Again: "Elige otra respuesta para volver a intentarlo.", Score: "{n} de {all} correctas",
		},
	},
}
