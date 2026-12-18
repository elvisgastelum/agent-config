// Package publiccheck scans the tracked tree for strings that must never reach
// a public repository: tailnet hostnames, the hosts of every URL in the local
// products.json, and absolute home paths. It never lists internal hosts
// literally; they are derived at run time from the local files.
package publiccheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/products"
)

// Finding is one leaked string found in a file.
type Finding struct {
	File  string
	Line  int
	Kind  string
	Match string
}

// String renders the finding as "file:line: kind: match".
func (f Finding) String() string {
	return fmt.Sprintf("%s:%d: %s: %s", f.File, f.Line, f.Kind, f.Match)
}

const (
	kindTailnet  = "tailnet host"
	kindProducts = "products.json host"
	kindHome     = "home path"
)

var (
	tailnetRe = regexp.MustCompile(`(?i)\b[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)*\.ts\.net\b`)
	homeRe    = regexp.MustCompile(`(?:/Users/|/home/|[A-Za-z]:\\{1,2}Users\\{1,2})([A-Za-z0-9._-]+)`)
	scpRe     = regexp.MustCompile(`^[A-Za-z0-9._-]+@([A-Za-z0-9.-]+):`)
)

// placeholderUsers holds placeholder account names used by fixtures and docs.
// It never holds real usernames: a real name in a home path is a leak.
var placeholderUsers = map[string]bool{
	"u": true, "x": true, "o": true, "me": true, "user": true, "jane": true,
	"fixture": true, "runner": true, "builder": true, "linuxbrew": true,
	"someone": true, "other": true, "dev": true, "ok": true, "fail": true,
	"backup": true, "shared": true, "public": true, "default": true, "name": true, "username": true,
}

// publicHosts are public code hosts that a products.json URL may point to.
var publicHosts = map[string]bool{
	"github.com": true, "gitlab.com": true, "bitbucket.org": true, "codeberg.org": true,
}

// allowedHost reports whether a host is a documented placeholder.
func allowedHost(h string) bool {
	h = strings.ToLower(h)
	switch {
	case h == "example.ts.net", strings.HasSuffix(h, ".example.ts.net"):
		return true
	case h == "example.com", strings.HasSuffix(h, ".example.com"):
		return true
	case h == "example.org", strings.HasSuffix(h, ".example.org"):
		return true
	case h == "localhost", net.ParseIP(h) != nil && net.ParseIP(h).IsLoopback():
		return true
	}
	return publicHosts[h]
}

func isLabelChar(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '-'
}

// containsHost reports whether the lowercased line holds host as a whole
// hostname: not inside a longer label and not followed by another label.
func containsHost(line, host string) bool {
	for from := 0; from < len(line); {
		i := strings.Index(line[from:], host)
		if i < 0 {
			return false
		}
		start := from + i
		end := start + len(host)
		from = start + 1
		if start > 0 && isLabelChar(line[start-1]) {
			continue
		}
		if end < len(line) {
			if isLabelChar(line[end]) {
				continue
			}
			if line[end] == '.' && end+1 < len(line) && isLabelChar(line[end+1]) {
				continue
			}
		}
		return true
	}
	return false
}

// ScanFile reports every leaked string in data. Binary files are skipped.
func ScanFile(name string, data []byte, hosts []string) []Finding {
	head := data
	if len(head) > 8000 {
		head = head[:8000]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return nil
	}
	var extra []string
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" && !allowedHost(h) {
			extra = append(extra, h)
		}
	}
	var out []Finding
	for i, line := range strings.Split(string(data), "\n") {
		n := i + 1
		for _, m := range tailnetRe.FindAllString(line, -1) {
			if !allowedHost(m) {
				out = append(out, Finding{name, n, kindTailnet, m})
			}
		}
		lower := strings.ToLower(line)
		for _, h := range extra {
			if containsHost(lower, h) {
				out = append(out, Finding{name, n, kindProducts, h})
			}
		}
		for _, m := range homeRe.FindAllStringSubmatch(line, -1) {
			user := m[1]
			if strings.HasPrefix(user, ".") || placeholderUsers[strings.ToLower(user)] {
				continue
			}
			out = append(out, Finding{name, n, kindHome, m[0]})
		}
	}
	return out
}

// Scan reads each named file from fsys and aggregates the findings. Names that
// no longer exist (tracked but deleted) and directories are skipped.
func Scan(fsys fs.FS, names []string, hosts []string) ([]Finding, error) {
	var out []Finding
	for _, name := range names {
		info, err := fs.Stat(fsys, name)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, err
		}
		if info.IsDir() {
			continue
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, err
		}
		out = append(out, ScanFile(name, data, hosts)...)
	}
	return out, nil
}

// URLHosts returns the sorted, deduplicated, lowercased hosts of every URL
// (and scp-form git remote) found in the string values of a JSON document.
func URLHosts(data []byte) ([]string, error) {
	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	set := map[string]bool{}
	var walk func(v any)
	walk = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			for _, c := range t {
				walk(c)
			}
		case []any:
			for _, c := range t {
				walk(c)
			}
		case string:
			if u, err := url.Parse(t); err == nil && u.Scheme != "" && u.Host != "" {
				if h := u.Hostname(); h != "" {
					set[strings.ToLower(h)] = true
				}
				return
			}
			if m := scpRe.FindStringSubmatch(t); m != nil {
				set[strings.ToLower(m[1])] = true
			}
		}
	}
	walk(doc)
	out := make([]string, 0, len(set))
	for h := range set {
		out = append(out, h)
	}
	sort.Strings(out)
	return out, nil
}

// LocalProductsHosts returns the URL hosts of the local products.json, or nil
// when the file is absent.
func LocalProductsHosts() ([]string, error) {
	path, err := products.DefaultPath()
	if err != nil {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return URLHosts(data)
}

// TrackedFiles returns the repository root containing dir and its tracked
// files as slash-separated names relative to that root.
func TrackedFiles(dir string) (root string, names []string, err error) {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", nil, err
	}
	root = filepath.FromSlash(strings.TrimSpace(string(out)))
	out, err = exec.Command("git", "-C", root, "ls-files", "-z").Output()
	if err != nil {
		return "", nil, err
	}
	for _, n := range strings.Split(string(out), "\x00") {
		if n != "" {
			names = append(names, filepath.ToSlash(n))
		}
	}
	return root, names, nil
}
