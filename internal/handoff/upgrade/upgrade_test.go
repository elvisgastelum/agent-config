package upgrade

import (
	"path/filepath"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/config"
)

func TestWithoutProjectsUnknown(t *testing.T) {
	root := t.TempDir()
	gone, live := filepath.ToSlash(filepath.Join(root, "gone")), filepath.ToSlash(filepath.Join(root, "live"))
	in := `{"catalog":[{"item":"later-item","project":"` + gone + `","runtimes":["claude"]},` +
		`{"item":"later-item","project":"` + live + `","runtimes":["claude"]}]}`
	cfg, err := config.Parse([]byte(in), config.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	out := withoutProjects(cfg, []string{gone})
	if len(out.Unknown) != 1 || out.Unknown[0].Project != live {
		t.Errorf("unknown = %+v", out.Unknown)
	}
	if len(cfg.Unknown) != 2 {
		t.Errorf("input changed: %+v", cfg.Unknown)
	}
}

func TestDirtyOutside(t *testing.T) {
	checkout := filepath.Join(string(filepath.Separator), "data", "agent-config")
	bin := filepath.Join(checkout, "bin")
	for _, tc := range []struct {
		name      string
		porcelain string
		kept      []string
		want      bool
	}{
		{"clean", "", nil, false},
		{"untracked kept directory", "?? bin/\n", []string{bin}, false},
		{"modified tracked file", " M package.json\n", []string{bin}, true},
		{"rename into a kept path", "R  a -> bin/agi\n", []string{bin}, false},
		{"quoted path in a kept directory", "?? \"bin/a b\"\n", []string{bin}, false},
		{"untracked directory with nothing kept", "?? bin/\n", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := dirtyOutside(checkout, tc.porcelain, tc.kept); got != tc.want {
				t.Errorf("dirtyOutside(%q, %v) = %v, want %v", tc.porcelain, tc.kept, got, tc.want)
			}
		})
	}
}
