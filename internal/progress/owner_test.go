package progress

import (
	"reflect"
	"testing"
)

func TestKaneoOwner(t *testing.T) {
	tests := []struct {
		name, in, owner, display string
	}{
		{"name", "Ada", "Ada", "Ada"},
		{"trimmed", "  Ada Lovelace \n", "Ada Lovelace", "Ada Lovelace"},
		{"empty", "", "", "-"},
		{"blank", "   ", "", "-"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := KaneoOwner(tt.in)
			if got.Owner != tt.owner || got.Source != SourceKaneo || got.Display() != tt.display {
				t.Fatalf("KaneoOwner(%q) = %+v display %q, want owner %q display %q", tt.in, got, got.Display(), tt.owner, tt.display)
			}
		})
	}
}

func TestGitOwner(t *testing.T) {
	tests := []struct {
		name    string
		prs     []PR
		owner   string
		display string
	}{
		{"single", []PR{{Number: 1, State: "OPEN", Author: "ada"}}, "ada", "ada"},
		{"open beats merged with higher number", []PR{
			{Number: 9, State: "MERGED", Author: "bob"},
			{Number: 3, State: "OPEN", Author: "ada"},
		}, "ada", "ada"},
		{"merged beats closed", []PR{
			{Number: 9, State: "CLOSED", Author: "bob"},
			{Number: 3, State: "MERGED", Author: "ada"},
		}, "ada", "ada"},
		{"several open highest number", []PR{
			{Number: 3, State: "OPEN", Author: "a"},
			{Number: 7, State: "OPEN", Author: "b"},
			{Number: 5, State: "OPEN", Author: "c"},
		}, "b", "b"},
		{"lowercase state", []PR{
			{Number: 9, State: "closed", Author: "bob"},
			{Number: 2, State: "open", Author: "ada"},
		}, "ada", "ada"},
		{"empty slice", nil, "", "-"},
		{"empty author", []PR{{Number: 1, State: "OPEN", Author: "  "}}, "", "-"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := GitOwner(tt.prs)
			if got.Owner != tt.owner || got.Source != SourceGit || got.Display() != tt.display {
				t.Fatalf("GitOwner = %+v display %q, want owner %q display %q", got, got.Display(), tt.owner, tt.display)
			}
			rev := make([]PR, len(tt.prs))
			for i, p := range tt.prs {
				rev[len(tt.prs)-1-i] = p
			}
			if again := GitOwner(rev); again != got {
				t.Fatalf("GitOwner reversed = %+v, want %+v", again, got)
			}
		})
	}
}

func TestOwnerPR(t *testing.T) {
	if _, ok := OwnerPR(nil); ok {
		t.Fatal("OwnerPR(nil) ok = true, want false")
	}
	if _, ok := OwnerPR([]PR{}); ok {
		t.Fatal("OwnerPR(empty) ok = true, want false")
	}
	prs := []PR{
		{Number: 1, State: "CLOSED", Author: "a"},
		{Number: 2, State: "MERGED", Author: "b"},
		{Number: 3, State: "OPEN", Author: "c"},
	}
	want := append([]PR(nil), prs...)
	got, ok := OwnerPR(prs)
	if !ok || got.Number != 3 {
		t.Fatalf("OwnerPR = %+v, %v, want PR 3", got, ok)
	}
	if !reflect.DeepEqual(prs, want) {
		t.Fatalf("OwnerPR changed its input: %+v, want %+v", prs, want)
	}
}

func TestLocalOwner(t *testing.T) {
	got := LocalOwner()
	if got.Source != SourceLocal || got.Owner != "" || got.Display() != "-" {
		t.Fatalf("LocalOwner() = %+v display %q", got, got.Display())
	}
}

func TestDisplayTrimsBlankOwner(t *testing.T) {
	if got := (TicketOwner{Owner: " \t ", Source: SourceGit}).Display(); got != NoOwner {
		t.Fatalf("Display = %q, want %q", got, NoOwner)
	}
}
