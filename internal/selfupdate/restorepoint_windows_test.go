package selfupdate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/elvisgastelum/agent-config/internal/paths"
)

// The restore folder and the files in it grant only the current user access, and the lock holds.
func TestRestoreFolderIsPrivateOnWindows(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	env := paths.FromOS()
	dir, release, err := openPoints(env)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := openPoints(env); err != errUpdateRunning {
		t.Errorf("a second lock: %v", err)
	}
	file := filepath.Join(dir, "saved")
	if _, err := writePrivate(file, strings.NewReader("x")); err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	// SDDL shortens a well-known account to an alias, such as LA for the administrator.
	own, err := windows.SecurityDescriptorFromString("D:(A;;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		t.Fatal(err)
	}
	trustee := own.String()[strings.LastIndexByte(own.String(), ';'):]
	for _, p := range []string{dir, file} {
		sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		if s := sd.String(); strings.Count(s, "(A;") != 1 || !strings.HasSuffix(s, trustee) {
			t.Errorf("%s: %s", p, s)
		}
	}
	release()
	if _, release, err = openPoints(env); err != nil {
		t.Fatalf("after the release: %v", err)
	}
	release()
	if err := os.RemoveAll(dir); err != nil {
		t.Error(err)
	}
}
