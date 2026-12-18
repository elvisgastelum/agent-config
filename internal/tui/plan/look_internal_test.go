package plan

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

func TestCutLeft(t *testing.T) {
	const path = "/home/dev/Projects/agent-config"
	for _, accessible := range []bool{false, true} {
		l := look{env: &tuiapp.Env{Accessible: accessible}}
		e := l.ellipsis()
		ew := ansi.StringWidth(e)
		for _, tc := range []struct {
			s    string
			w    int
			want string
		}{
			{path, 100, path},
			{path, len(path), path},
			{path, 20, e + path[len(path)-(20-ew):]},
			{path, ew + 1, e + "g"},
			{path, ew, ""},
			{path, 0, ""},
			{path, -3, ""},
			{"/仓库/仓库", 4, ""},
		} {
			got := l.cutLeft(tc.s, tc.w)
			if tc.s == "/仓库/仓库" {
				// Wide characters: the result never passes w cells and still ends like s.
				if ansi.StringWidth(got) > tc.w || (got != "" && !strings.HasSuffix(got, "库")) {
					t.Errorf("accessible=%v cutLeft(%q, %d) = %q (%d cells)", accessible, tc.s, tc.w, got, ansi.StringWidth(got))
				}
				continue
			}
			if got != tc.want || ansi.StringWidth(got) > max(tc.w, 0) {
				t.Errorf("accessible=%v cutLeft(%q, %d) = %q, want %q", accessible, tc.s, tc.w, got, tc.want)
			}
		}
	}
}
