package prd

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/secretscan"
)

// Finding is one secret-looking line. It names where, never what: the matched text is not kept.
type Finding struct {
	Path string
	Line int
	Kind string
}

// Pattern is one built-in secret pattern.
type Pattern struct {
	Kind        string
	Description string
	Regexp      *regexp.Regexp
}

// Patterns is the built-in list ScanSecrets checks, in the order findings are reported per line.
// The .env secret pattern also needs a non-placeholder value; see envValueIsSecret.
var Patterns = []Pattern{
	{"private key", "PEM private key header (RSA, EC, OPENSSH, DSA, ENCRYPTED, PGP)", regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY( BLOCK)?-----`)},
	{"AWS access key", "AWS access key id (AKIA or ASIA prefix)", regexp.MustCompile(`(?:^|[^A-Za-z0-9])(AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{"GitHub token", "GitHub personal, OAuth, user, server or refresh token", regexp.MustCompile(`\b(ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{36,}\b`)},
	{"GitHub token", "GitHub fine-grained personal access token", regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{22,}\b`)},
	{"Slack token", "Slack API token", regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9-]{10,}`)},
	{"Slack token", "Slack incoming webhook URL", regexp.MustCompile(`https://hooks\.slack\.com/services/T[A-Z0-9]+/B[A-Z0-9]+/[A-Za-z0-9]+`)},
	{".env secret", "NAME=value line whose name has SECRET, TOKEN, PASSWORD, PASSWD, API_KEY, APIKEY, PRIVATE_KEY or ACCESS_KEY and whose value is not a placeholder", envSecret},
}

var envSecret = regexp.MustCompile(`(?i)^\s*(export\s+)?[A-Za-z0-9_]*(SECRET|TOKEN|PASSWORD|PASSWD|API_KEY|APIKEY|PRIVATE_KEY|ACCESS_KEY)[A-Za-z0-9_]*\s*=\s*(\S.*)$`)

// envValueIsSecret reports whether the value of an .env line is a real value: after trimming
// spaces and one pair of surrounding quotes it is non-empty and not a < or $ placeholder.
func envValueIsSecret(raw string) bool {
	v := strings.TrimSpace(raw)
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		v = strings.TrimSpace(v[1 : len(v)-1])
	}
	return v != "" && !strings.HasPrefix(v, "<") && !strings.HasPrefix(v, "$")
}

// ScanSecrets checks every file under paths (files, or folders walked recursively without .git)
// line by line against Patterns and returns the findings in path then line order.
func ScanSecrets(paths []string) ([]Finding, error) {
	var out []Finding
	for _, root := range paths {
		info, err := os.Stat(root)
		if err != nil {
			return nil, fmt.Errorf("cannot scan %s: %w", root, err)
		}
		if !info.IsDir() {
			f, err := scanFile(root, root)
			if err != nil {
				return nil, err
			}
			out = append(out, f...)
			continue
		}
		// WalkDir does not follow a root symlink: walk the resolved folder, report the given path.
		walkRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			return nil, fmt.Errorf("cannot scan %s: %w", root, err)
		}
		err = filepath.WalkDir(walkRoot, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return fmt.Errorf("cannot scan %s: %w", p, err)
			}
			if d.IsDir() {
				if d.Name() == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			shown := p
			if rel, rerr := filepath.Rel(walkRoot, p); rerr == nil {
				shown = filepath.Join(root, rel)
			}
			f, err := scanFile(shown, p)
			if err != nil {
				return err
			}
			out = append(out, f...)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func scanFile(shown, path string) ([]Finding, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("cannot scan %s: %w", shown, err)
	}
	defer fh.Close()
	var out []Finding
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for n := 1; sc.Scan(); n++ {
		if found := secretsIn(sc.Text()); len(found) > 0 {
			out = append(out, Finding{Path: shown, Line: n, Kind: found[0].Kind})
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("cannot scan %s: %w", shown, err)
	}
	return out, nil
}

// secretsIn returns the secrets of a line, in the order of Patterns.
func secretsIn(line string) (found []secretscan.Match) {
	for _, p := range Patterns {
		for _, m := range p.Regexp.FindAllStringSubmatch(line, -1) {
			text := strings.TrimLeftFunc(m[0], func(r rune) bool { // the AWS pattern takes the character before the key
				return !unicode.IsLetter(r) && !unicode.IsDigit(r)
			})
			if p.Regexp == envSecret {
				if text = strings.TrimSpace(m[len(m)-1]); !envValueIsSecret(text) {
					continue
				}
			}
			found = append(found, secretscan.Match{Kind: p.Kind, Text: secretscan.Secret(text)})
		}
	}
	return found
}

// A sync shares no PRD in which ScanSecrets finds something. It needs every secret of a line: a person may have
// allowed one of them only.
func init() {
	planrepo.ScanPRDs(func(data []byte) (found []secretscan.Match) {
		for i, line := range strings.Split(string(data), "\n") {
			for _, m := range secretsIn(strings.TrimSuffix(line, "\r")) {
				m.Line = i + 1
				found = append(found, m)
			}
		}
		return found
	})
}
