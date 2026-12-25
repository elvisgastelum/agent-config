package gitsafe

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// Real is the existing folder dir, absolute, without symlinks, junctions, mounted folders and short
// names. A folder on a mapped drive gets its network name.
func Real(dir string) (string, error) {
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return "", err
	}
	h, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil {
		return "", err
	}
	if n > uint32(len(buf)) {
		return "", windows.ERROR_INSUFFICIENT_BUFFER
	}
	path := windows.UTF16ToString(buf[:n])
	if share, ok := strings.CutPrefix(path, `\\?\UNC\`); ok {
		return `\\` + share, nil
	}
	return strings.TrimPrefix(path, `\\?\`), nil
}

// folder is Folder for an absolute dir. EvalSymlinks keeps the drive the user works on, but fails
// below a junction or a mounted folder and does not follow one it ends at, so Real decides whether
// the result lies in a .plans folder.
func folder(dir string) (string, error) {
	name, err := filepath.EvalSymlinks(dir)
	if err != nil {
		if _, realErr := Real(dir); realErr != nil {
			return "", err
		}
		name = dir
	}
	out := OutsidePlans(name)
	if real, err := Real(out); err == nil && OutsidePlans(real) != real {
		return OutsidePlans(real), nil
	}
	return out, nil
}
