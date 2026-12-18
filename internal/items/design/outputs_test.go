package design

import (
	"testing"

	"github.com/elvisgastelum/agent-config/internal/content"
)

func TestOutputs(t *testing.T) {
	outs := Outputs()
	if err := content.CheckOutputs("design", outs); err != nil {
		t.Fatal(err)
	}
	if len(outs) != 5 {
		t.Errorf("got %d outputs, want 5", len(outs))
	}
}
