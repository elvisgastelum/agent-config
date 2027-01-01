package web

import (
	"html/template"
	"os"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// repoFile is a file of the repository, with the line ends of Unix.
func repoFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("../../../" + name)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

// The commands of the home page are those of the documents.
func TestInstallCommands(t *testing.T) {
	readme, docs := repoFile(t, "README.md"), repoFile(t, "docs/install.md")
	block := func(i int) string {
		c := installCommands[i]
		return "```" + c.language + "\n" + c.command + "\n```"
	}
	hasAll(t, map[string]string{"README.md": readme, "docs/install.md": docs}, map[string][]string{
		"README.md":       {block(0), block(1), "Homebrew: `" + installCommands[2].command + "`"},
		"docs/install.md": {block(3)},
	})
}

func TestInstallSection(t *testing.T) {
	site := build(t, books(t)["guide"]...)
	escaped := template.Must(template.New("").Parse(`{{.}}`))
	for name, lang := range map[string]book.Lang{"index.html": book.English, "es-MX/index.html": book.Spanish} {
		page := read(t, site, name)
		section := partOf(t, page, `<section class="install"`, "</section>")
		texts := installTextsOf[lang]
		rest := section
		want := []string{">" + texts.Title + "</h2>"}
		for _, way := range texts.Ways() {
			var command strings.Builder
			if err := escaped.Execute(&command, way.Command); err != nil {
				t.Fatal(err)
			}
			want = append(want, "<h3>"+way.Label+"</h3>", `<code class="language-`+way.Language+`">`+command.String()+"</code>")
		}
		for _, text := range want {
			var found bool
			if _, rest, found = strings.Cut(rest, text); !found {
				t.Fatalf("%s: no %q in its place in %q", name, text, section)
			}
		}
		if strings.Contains(page, `role="tab`) {
			t.Errorf("%s has the roles of tabs without JavaScript", name)
		}
	}
}
