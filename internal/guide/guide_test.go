package guide_test

import (
	"fmt"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/guide"
	"github.com/elvisgastelum/agent-config/internal/guide/workflows"
)

func TestText(t *testing.T) {
	text := guide.Text()
	lines := section(t, text, "Workflows")
	if got := count(lines, "- `"); got != 7 {
		t.Errorf("%d workflow lines, want 7", got)
	}
	for _, e := range workflows.Index() {
		line := fmt.Sprintf("- `%s`: %s (`%s`)\n", e.Page, e.Summary, e.Item)
		if count(lines, line) != 1 {
			t.Errorf("no line %q", line)
		}
	}
	t.Logf("%d bytes", len(text))
	if len(text) > 6144 {
		t.Errorf("%d bytes, over 6144", len(text))
	}
}
