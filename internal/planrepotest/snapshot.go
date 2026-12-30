package planrepotest

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// snapshots are the files of the repos that Prepared made in this process, by name. The tests that use this package
// cannot run in parallel, so nothing guards it.
var snapshots = map[string]*snapshot{}

type snapshot struct {
	base  string
	files []savedFile
}

type savedFile struct {
	rel  string
	mode fs.FileMode
	data []byte
}

// capture reads every file in base.
func capture(t *testing.T, base string) *snapshot {
	t.Helper()
	s := &snapshot{base: base}
	err := filepath.WalkDir(base, func(file string, d fs.DirEntry, err error) error {
		if err != nil || file == base || strings.HasSuffix(file, ".sample") { // git's example hooks
			return err
		}
		rel, err := filepath.Rel(base, file)
		if err != nil {
			return err
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		saved := savedFile{rel: rel, mode: st.Mode()}
		if !d.IsDir() {
			if saved.data, err = os.ReadFile(file); err != nil {
				return err
			}
		}
		s.files = append(s.files, saved)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// restore writes the files into the folder base, where the paths in them lead to base too.
func (s *snapshot) restore(t *testing.T, base string) {
	t.Helper()
	var swap []string
	for _, form := range []func(string) string{
		fileURL, func(p string) string { return strings.ReplaceAll(p, `\`, `\\`) }, filepath.ToSlash, filepath.Clean,
	} {
		swap = append(swap, form(s.base), form(base))
	}
	paths := strings.NewReplacer(swap...)
	for _, f := range s.files {
		file := filepath.Join(base, f.rel)
		if f.mode.IsDir() {
			if err := os.MkdirAll(file, f.mode.Perm()); err != nil {
				t.Fatal(err)
			}
			continue
		}
		data := f.data
		if old := []byte(filepath.Base(filepath.Dir(s.base))); bytes.Contains(data, old) {
			if data = []byte(paths.Replace(string(data))); bytes.Contains(data, old) {
				t.Fatalf("the copy of %s would still lead to the first repo:\n%s", f.rel, data)
			}
		}
		if err := os.WriteFile(file, data, f.mode.Perm()); err != nil {
			t.Fatal(err)
		}
	}
}
