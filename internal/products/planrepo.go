package products

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// The checks of this file are for values that come from a committed settings file, which anyone
// who can push may write: a code repo's .plans/settings.json and the plan repo's own settings.

// hostPattern is a lower-case host name or IPv4 address: labels of letters, digits and inner
// hyphens. Like RemoteKey it has no port, and one letter (a Windows drive) is no host.
var hostPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$`)

// sshUserPattern keeps an ssh user name from looking like an option.
var sshUserPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

// windowsDevice matches the product ids that Windows reserves as file names.
var windowsDevice = regexp.MustCompile(`^(?:con|prn|aux|nul|com[0-9]|lpt[0-9])$`)

const (
	maxHostLen       = 253
	maxPlanRemoteLen = 1024
)

// ValidateFolderID checks a product id that also names a folder: a valid product id that every
// system can create as a folder.
func ValidateFolderID(subject, v string) error {
	if err := ValidateID(subject, v); err != nil {
		return err
	}
	if windowsDevice.MatchString(v) {
		return fmt.Errorf("%s %q cannot name a folder on Windows; use another id", subject, v)
	}
	return nil
}

// ValidateHost checks a host name as RemoteKey returns it: lower case, without a port.
func ValidateHost(v string) error {
	if len(v) < 2 || len(v) > maxHostLen || !hostPattern.MatchString(v) {
		return fmt.Errorf("%q is not a host name; use lower case and no port, such as gitlab.example.com", v)
	}
	return nil
}

// ValidateHostKind checks the kind of git server named for a host.
func ValidateHostKind(v string) error {
	switch v {
	case "github", "gitlab", "gitea", "git":
		return nil
	}
	return fmt.Errorf("unknown provider %q (want github, gitlab, gitea or git)", v)
}

// ValidatePlanRemote checks the remote URL of a plan repo: an https or ssh form that RemoteKey
// accepts, with a plain host and user and without credentials. The error never repeats the value,
// which may hold a token.
func ValidatePlanRemote(v string) error {
	bad := errors.New("is not a git remote URL; " + remoteHint)
	key, ok := RemoteKey(v)
	// "helper::address" runs a git remote helper, such as ext, which runs a command.
	if !ok || len(v) > maxPlanRemoteLen || strings.Contains(v, "::") ||
		strings.ContainsFunc(v, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return bad
	}
	if credentials(v) {
		return errors.New("must not carry credentials")
	}
	host, _, _ := strings.Cut(key, "/")
	if ValidateHost(host) != nil {
		return bad
	}
	var authority string
	if _, rest, found := strings.Cut(v, "://"); found {
		authority, _, _ = strings.Cut(rest, "/")
	} else {
		authority, _, _ = strings.Cut(v, ":")
	}
	if i := strings.LastIndexByte(authority, '@'); i >= 0 && !sshUserPattern.MatchString(authority[:i]) {
		return bad
	}
	return nil
}
