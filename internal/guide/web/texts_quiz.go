package web

import "github.com/elvisgastelum/agent-config/internal/guide/book"

// quizTexts are the words of the questions on a page.
type quizTexts struct {
	Questions, Private, Check, Explained, Right, Wrong, Again string

	script quizScript
}

// quizScript are the words of the quiz in guide.js. {n} and {all} stand for numbers.
type quizScript struct {
	Right string `json:"right"`
	Wrong string `json:"wrong"`
	Again string `json:"again"`
	Score string `json:"score"`
}

var quizTextsOf = map[book.Lang]quizTexts{
	book.English: {
		Questions: "Check what you understood",
		Private:   "Your answers stay in this browser.",
		Check:     "Check",
		Explained: "All answers explained",
		Right:     "Right",
		Wrong:     "Wrong",
		Again:     "Start again",
		script: quizScript{
			Right: "Right.",
			Wrong: "Wrong.",
			Again: "Pick another answer to try again.",
			Score: "{n} of {all} right",
		},
	},
	book.Spanish: {
		Questions: "Comprueba lo que entendiste",
		Private:   "Tus respuestas se quedan en este navegador.",
		Check:     "Comprobar",
		Explained: "Explicación de cada respuesta",
		Right:     "Correcta",
		Wrong:     "Incorrecta",
		Again:     "Empezar de nuevo",
		script: quizScript{
			Right: "Correcta.",
			Wrong: "Incorrecta.",
			Again: "Elige otra respuesta para volver a intentarlo.",
			Score: "{n} de {all} correctas",
		},
	},
}
