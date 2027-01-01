package tsrename

import (
	"slices"
	"testing"
)

func TestArgs(t *testing.T) {
	in := []string{"install", "figma-source-of-truth", "--figma-file", "x", "--yes"}
	want := []string{"install", "design-source-of-truth", "--design-file", "x", "--yes"}
	if got := Args(in); !slices.Equal(got, want) {
		t.Errorf("Args = %v, want %v", got, want)
	}
	if in[1] != "figma-source-of-truth" {
		t.Error("Args mutated its input")
	}
}

func TestArgsDropsTheRemovedOption(t *testing.T) {
	in := []string{"install", "--review", "review-risk=deep", "--min-lines", "200"}
	if got, want := Args(in), []string{"install", "--min-lines", "200"}; !slices.Equal(got, want) {
		t.Errorf("Args = %v, want %v", got, want)
	}
	// Only the recorded pair goes: any other use reaches agi, which refuses it.
	for _, in := range [][]string{{"--review"}, {"--review", "review-risk=fast"}, {"delegate", "review"}} {
		if got := Args(in); !slices.Equal(got, in) {
			t.Errorf("Args(%v) = %v, want it unchanged", in, got)
		}
	}
}

func TestText(t *testing.T) {
	got := Text("figma-source-of-truth --figma-url")
	want := "design-source-of-truth --design-url"
	if got != want {
		t.Errorf("Text = %q, want %q", got, want)
	}
}
