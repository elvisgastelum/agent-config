package web

import (
	"slices"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// firstPages are the ways into the guide that the home page leads with.
var firstPages = []string{"why", "quick-start", "zero-to-hero", "choose"}

// home is what only the home page shows.
type home struct {
	First, Sections []link // the ways in, and the sections
}

// homeOf returns what the home page of the edition shows. to makes a link from that page to an entry.
func homeOf(ed edition, to func(entry) link) *home {
	h := &home{}
	for _, e := range ed.entries {
		switch {
		case !e.listed:
		case !e.isPage():
			if e.section != "" { // not the home page itself
				h.Sections = append(h.Sections, to(e))
			}
		case e.section == book.Start && slices.Contains(firstPages, e.page.Name):
			h.First = append(h.First, to(e))
		}
	}
	return h
}
