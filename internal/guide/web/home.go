package web

import "path"

// beginPage is where the main button of the home page leads.
const beginPage = "start/quick-start"

// featurePages are the pages of the features, in the order of their texts.
var featurePages = [6]string{
	"items/planning", "items/continue", "items/model-ladder",
	"workflows/parallel-waves", "concepts/guards", "items/track",
}

// home is what only the home page shows.
type home struct {
	Begin    *link  // nil when the page is not listed
	Features []link // without Href when the page is not listed
	Sections []link
}

// homeOf returns what the home page of the edition shows. to makes a link from that page to an entry.
func homeOf(ed edition, to func(entry) link) *home {
	h := &home{}
	pages := map[string]link{}
	for _, e := range ed.entries {
		switch {
		case !e.listed:
		case !e.isPage():
			if e.section != "" { // not the home page itself
				h.Sections = append(h.Sections, to(e))
			}
		default:
			pages[path.Join(string(e.section), e.page.Name)] = to(e)
		}
	}
	if begin, ok := pages[beginPage]; ok {
		h.Begin = &begin
	}
	for i, f := range ed.texts.Home.Features {
		h.Features = append(h.Features, link{Href: pages[featurePages[i]].Href, Title: f.Title, Summary: f.Text})
	}
	return h
}
