package planstore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// GitignoreLines are the lines the plans store keeps in .plans/.gitignore: the local settings and the
// internal plan.sqlite engine files. Records and progress events are committed.
var GitignoreLines = []string{"settings.local.json", "*.sqlite*"}

// EnsureGitignore makes plansDir/.gitignore hold every GitignoreLines line once: it creates the
// file, or appends only the missing lines (adding a newline first when the file does not end
// with one); it never duplicates a line and leaves the file untouched when nothing is missing.
// Reports whether it wrote.
func EnsureGitignore(plansDir string) (bool, error) {
	path := filepath.Join(plansDir, ".gitignore")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("planstore: read %s: %w", path, err)
	}
	have := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		have[strings.TrimSpace(strings.TrimRight(line, "\r"))] = true
	}
	var missing []string
	for _, line := range GitignoreLines {
		if !have[line] {
			missing = append(missing, line)
		}
	}
	if len(missing) == 0 {
		return false, nil
	}
	out := string(data)
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	out += strings.Join(missing, "\n") + "\n"
	if err := os.MkdirAll(plansDir, 0o755); err != nil {
		return false, fmt.Errorf("planstore: create %s: %w", plansDir, err)
	}
	if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
		return false, fmt.Errorf("planstore: write %s: %w", path, err)
	}
	return true, nil
}
