package planrepo

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/credentials"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/secretscan"
)

// No secret may get into the history of the plan repo, where it stays for the whole team. Three things keep
// it out:
//
//   - CheckWrite refuses a write of agi that would put one into a file. An event is never rewritten, so a
//     secret must not get into one: a later write leaves the old event as it is.
//   - scanSecrets is a before-commit step, for what was written by hand or merged. toPush runs the steps on
//     everything that a push adds, so it also sees the commits that a person made.
//   - toPush does not push the message of a commit made by hand that holds one.
//
// What a file already has in the plan repo does not stop it again: everybody can read it there, and else no
// machine could change that file any more, not even to remove a part of it. A person can say that a text is
// no secret (AllowSecrets). That counts on their machine; once the file is shared, the rule above lets it
// pass on the others.

func init() { BeforeCommit(OrderSecrets, "secret scan", scanSecrets) }

// allowedFile is the file in Clone.Home with the texts that a person said are no secrets. It holds a keyed
// hash of each, so the file does not give away a text that somebody allowed by mistake.
const allowedFile = "allowed-secrets.json"

// filesShown is how many files a message names; the rest are counted.
const filesShown = 50

// linesShown is how many places in one file a message names.
const linesShown = 5

const docsOnSecrets = "https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo.md#secrets"

// SecretError means that files hold what looks like secrets. It never holds a secret itself.
type SecretError struct {
	Key   string
	Root  string   // the clone
	Files []string // each with its lines and kinds, without the secret also when that is in the name
	Write bool     // agi refused to write them; else they are in the clone and wait there
}

func (e *SecretError) Error() string {
	shown := e.Files
	if len(shown) > filesShown {
		shown = append(slices.Clone(shown[:filesShown]), fmt.Sprintf("and %d more %s", len(e.Files)-filesShown, plural(len(e.Files)-filesShown, "file")))
	}
	list := strings.Join(shown, "; ")
	const person = "in a terminal of their own, outside any agent session: agi run plan repo allow-secret <file>"
	if e.Write {
		return fmt.Sprintf("agi wrote nothing, because this looks like a secret, and everyone who can read the plan repo %s would keep it: %s. "+
			"Write it again without the value, and say where the value is kept instead. If it is no secret, a person can allow it: put the text into a file and run, %s. See %s",
			e.Key, list, person, docsOnSecrets)
	}
	return fmt.Sprintf("these files in %s hold what looks like a secret, so agi shares none of your changes and takes in none until it is settled: %s. "+
		"Take the value out of the file with an editor, also in a .json file, and keep the rest of the line; the next agi command shares the file. "+
		"If it is no secret, a person can allow it, %s. See %s", e.Root, list, person, docsOnSecrets)
}

// Redact removes what looks like a secret, or is one of the credentials of agi, from a message, also out of an
// escaped file name in it.
func Redact(text string) string {
	tokens, _ := storedTokens() // without them the known shapes are still found
	words := strings.Split(secretscan.Redact(text, tokens), " ")
	for i, word := range words {
		words[i] = hideName(word, tokens)
	}
	return strings.Join(words, " ")
}

func storedTokens() ([]string, error) {
	tokens, err := credentials.ForPaths(paths.FromOS()).Tokens()
	if err != nil {
		return nil, fmt.Errorf("agi cannot look for its own credentials in your changes, so it shares nothing: %w", err)
	}
	return tokens, nil
}

// holdsSecret reports whether text holds one, or whether that cannot be known.
func holdsSecret(text string) bool {
	tokens, err := storedTokens()
	return err != nil || len(secretscan.Scan("", []byte(text), tokens)) > 0
}

// scanFile finds the secrets in a file and in its name. Line is 0 for the name.
func scanFile(name string, data []byte, tokens []string) []secretscan.Match {
	found := secretscan.Scan(name, []byte(name), tokens)
	if plain, err := url.PathUnescape(name); err == nil && plain != name { // the name of a record is escaped so
		found = append(found, secretscan.Scan(name, []byte(plain), tokens)...)
	}
	for i := range found {
		found[i].Line = 0
	}
	found = append(found, secretscan.Scan(name, data, tokens)...)
	if strings.HasPrefix(name, PRDsDir+"/") {
		found = append(found, morePRDSecrets(name, data, found)...)
	}
	return found
}

// prdSecrets finds the shapes that agi run prd scan knows.
var prdSecrets func(data []byte) []secretscan.Match

// ScanPRDs registers the scan of agi run prd scan, which knows more shapes, so that no sync shares what it reports.
func ScanPRDs(scan func(data []byte) []secretscan.Match) { prdSecrets = scan }

// morePRDSecrets is what prdSecrets finds besides found. A text inside one of found on the same line is no other
// secret: the text of a private key there goes on after its first line.
func morePRDSecrets(name string, data []byte, found []secretscan.Match) (more []secretscan.Match) {
	if prdSecrets == nil {
		return nil
	}
	bare := func(s secretscan.Secret) string {
		// Only quotes are cut off: any other character may be part of a password beside a found token.
		text := strings.Trim(strings.Join(strings.Fields(string(s)), ""), `"'`) // Scan leaves the spaces out
		if rest := strings.TrimPrefix(text, "https://"); strings.HasPrefix(rest, "hooks.slack.com/") {
			text = rest // Scan leaves the scheme of a webhook out
		}
		return text
	}
	for _, m := range prdSecrets(data) {
		text := bare(m.Text)
		if text == "" || !slices.ContainsFunc(found, func(f secretscan.Match) bool { return f.Line == m.Line && strings.Contains(bare(f.Text), text) }) {
			m.File = name
			more = append(more, m)
		}
	}
	return more
}

// place describes the secrets of one file.
func place(name string, found []secretscan.Match, tokens []string) string {
	var at []string
	seen := map[string]bool{}
	for _, m := range found {
		text := fmt.Sprintf("line %d: %s", m.Line, m.Kind)
		if m.Line == 0 {
			text = "in its name: " + m.Kind
		}
		if !seen[text] {
			seen[text] = true
			at = append(at, text)
		}
	}
	if more := len(at) - linesShown; more > 0 {
		at = append(at[:linesShown], fmt.Sprintf("and %d more", more))
	}
	return plainPath(hideName(name, tokens)) + " (" + strings.Join(at, ", ") + ")"
}

// hideName is name without the parts of its path that the scan of a file name finds a secret in.
func hideName(name string, tokens []string) string {
	name = secretscan.Redact(name, tokens)
	if len(scanFile(name, nil, tokens)) == 0 {
		return name
	}
	parts := strings.Split(name, "/")
	for i, part := range parts {
		if len(scanFile(part, nil, tokens)) > 0 {
			parts[i] = "[redacted]"
		}
	}
	if name = strings.Join(parts, "/"); len(scanFile(name, nil, tokens)) > 0 {
		return "[redacted]" // it is spread over folders
	}
	return name
}

// scanSecrets is the before-commit step. It starts git only when it found something.
func scanSecrets(ctx context.Context, c *Clone, files []CommitFile) error {
	tokens, err := storedTokens()
	if err != nil {
		return err
	}
	found := map[string][]secretscan.Match{}
	for _, f := range files {
		if f.Deleted {
			continue
		}
		if in := scanFile(f.Path, f.Data, tokens); len(in) > 0 {
			found[f.Path] = in
		}
	}
	if len(found) == 0 {
		return nil
	}
	allowed, err := c.allowedSecrets()
	if err != nil {
		return err
	}
	shared, err := c.sharedSecrets(ctx, sortedKeys(found), tokens)
	if err != nil {
		return err
	}
	stop := &SecretError{Key: c.Key, Root: c.Root}
	for _, name := range sortedKeys(found) {
		in := slices.DeleteFunc(found[name], func(m secretscan.Match) bool { return allowed.has(m) || shared[name][m.Text] })
		if len(in) > 0 {
			at := place(name, in, tokens)
			mine, _, err := c.readFile(name)
			if err != nil && !errors.Is(err, errTooLarge) {
				return err
			}
			if has := texts(scanFile(name, mine, tokens)); err == nil && !slices.ContainsFunc(in, func(m secretscan.Match) bool { return has[m.Text] }) {
				at += ", which is not in your file but appears when agi merges it with the plan repo, so change your lines there"
			}
			stop.Files = append(stop.Files, at)
		}
	}
	if len(stop.Files) > 0 {
		return stop
	}
	return nil
}

// sharedSecrets finds the secrets that the files names already have in the plan repo.
func (c *Clone) sharedSecrets(ctx context.Context, names, tokens []string) (map[string]map[secretscan.Secret]bool, error) {
	r, err := c.refs(ctx)
	if err != nil {
		return nil, err
	}
	blobs, err := c.blobIDs(ctx, r.remote, names)
	if err != nil {
		return nil, err
	}
	there := sortedKeys(blobs)
	ids := make([]string, len(there))
	for i, name := range there {
		ids[i] = blobs[name]
	}
	shared := map[string]map[secretscan.Secret]bool{}
	err = c.blobs(ctx, ids, func(i int, data []byte) error {
		shared[there[i]] = texts(scanFile(there[i], data, tokens))
		return nil
	})
	return shared, err
}

func texts(found []secretscan.Match) map[secretscan.Secret]bool {
	all := map[secretscan.Secret]bool{}
	for _, m := range found {
		all[m.Text] = true
	}
	return all
}

// CheckWrite refuses files that agi is about to write into dir, a folder of the clone, when they hold a secret
// that the file of that name in was, the files as they are, does not have yet. The names are relative to dir.
func (c *Clone) CheckWrite(dir string, files, was map[string][]byte) error {
	tokens, err := storedTokens()
	if err != nil {
		return err
	}
	in, err := filepath.Rel(c.Root, dir)
	if err != nil {
		return err
	}
	var allowed *allowedSecrets
	stop := &SecretError{Key: c.Key, Root: c.Root, Write: true}
	for _, rel := range sortedKeys(files) {
		name := path.Join(filepath.ToSlash(in), rel)
		found := scanFile(name, files[rel], tokens)
		if len(found) == 0 {
			continue
		}
		if allowed == nil {
			if allowed, err = c.allowedSecrets(); err != nil {
				return err
			}
		}
		had := map[secretscan.Secret]bool{}
		if old, ok := was[rel]; ok {
			had = texts(scanFile(name, old, tokens))
		}
		found = slices.DeleteFunc(found, func(m secretscan.Match) bool { return allowed.has(m) || had[m.Text] })
		if len(found) > 0 {
			stop.Files = append(stop.Files, place(name, found, tokens))
		}
	}
	if len(stop.Files) > 0 {
		return stop
	}
	return nil
}

type allowedSecrets struct {
	Salt   string   `json:"salt"`
	Hashes []string `json:"hashes"`
}

// has reports whether a person allowed the text of m. A credential of agi is never allowed.
func (a *allowedSecrets) has(m secretscan.Match) bool {
	return m.Kind != secretscan.TokenKind && slices.Contains(a.Hashes, a.hash(m))
}

func (a *allowedSecrets) hash(m secretscan.Match) string {
	h := hmac.New(sha256.New, []byte(a.Salt))
	_, _ = h.Write([]byte(m.Kind + "\x00" + string(m.Text)))
	return hex.EncodeToString(h.Sum(nil))
}

func (c *Clone) allowedSecrets() (*allowedSecrets, error) {
	list := &allowedSecrets{}
	file := filepath.Join(c.Home, allowedFile)
	data, err := readSmall(file)
	if errors.Is(err, fs.ErrNotExist) {
		return list, nil
	}
	if err == nil {
		err = json.Unmarshal(data, list)
	}
	if err != nil {
		return nil, fmt.Errorf("the texts allowed on this machine cannot be read; delete %s to allow them again: %w", file, reason(err))
	}
	return list, nil
}

// nameOf is the path of file in the plan repo, or its last part when it is somewhere else.
func (c *Clone) nameOf(file string) string {
	root, rootErr := filepath.EvalSymlinks(c.Root)
	abs, err := filepath.Abs(file)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if rootErr == nil && err == nil {
		if rel, err := filepath.Rel(root, abs); err == nil && filepath.IsLocal(rel) {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.Base(file)
}

// AllowSecrets asks a person about each text in file that the scan takes for a secret, and remembers on this
// machine the ones that are none. file is any file, also outside the clone. It returns how many were allowed.
// ask is nil when no person is there.
func (c *Clone) AllowSecrets(ctx context.Context, file string, ask Ask) (int, error) {
	if ask == nil {
		return 0, errors.New("only a person can say that a text is no secret: open a terminal yourself, outside any agent session, and run the command there")
	}
	tokens, err := storedTokens()
	if err != nil {
		return 0, err
	}
	st, err := os.Stat(file)
	if err != nil {
		return 0, err
	}
	if !st.Mode().IsRegular() || st.Size() > maxFileSize {
		return 0, fmt.Errorf("%s must be a regular file of at most %d MiB", file, maxFileSize>>20)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return 0, err
	}
	have, err := c.allowedSecrets()
	if err != nil {
		return 0, err
	}
	var yes []secretscan.Match
	asked := map[secretscan.Match]bool{}
	found := scanFile(c.nameOf(file), data, tokens)
	found = append(found, morePRDSecrets(file, data, found)...) // the text of a refused command may be in any file
	for _, m := range found {
		if m.Kind == secretscan.TokenKind {
			return 0, fmt.Errorf("line %d of the file holds a credential that agi stores on this machine; that cannot be allowed, so take it out", m.Line)
		}
		key := secretscan.Match{Kind: m.Kind, Text: m.Text}
		if have.has(m) || asked[key] {
			continue
		}
		asked[key] = true
		where := fmt.Sprintf("Line %d of the file", m.Line)
		if m.Line == 0 {
			where = "The name of the file"
		}
		ok, err := ask(fmt.Sprintf("%s holds what looks like a %s. agi does not show it: look at it in an editor.\n"+
			"If you allow it, everyone who can read the plan repo %s can read it, for good.\nIs it NOT a secret?", where, m.Kind, c.Key))
		if err != nil {
			return 0, err
		}
		if ok {
			yes = append(yes, m)
		}
	}
	if len(asked) > 0 && len(yes) == 0 {
		return 0, errors.New("nothing was allowed")
	}
	if len(yes) == 0 {
		return 0, nil
	}
	// The lock is not held while a person thinks.
	_, unlock, err := c.Lock(ctx)
	if err != nil {
		return 0, err
	}
	defer unlock()
	list, err := c.allowedSecrets()
	if err != nil {
		return 0, err
	}
	list.Salt = cmp.Or(list.Salt, rand.Text())
	for _, m := range yes {
		list.Hashes = appendNew(list.Hashes, list.hash(m))
	}
	out, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return 0, err
	}
	return len(yes), writeWhole(filepath.Join(c.Home, allowedFile), append(out, '\n'))
}
