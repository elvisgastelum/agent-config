package main

import (
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/cli"
	"github.com/elvisgastelum/agent-config/internal/guide/book"
	"github.com/elvisgastelum/agent-config/internal/guide/web"
)

// filesOf is the content of each file of files by its path.
func filesOf(t *testing.T, files fs.FS) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := fs.WalkDir(files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(files, path)
		out[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRunWritesTheGuideSite(t *testing.T) {
	const version = "9.8.7-test"
	for _, tt := range []struct {
		name, date string
		exists     bool
	}{
		{name: "a new folder", date: "2026-03-04T05:06:07Z"},
		{name: "an empty folder and an offset", date: "2026-03-04T05:06:07+02:00", exists: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "site")
			if tt.exists {
				if err := os.Mkdir(dir, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := run([]string{"-out", dir, "-version", version, "-date", tt.date}, io.Discard); err != nil {
				t.Fatal(err)
			}
			at, err := time.Parse(time.RFC3339, tt.date)
			if err != nil {
				t.Fatal(err)
			}
			site, err := cli.GuideSite(version, at)
			if err != nil {
				t.Fatal(err)
			}
			got, want := filesOf(t, os.DirFS(dir)), filesOf(t, site)
			if !maps.Equal(got, want) {
				t.Errorf("the folder has %d files, the site %d, or their bytes differ", len(got), len(want))
			}
			if !strings.Contains(got["index.html"], version) {
				t.Error("index.html has not the version")
			}
			for _, lang := range book.Langs() {
				if name := web.EPUBName(lang); got[name] == "" {
					t.Errorf("there is no %s", name)
				}
			}
		})
	}
}

func TestRunRefused(t *testing.T) {
	root := t.TempDir()
	full := filepath.Join(root, "full")
	if err := os.Mkdir(full, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(full, "mine")
	if err := os.WriteFile(file, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	const date = "2026-03-04T05:06:07Z"
	all := func(out string) []string { return []string{"-out", out, "-version", "1.2.3", "-date", date} }
	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{"no -out", []string{"-version", "1.2.3", "-date", date}, "-out"},
		{"no -version", []string{"-out", out, "-date", date}, "-version"},
		{"no -date", []string{"-out", out, "-version", "1.2.3"}, "-date"},
		{"a bad date", []string{"-out", out, "-version", "1.2.3", "-date", "yesterday"}, "%cI"},
		{"a leftover argument", append(all(out), "extra"), "extra"},
		{"a folder with a file", all(full), full},
		{"a file", all(file), file},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := run(tt.args, io.Discard)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err=%v, want one with %q", err, tt.want)
			}
			got := filesOf(t, os.DirFS(root))
			if !maps.Equal(got, map[string]string{"full/mine": "mine"}) {
				t.Errorf("%d files, or their bytes changed", len(got))
			}
		})
	}
}
