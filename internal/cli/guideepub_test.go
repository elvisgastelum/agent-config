package cli

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// epubFolder is an empty current folder in a sandbox home.
func epubFolder(t *testing.T) string {
	t.Helper()
	contentEnv(t)
	dir := t.TempDir()
	t.Chdir(dir)
	return dir
}

// fullPath is the path as `agi guide --epub` prints it: temp folders may be links.
func fullPath(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(name)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func epubBytes(t *testing.T, lang book.Lang) string {
	t.Helper()
	agiVersion, date := thisBuild()
	data, err := guideEPUB(guideBookOf(t, lang), agiVersion, date)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// names is the names of the entries of dir.
func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestGuideEPUBFile(t *testing.T) {
	dir := epubFolder(t)
	want := epubBytes(t, book.English)
	path := fullPath(t, "agi-guide.epub")
	write := func(args ...string) {
		t.Helper()
		out, errs := runWant(t, ExitOK, append([]string{"guide"}, args...)...)
		if out != "Wrote "+path+"\n" || errs != "" {
			t.Errorf("%q: stdout=%q stderr=%q, want the path %s", args, out, errs, path)
		}
		if readFile(t, path) != want {
			t.Errorf("%q: not the bytes of the EPUB", args)
		}
	}
	write("--epub")
	if got := names(t, dir); !reflect.DeepEqual(got, []string{"agi-guide.epub"}) {
		t.Errorf("the folder has %q", got)
	}

	writeFile(t, path, "mine")
	_, errs := runWant(t, ExitUsage, "guide", "--epub")
	wants(t, "a second call", errs, path, "--force")
	if got := readFile(t, path); got != "mine" {
		t.Errorf("the file changed to %.40q", got)
	}
	write("--epub", "--force")

	path = filepath.Join(fullPath(t, t.TempDir()), "other.epub")
	write("--epub=" + path)
	if got := names(t, dir); len(got) != 1 {
		t.Errorf("the folder has %q", got)
	}
}

func TestGuideEPUBInSpanish(t *testing.T) {
	dir := epubFolder(t)
	runWant(t, ExitOK, "guide", "--epub", "--lang=es-MX")
	want := epubBytes(t, book.Spanish)
	if got := names(t, dir); !reflect.DeepEqual(got, []string{"agi-guide.es-MX.epub"}) || readFile(t, got[0]) != want {
		t.Errorf("the folder has %q, or other bytes than the Spanish EPUB", got)
	}
	if want == epubBytes(t, book.English) {
		t.Error("the Spanish EPUB is the English one")
	}
	_, errs := runWant(t, ExitUsage, "guide", "--epub=.", "--lang=es-MX")
	wants(t, "a folder", errs, "agi-guide.es-MX.epub --lang=es-MX`")
	runWant(t, ExitOK, "guide", "--lang", "es-mx", "--epub=mine.epub")
	if readFile(t, "mine.epub") != want {
		t.Error("the file I named has other bytes")
	}
}

// No shell expands the ~ of --epub=~/guide.epub.
func TestGuideEPUBInHome(t *testing.T) {
	home := contentEnv(t)
	out, _ := runWant(t, ExitOK, "guide", "--epub=~/guide.epub")
	path := filepath.Join(home, "guide.epub")
	if out != "Wrote "+path+"\n" || readFile(t, path) != epubBytes(t, book.English) {
		t.Errorf("stdout=%q, want the file %s", out, path)
	}
	if got := names(t, "."); len(got) != 0 {
		t.Errorf("the current folder has %q", got)
	}
	_, errs := runWant(t, ExitUsage, "guide", "--epub=~")
	wants(t, "the home folder", errs, home, "names a folder")
}

func TestGuideEPUBRefusedTargets(t *testing.T) {
	sep := string(filepath.Separator)
	for _, tt := range []struct {
		name, target string
		usage        bool // false where the system decides between exit 1 and 2
		link         bool
	}{
		{name: "a folder", target: "folder", usage: true},
		{name: "a name of a folder", target: "new" + sep, usage: true},
		{name: "no parent", target: "missing" + sep + "g.epub", usage: true},
		{name: "a parent that is a file", target: "file" + sep + "g.epub"},
		{name: "a dangling link", target: "dangling", usage: true, link: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := epubFolder(t)
			if err := os.Mkdir("folder", 0o755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, "file", "mine")
			if tt.link {
				if err := os.Symlink("nowhere", "dangling"); err != nil {
					t.Skip(err)
				}
			}
			path := fullPath(t, tt.target)
			before := treeState(t, dir)
			for _, force := range [][]string{nil, {"--force"}} {
				args := append([]string{"guide", "--epub=" + tt.target}, force...)
				code, out, errs := run(args...)
				if code == ExitOK || tt.usage && code != ExitUsage || out != "" {
					t.Errorf("%q: code=%d stdout=%q", args, code, out)
				}
				wants(t, tt.name, errs, path)
				if after := treeState(t, dir); !reflect.DeepEqual(before, after) {
					t.Errorf("%q: the folder changed", args)
				}
			}
		})
	}
}

func TestGuideEPUBThroughALink(t *testing.T) {
	epubFolder(t)
	writeFile(t, "real.epub", "mine")
	if err := os.Symlink("real.epub", "link.epub"); err != nil {
		t.Skip(err)
	}
	_, errs := runWant(t, ExitUsage, "guide", "--epub=link.epub")
	wants(t, "a link", errs, fullPath(t, "link.epub"), "--force")
	if got := readFile(t, "real.epub"); got != "mine" {
		t.Errorf("the file changed to %.40q", got)
	}
	runWant(t, ExitOK, "guide", "--epub=link.epub", "--force")
	if st, err := os.Lstat("link.epub"); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is no link anymore: %v", err)
	}
	if readFile(t, "real.epub") != epubBytes(t, book.English) {
		t.Error("the file the link leads to has not the new bytes")
	}
}

func TestGuideEPUBKeepsPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no such permissions")
	}
	epubFolder(t)
	writeFile(t, "agi-guide.epub", "mine")
	if err := os.Chmod("agi-guide.epub", 0o600); err != nil {
		t.Fatal(err)
	}
	runWant(t, ExitOK, "guide", "--epub", "--force")
	st, err := os.Stat("agi-guide.epub")
	if err != nil {
		t.Fatal(err)
	}
	if got := st.Mode().Perm(); got != 0o600 {
		t.Errorf("mode %o, want 600", got)
	}
}

func TestWriteWholeLeavesNothingBehind(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(target, "inside"), "mine")
	if err := writeWhole(target, []byte("new"), 0); err == nil {
		t.Error("no error onto a folder that is not empty")
	}
	if got := names(t, dir); !reflect.DeepEqual(got, []string{"target"}) {
		t.Errorf("the folder has %q", got)
	}
}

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

func TestGuideServeShowsTheGuideSite(t *testing.T) {
	contentEnv(t)
	calls := fakeServer(t)
	runWant(t, ExitOK, "guide", "--serve")
	site, err := GuideSite(thisBuild())
	if err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 {
		t.Fatalf("%d calls of the server", len(*calls))
	}
	got, want := filesOf(t, (*calls)[0].Files), filesOf(t, site)
	if len(want) == 0 || !maps.Equal(got, want) {
		t.Errorf("the server has %d files, the site %d, or their bytes differ", len(got), len(want))
	}
}

func TestBuildDate(t *testing.T) {
	info := func(key, value string) *debug.BuildInfo {
		return &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: key, Value: value}}}
	}
	fixed := buildDate(nil)
	if fixed.IsZero() {
		t.Error("the fixed date is zero")
	}
	for _, tt := range []struct {
		name string
		info *debug.BuildInfo
		want time.Time
	}{
		{"vcs.time", info("vcs.time", "2026-03-04T05:06:07Z"), time.Date(2026, time.March, 4, 5, 6, 7, 0, time.UTC)},
		{"no vcs.time", info("vcs.revision", "abc"), fixed},
		{"an unparsable one", info("vcs.time", "yesterday"), fixed},
	} {
		if got := buildDate(tt.info); !got.Equal(tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}
