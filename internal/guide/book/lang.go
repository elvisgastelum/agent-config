package book

// Lang is a language of the guide, as a BCP 47 tag.
type Lang string

// The languages of the guide.
const (
	English Lang = "en-US" // the pages folder
	Spanish Lang = "es-MX"
)

// Langs returns the languages, English first, a fresh copy.
func Langs() []Lang { return []Lang{English, Spanish} }

// Name is the name of the language in that language.
func (l Lang) Name() string {
	return map[Lang]string{English: "English", Spanish: "Español"}[l]
}

var sectionTitles = map[Lang]map[Section]string{
	English: {Start: "Start here", Workflows: "Workflows", Items: "Items", Concepts: "Concepts", Commands: "Commands"},
	Spanish: {Start: "Empieza aquí", Workflows: "Flujos de trabajo", Items: "Elementos", Concepts: "Conceptos", Commands: "Comandos"},
}

// Title is the heading of the section in the language.
func (s Section) Title(l Lang) string { return sectionTitles[l][s] }
