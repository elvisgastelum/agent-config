package selfupdate

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// Method is how agi was installed, which decides who may replace the binary.
type Method string

// Install methods. Only MethodInstallSh and MethodInstallPs1 installs are
// swapped by self-update; the package-manager methods get the manager's own
// upgrade command, and MethodUnknown gets the install one-liner.
const (
	MethodInstallSh  Method = "install.sh"
	MethodInstallPs1 Method = "install.ps1"
	MethodHomebrew   Method = "homebrew"
	MethodScoop      Method = "scoop"
	MethodGoInstall  Method = "go-install"
	MethodUnknown    Method = "unknown"
)

// Package names on the package-manager channels (docs/release.md, "Package managers").
const (
	homebrewCask = "elvisgastelum/tap/agent-config"
	scoopApp     = "agent-config"
	modulePath   = "github.com/elvisgastelum/agent-config/cmd/agi"
)

// Install describes the running agi: where it is and which channel installed it.
type Install struct {
	// Method is the detected install channel.
	Method Method
	// Executable is the running binary with symlinks resolved.
	Executable string
	// ReceiptPath is the receipt next to Executable; set for receipt installs.
	ReceiptPath string
	// Receipt is the parsed receipt; nil unless Method is a receipt method.
	Receipt *Receipt
	// ReceiptErr is set when a receipt file exists next to Executable but
	// cannot be used (malformed, unknown schema or channel).
	ReceiptErr error
}

// SelfManaged reports whether self-update itself may replace the binary: only
// installs whose receipt says install.sh or install.ps1 wrote them.
func (i Install) SelfManaged() bool {
	return i.Receipt != nil && (i.Method == MethodInstallSh || i.Method == MethodInstallPs1)
}

// Manager names the package manager that owns the binary, for messages; empty
// for receipt and unknown installs.
func (i Install) Manager() string {
	switch i.Method {
	case MethodHomebrew:
		return "Homebrew"
	case MethodScoop:
		return "Scoop"
	case MethodGoInstall:
		return "go install"
	}
	return ""
}

// UpgradeCommand is the exact command that updates a package-manager install,
// or the install one-liner for an unknown install. Empty for receipt installs.
func (i Install) UpgradeCommand() string {
	switch i.Method {
	case MethodHomebrew:
		return "brew upgrade --cask " + homebrewCask
	case MethodScoop:
		return "scoop update " + scoopApp
	case MethodGoInstall:
		return "go install " + modulePath + "@latest"
	case MethodUnknown:
		return version.InstallCommand()
	}
	return ""
}

// removeCommand removes a package-manager install; empty for the others.
func (i Install) removeCommand() string {
	switch i.Method {
	case MethodHomebrew:
		return "brew uninstall --cask " + homebrewCask
	case MethodScoop:
		return "scoop uninstall " + scoopApp
	case MethodGoInstall:
		if strings.EqualFold(filepath.Ext(i.Executable), ".exe") {
			return "Remove-Item '" + strings.ReplaceAll(i.Executable, "'", "''") + "'"
		}
		return "rm '" + strings.ReplaceAll(i.Executable, "'", `'\''`) + "'"
	}
	return ""
}

// Detect finds the install channel of the binary at exe: a valid receipt next
// to it first (written by install.sh or install.ps1), then path heuristics for
// Homebrew, Scoop and go install. An empty exe means os.Executable;
// env supplies GOBIN, GOPATH and HOME for the go install check.
func Detect(exe string, env paths.Paths) Install {
	if exe == "" {
		if e, err := os.Executable(); err == nil {
			exe = e
		}
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if abs, err := filepath.Abs(exe); err == nil {
		exe = abs
	}
	in := Install{Method: MethodUnknown, Executable: exe}
	receiptPath := filepath.Join(filepath.Dir(exe), ReceiptName)
	r, err := ReadReceipt(receiptPath)
	switch {
	case err == nil && (r.Method == string(MethodInstallSh) || r.Method == string(MethodInstallPs1)):
		in.Method = Method(r.Method)
		in.Receipt = &r
		in.ReceiptPath = receiptPath
		return in
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		in.ReceiptErr = err
	}
	in.Method = methodFromPath(exe, env.Var)
	return in
}

// methodFromPath guesses the package manager from the binary's location.
func methodFromPath(exe string, getenv func(string) string) Method {
	slash := filepath.ToSlash(exe)
	lower := strings.ToLower(slash)
	switch {
	case strings.Contains(slash, "/Cellar/") || strings.Contains(slash, "/Caskroom/") ||
		strings.HasPrefix(slash, "/opt/homebrew/") || strings.Contains(slash, "/.linuxbrew/") ||
		strings.Contains(slash, "/linuxbrew/"):
		return MethodHomebrew
	case strings.Contains(lower, "/scoop/apps/") || strings.Contains(lower, "/scoop/shims/"):
		return MethodScoop
	}
	for _, dir := range goBinDirs(getenv) {
		if dir != "" && filepath.Clean(filepath.Dir(exe)) == filepath.Clean(dir) {
			return MethodGoInstall
		}
	}
	return MethodUnknown
}

// goBinDirs are the directories go install writes to: $GOBIN, each
// $GOPATH/bin, and ~/go/bin when GOPATH is unset.
func goBinDirs(getenv func(string) string) []string {
	var dirs []string
	if gobin := getenv("GOBIN"); gobin != "" {
		dirs = append(dirs, gobin)
	}
	if gopath := getenv("GOPATH"); gopath != "" {
		for _, p := range filepath.SplitList(gopath) {
			dirs = append(dirs, filepath.Join(p, "bin"))
		}
	} else if home := getenv("HOME"); home != "" {
		dirs = append(dirs, filepath.Join(home, "go", "bin"))
	}
	return dirs
}
