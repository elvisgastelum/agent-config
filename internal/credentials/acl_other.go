//go:build !windows

package credentials

import "os"

func restrictDir(dir string) error { return os.Chmod(dir, 0o700) }

// createTemp creates an open temp file in dir. os.CreateTemp makes it 0600, so it is owner-only
// from creation; the chmod is a defensive repeat.
func createTemp(dir string) (*os.File, error) {
	f, err := os.CreateTemp(dir, ".credentials-*.tmp")
	if err != nil {
		return nil, err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		os.Remove(f.Name())
		return nil, err
	}
	return f, nil
}
