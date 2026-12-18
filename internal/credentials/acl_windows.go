//go:build windows

package credentials

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// restrictDir does nothing: the directory keeps its inherited ACL, and the file itself
// carries the protected owner-only DACL.
func restrictDir(dir string) error { return nil }

// createTemp creates an open temp file in dir with a protected DACL granting only the current
// user full access. The DACL is passed to CreateFile, so it exists from the moment the file
// does: Windows checks access at open time, and setting it afterwards would leave a gap in
// which a principal allowed by the inherited ACL could open the file.
func createTemp(dir string) (*os.File, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}
	for range 100 {
		var b [8]byte
		if _, err := rand.Read(b[:]); err != nil {
			return nil, err
		}
		path := filepath.Join(dir, ".credentials-"+hex.EncodeToString(b[:])+".tmp")
		p16, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return nil, err
		}
		h, err := windows.CreateFile(p16, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, &sa,
			windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
		if err != nil {
			if errors.Is(err, windows.ERROR_FILE_EXISTS) {
				continue
			}
			return nil, err
		}
		return os.NewFile(uintptr(h), path), nil
	}
	return nil, errors.New("credentials: no unused temp file name")
}
