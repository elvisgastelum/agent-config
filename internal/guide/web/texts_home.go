package web

import "github.com/elvisgastelum/agent-config/internal/guide/book"

// homeTexts are the words of the home page.
type homeTexts struct {
	Name, Summary    string // in the navigation, the lists and the description
	Title, TitleRest string // Title has the accent
	Lead, Note       string
	Begin, GitHub    string
	Search           string
	FeaturesTitle    string
	Features         [6]titled // in the order of featurePages
	StepsTitle       string
	Steps            [4]titled
	Inside           string
	ToRead           string // after the link to the EPUB
}

// titled is a short heading with its text. A part in backticks is code.
type titled struct{ Title, Text string }

var homeTextsOf = map[book.Lang]homeTexts{
	book.English: {
		Name:      "Home",
		Summary:   "What agi does, how to start, and every item and command.",
		Title:     "Plan, build and ship",
		TitleRest: "with the coding agent you already use",
		Lead: "agi is a command-line tool that adds ready-made workflows to Claude Code, Codex, OpenCode and Pi. " +
			"One command adds a workflow, and one command takes it out again.",
		Note:          "agi is not a coding agent, and it needs no server or account of its own.",
		Begin:         "Get started",
		GitHub:        "View on GitHub",
		Search:        "Search the guide",
		FeaturesTitle: "What agi adds to your agent",
		Features: [6]titled{
			{"Plan before any code", "The agent asks you about the work first. It saves your decisions and the tickets as files in your repository."},
			{"Go on in a fresh session", "A new session takes the next ticket, finds what you decided, and builds it up to a pull request."},
			{"Save the main session for thinking", "Helper agents read the files and make the simple edits, on a cheaper model or with less effort. The main session keeps the decisions."},
			{"Build tickets in parallel", "Tickets that do not wait for each other or touch the same files are built at once, each in its own copy of the repository."},
			{"Hold the rules that matter", "In Claude Code, guards refuse a step that breaks a rule. The other agents get the same rules as text."},
			{"See what your team does", "Keep the progress of each ticket in your repository, in a plan repo of the team, or on a Kaneo board."},
		},
		StepsTitle: "How it works",
		Steps: [4]titled{
			{"Choose a workflow", "Run `agi` and pick one from the menu, or name it: `agi install planning`."},
			{"Look at the changes", "agi lists the files it will change and asks you. It writes them only after you agree, and keeps a backup of what it replaces."},
			{"Work with your agent", "Start a new session. Your agent reads the new files and follows the workflow."},
			{"Take it out when you want", "`agi uninstall planning` undoes the changes and restores what agi replaced."},
		},
		Inside: "What is in this guide",
		ToRead: "to read this guide on an e-reader.",
	},
	book.Spanish: {
		Name:      "Inicio",
		Summary:   "Qué hace agi, cómo empezar, y todos los elementos y comandos.",
		Title:     "Planea, construye y entrega",
		TitleRest: "con el agente de código que ya usas",
		Lead: "agi es una herramienta de línea de comandos que agrega flujos de trabajo ya preparados a Claude Code, Codex, OpenCode y Pi. " +
			"Un comando agrega un flujo de trabajo, y otro lo quita.",
		Note:          "agi no es un agente de código, y no necesita servidor ni cuenta propios.",
		Begin:         "Empezar",
		GitHub:        "Ver en GitHub",
		Search:        "Buscar en la guía",
		FeaturesTitle: "Lo que agi le agrega a tu agente",
		Features: [6]titled{
			{"Planea antes de escribir código", "El agente primero te pregunta sobre el trabajo. Guarda tus decisiones y los tickets como archivos en tu repositorio."},
			{"Continúa en una sesión nueva", "Una sesión nueva toma el siguiente ticket, encuentra lo que decidiste y lo construye hasta llegar a un pull request."},
			{"Reserva la sesión principal para pensar", "Los agentes auxiliares leen los archivos y hacen los cambios sencillos, con un modelo más barato o con menos esfuerzo. La sesión principal conserva las decisiones."},
			{"Construye tickets en paralelo", "Los tickets que no dependen entre sí ni tocan los mismos archivos se construyen a la vez, cada uno en su propia copia del repositorio."},
			{"Haz cumplir las reglas importantes", "En Claude Code, las protecciones rechazan un paso que rompe una regla. Los demás agentes reciben las mismas reglas como texto."},
			{"Mira qué hace tu equipo", "Guarda el avance de cada ticket en tu repositorio, en un repo de planes del equipo o en un tablero de Kaneo."},
		},
		StepsTitle: "Cómo funciona",
		Steps: [4]titled{
			{"Elige un flujo de trabajo", "Ejecuta `agi` y elige uno en el menú, o escribe su nombre: `agi install planning`."},
			{"Revisa los cambios", "agi muestra los archivos que va a cambiar y te pregunta. Los escribe solo cuando aceptas, y guarda un respaldo de lo que reemplaza."},
			{"Trabaja con tu agente", "Inicia una sesión nueva. Tu agente lee los archivos nuevos y sigue el flujo de trabajo."},
			{"Quítalo cuando quieras", "`agi uninstall planning` deshace los cambios y restaura lo que agi reemplazó."},
		},
		Inside: "Qué hay en esta guía",
		ToRead: "para leer esta guía en un lector de libros electrónicos.",
	},
}
