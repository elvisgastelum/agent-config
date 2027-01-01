package plan

import (
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// TestTicketListInTheOrderTheyWereMade: the view has them by epic, and a readable id does not say which is older.
func TestTicketListInTheOrderTheyWereMade(t *testing.T) {
	items, _ := ticketList([]planstore.TicketProgress{
		{ID: "RAG-A0000", Status: "todo", Made: "3"},
		{ID: "RAG-M0000", Status: "todo", Made: "1"},
		{ID: "RAG-C0000", Status: "in_progress", Made: "4"},
		{ID: "RAG-B0000", Status: "todo", Made: "2"},
	}, false)
	got := ""
	for _, i := range items {
		got += i.Made
	}
	if got != "4123" {
		t.Errorf("the tickets come as %s, want 4123", got)
	}
}
