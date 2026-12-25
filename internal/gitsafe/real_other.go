//go:build !windows

package gitsafe

import "path/filepath"

// Real is the existing folder dir, absolute, without symlinks.
func Real(dir string) (string, error) { return filepath.EvalSymlinks(dir) }

// folder is Folder for an absolute dir.
func folder(dir string) (string, error) {
	real, err := Real(dir)
	if err != nil {
		return "", err
	}
	return OutsidePlans(real), nil
}
