package products

import (
	"fmt"
	"strings"
)

const remoteHint = "use https://host/path, ssh://user@host/path or user@host:path"

// RemoteKey returns the comparison key of a git remote URL, "host/path", and whether the URL is
// one of the forms prd_remote accepts. The rules are specified in docs/products.md:
//
//   - accepted forms: https://[userinfo@]host[:port]/path, ssh://[user@]host[:port]/path and the
//     scp-like [user@]host:path; anything else (http, git, file, a local path) has no key;
//   - a one-letter host (a Windows drive such as C:/x) has no key;
//   - userinfo and port are dropped, the host is lowercased;
//   - the path loses its surrounding slashes and one trailing ".git"; its case is kept;
//   - an empty path, an empty, "." or ".." segment, whitespace, a control character, "?", "#"
//     or "\" anywhere means no key.
func RemoteKey(url string) (string, bool) {
	if url == "" || strings.ContainsAny(url, "?#\\") || strings.ContainsFunc(url, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return "", false
	}
	var authority, path string
	switch {
	case strings.HasPrefix(url, "https://"), strings.HasPrefix(url, "ssh://"):
		rest := url[strings.Index(url, "://")+3:]
		i := strings.IndexByte(rest, '/')
		if i < 0 {
			return "", false
		}
		authority, path = rest[:i], rest[i+1:]
		if at := strings.LastIndexByte(authority, '@'); at >= 0 {
			authority = authority[at+1:]
		}
		if c := strings.IndexByte(authority, ':'); c >= 0 {
			port := authority[c+1:]
			if port == "" || strings.Trim(port, "0123456789") != "" {
				return "", false
			}
			authority = authority[:c]
		}
	case strings.Contains(url, "://"):
		return "", false
	default:
		// scp-like: [user@]host:path, where no "/" comes before the first ":".
		c := strings.IndexByte(url, ':')
		if c < 0 || strings.Contains(url[:c], "/") {
			return "", false
		}
		authority, path = url[:c], url[c+1:]
		if at := strings.LastIndexByte(authority, '@'); at >= 0 {
			if at == 0 {
				return "", false
			}
			authority = authority[at+1:]
		}
	}
	// A one-letter host is a Windows drive (C:/x), which git reads as a local path.
	if len(authority) < 2 || strings.ContainsAny(authority, "@:/[]") {
		return "", false
	}
	path = strings.Trim(path, "/")
	path = strings.TrimSuffix(path, ".git")
	path = strings.TrimSuffix(path, "/")
	if path == "" {
		return "", false
	}
	for _, seg := range strings.Split(path, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", false
		}
	}
	return strings.ToLower(authority) + "/" + path, true
}

// SameRemote reports whether two remote URLs name the same repository by RemoteKey. A URL
// without a key matches nothing, not even itself.
func SameRemote(a, b string) bool {
	ka, ok := RemoteKey(a)
	if !ok {
		return false
	}
	kb, ok := RemoteKey(b)
	return ok && ka == kb
}

// ValidatePRDRemote checks a prd_remote value: a URL RemoteKey accepts that carries no
// credentials, so products.json never holds a token: https has no userinfo, ssh:// userinfo has
// no password (user:pw@), and a scp-like value has no "@" after its first ":" (oauth2:tok@host:path).
func ValidatePRDRemote(subject, v string) error {
	if _, ok := RemoteKey(v); !ok {
		return fmt.Errorf("%s %q is not a git remote URL; %s", subject, v, remoteHint)
	}
	if credentials(v) {
		return fmt.Errorf("%s %q must not carry credentials", subject, v)
	}
	return nil
}

// ValidateCompanyRemote checks company.remote by the same rules as prd_remote.
func ValidateCompanyRemote(subject, v string) error {
	return ValidatePRDRemote(subject, v)
}

// credentials reports whether a URL RemoteKey accepts carries a password or token.
func credentials(v string) bool {
	if rest, ok := strings.CutPrefix(v, "https://"); ok {
		host, _, _ := strings.Cut(rest, "/")
		return strings.Contains(host, "@")
	}
	if rest, ok := strings.CutPrefix(v, "ssh://"); ok {
		host, _, _ := strings.Cut(rest, "/")
		user, _, found := strings.Cut(host, "@")
		return found && strings.Contains(user, ":")
	}
	_, path, _ := strings.Cut(v, ":")
	return strings.Contains(path, "@")
}
