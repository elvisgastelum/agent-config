package web

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

func TestQuestions(t *testing.T) {
	b := testBook(t)
	p, _ := b.Find(book.Workflows, "idea-to-tickets")
	page := read(t, build(t, b), "workflows/idea-to-tickets.html")
	forms := regexp.MustCompile(`(?s)<form data-key="[^"]+".*?</form>`).FindAllString(page, -1)
	if len(forms) != len(p.Questions) || len(forms) == 0 {
		t.Fatalf("%d forms for %d questions", len(forms), len(p.Questions))
	}
	for i, form := range forms {
		n := len(p.Questions[i].Answers)
		_, details, _ := strings.Cut(form, "<details>")
		if strings.Count(form, "<fieldset>") != 1 || strings.Count(form, `type="radio"`) != n ||
			strings.Count(form, "data-correct") != 1 || strings.Count(details, `class="why"`) != n {
			t.Errorf("question %d: %s", i+1, form)
		}
	}
	key := regexp.MustCompile(`data-key="[^"]+"`)
	if first, again := key.FindAllString(page, -1), key.FindAllString(read(t, build(t, testBook(t)), "workflows/idea-to-tickets.html"), -1); !slices.Equal(first, again) {
		t.Errorf("the keys changed from %v to %v", first, again)
	}
	// A saved answer is a number, so it must not outlive a change of what it counts.
	keyOf := func(change func(q *book.Question)) string {
		q := book.Question{Question: "q", Answers: []book.Answer{{Text: "a", Correct: true, Explanation: "e"}, {Text: "b", Explanation: "f"}}}
		change(&q)
		return newView(version, []edition{{Edition: Edition{Book: &book.Book{}}, entries: []entry{{page: book.Page{Questions: []book.Question{q}}}}}}, 0, 0).Questions[0].Key
	}
	before := keyOf(func(*book.Question) {})
	for name, change := range map[string]func(q *book.Question){
		"question":    func(q *book.Question) { q.Question = "r" },
		"answer":      func(q *book.Question) { q.Answers[1].Text = "c" },
		"explanation": func(q *book.Question) { q.Answers[1].Explanation = "g" },
		"places":      func(q *book.Question) { slices.Reverse(q.Answers) },
	} {
		if keyOf(change) == before {
			t.Errorf("%s: the key stays the same", name)
		}
	}
}

// A page in English on the Spanish site has no questions.
func TestQuizLanguages(t *testing.T) {
	pages := pagesOf(t, bilingual(t))
	hasAll(t, pages, map[string][]string{"workflows/idea-to-tickets.html": {`class="quiz"`}})
	hasNone(t, pages, map[string]string{"es-MX/workflows/idea-to-tickets.html": `class="quiz"`})
}
