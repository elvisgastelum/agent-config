//go:build !windows

package credentials_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUnixModes(t *testing.T) {
	s, _ := newStore(t)
	if err := s.Set("https://k.example.com", "tok-1"); err != nil {
		t.Fatal(err)
	}
	assertModes(t, s.Path())
}

func TestUnixTightensExistingDir(t *testing.T) {
	s, _ := newStore(t)
	dir := filepath.Dir(s.Path())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("https://k.example.com", "tok-1"); err != nil {
		t.Fatal(err)
	}
	assertModes(t, s.Path())
}

func assertModes(t *testing.T, path string) {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Errorf("file mode = %o, want 600", got)
	}
	di, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if got := di.Mode().Perm(); got != 0o700 {
		t.Errorf("dir mode = %o, want 700", got)
	}
}
