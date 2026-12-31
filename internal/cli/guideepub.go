package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
	"github.com/elvisgastelum/agent-config/internal/guide/epub"
	"github.com/elvisgastelum/agent-config/internal/guide/web"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// guideEPUB is the book as an EPUB, the same bytes on each call with the same arguments.
func guideEPUB(b *book.Book, agiVersion string, date time.Time) ([]byte, error) {
	var out bytes.Buffer
	if err := epub.Write(&out, b, epub.Options{Version: agiVersion, Date: date}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// GuideSite is the files of the website of the guide for people in every language, as `agi guide --serve` shows them.
func GuideSite(agiVersion string, date time.Time) (fs.FS, error) {
	var editions []web.Edition
	for _, lang := range book.Langs() {
		b, err := GuideBook(lang)
		if err != nil {
			return nil, err
		}
		file, err := guideEPUB(b, agiVersion, date)
		if err != nil {
			return nil, err
		}
		editions = append(editions, web.Edition{Book: b, EPUB: file})
	}
	return web.Site(agiVersion, editions...)
}

// thisBuild is the version and the date of this binary.
func thisBuild() (agiVersion string, date time.Time) {
	info, _ := debug.ReadBuildInfo()
	return version.String(), buildDate(info)
}

// buildDate is the time of the commit the binary was built from, or a fixed date for a build that does not
// know it, such as one of `agi self-update --branch`.
func buildDate(info *debug.BuildInfo) time.Time {
	if info != nil {
		for _, s := range info.Settings {
			if s.Key != "vcs.time" {
				continue
			}
			if at, err := time.Parse(time.RFC3339, s.Value); err == nil {
				return at
			}
		}
	}
	return time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
}

// saveEPUB writes data to the file name and returns its full path. A file that is there already stops it, unless
// force is set. The data goes to a temporary file next to it first, so a failure leaves nothing behind.
func saveEPUB(name string, data []byte, force bool, lang book.Lang) (string, error) {
	path := name
	if name == "~" || strings.HasPrefix(name, "~/") || strings.HasPrefix(name, "~"+string(os.PathSeparator)) {
		path = filepath.Join(paths.FromOS().Home(), name[1:]) // no shell expands it after --epub=
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("cannot write %s: %w", name, err)
	}
	target, mode, err := epubTarget(name, path, force, lang)
	if err != nil {
		return "", err
	}
	if err := writeWhole(target, data, mode); err != nil {
		return "", fmt.Errorf("cannot write %s: %w", path, err)
	}
	return path, nil
}

// epubTarget checks path, the full path of name, and returns the file to write and the permissions of the file
// that is there, 0 for none. A link stays a link: the file it leads to is the one to write.
func epubTarget(name, path string, force bool, lang book.Lang) (target string, mode fs.FileMode, err error) {
	dir := filepath.Dir(path)
	if st, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) || err == nil && !st.IsDir() {
		return "", 0, usageErrorf("cannot write %s: there is no folder %s; make it first, or name another file with --epub=<file>", path, dir)
	}
	_, err = os.Lstat(path)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return "", 0, fmt.Errorf("cannot write %s: %w", path, err)
	}
	st, err := os.Stat(path) // of the file a link leads to
	if os.IsPathSeparator(name[len(name)-1]) || err == nil && st.IsDir() {
		inside := filepath.Join(path, web.EPUBName(lang))
		if lang != book.English {
			inside += " --lang=" + string(lang)
		}
		return "", 0, usageErrorf("cannot write %s: it names a folder; type `agi guide --epub=%s`", path, inside)
	}
	switch {
	case missing:
		return path, 0, nil
	case err != nil || !st.Mode().IsRegular():
		return "", 0, usageErrorf("cannot write %s: it is a device, or a link that leads to no file, and agi does not replace it; name another file with --epub=<file>", path)
	case !force:
		return "", 0, usageErrorf("%s is there already and stays as it is; add --force to replace it, or name another file with --epub=<file>", path)
	}
	if target, err = filepath.EvalSymlinks(path); err != nil {
		return "", 0, fmt.Errorf("cannot write %s: %w", path, err)
	}
	return target, st.Mode().Perm(), nil
}

// writeWhole writes data to a temporary file in the folder of target and renames it to target. Mode 0 leaves the
// permissions to the system.
func writeWhole(target string, data []byte, mode fs.FileMode) (err error) {
	tmp := filepath.Join(filepath.Dir(target), fmt.Sprintf(".agi-guide-%d.tmp", os.Getpid()))
	// Not os.CreateTemp: its file is for the owner only, and a memory card may refuse to change that.
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp)
		}
	}()
	_, err = f.Write(data)
	if closed := f.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return err
	}
	if st, err := os.Stat(tmp); mode != 0 && (err != nil || st.Mode().Perm() != mode) {
		if err := os.Chmod(tmp, mode); err != nil {
			return err
		}
	}
	return os.Rename(tmp, target)
}
