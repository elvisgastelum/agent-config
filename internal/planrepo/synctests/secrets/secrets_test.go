package secrets_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/credentials"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// In parts, so that no scanner takes this file for a leak.
var (
	token = "gh" + "p_" + strings.Repeat("Zq9x", 9)
	other = "gl" + "pat-" + strings.Repeat("Yw8v", 5)
)

const record = Plan + "tickets/T2.json"

// history is everything that the remote has.
func history(r *Repo) string {
	return r.A.Git("--git-dir="+r.Remote, "log", "--all", "-p", "--format=fuller")
}

// blocked runs one command and checks that nothing was shared, and that no message has a secret.
func blocked(t *testing.T, r *Repo, m *Machine, work func(), parts ...string) string {
	t.Helper()
	was := history(r)
	said := m.Command(false, work)
	Contains(t, said, parts...)
	if history(r) != was {
		t.Error("something was pushed")
	}
	silent(t, said)
	return said
}

func silent(t *testing.T, said string) {
	t.Helper()
	if strings.Contains(said, token) || strings.Contains(said, other) {
		t.Errorf("a message has the secret: %s", said)
	}
}

func TestSecretBlocksTheCommit(t *testing.T) {
	r, a, b := Machines(t)
	page := "sprints/roadmap.md"
	head := a.Git("rev-parse", "HEAD")
	blocked(t, r, a, func() {
		a.Write(Body, Lines+"key "+token+"\n")
		a.Write(page, "Authorization: Bearer abcdefgh12345678\n"+Lines)
		a.Write(record, "{\"title\":\"a "+other+"\"}\n")
		a.Write(Plan+"tickets/T3.json", "{}\n")
	}, "secret scan: ", a.C.Root, Body+" (line 8: GitHub token)", page+" (line 1: Authorization header value, line 1: Bearer token)", record+" (line 1: GitLab token)", "allow-secret")
	if a.Git("rev-parse", "HEAD") != head || !strings.Contains(a.Read(Body), token) {
		t.Error("a commit was made, or the text is gone")
	}
	if out := a.Git("cat-file", "--batch-check", "--batch-all-objects"); strings.Contains(out, a.Git("hash-object", a.Path(Body))) {
		t.Error("git has the text")
	}
	// The next command says it again, and names only what is left.
	a.Write(Body, Lines)
	a.Write(page, Lines)
	if said := blocked(t, r, a, nil, record); strings.Contains(said, Body) {
		t.Errorf("names a file that is settled: %s", said)
	}
	a.Write(record, "{\"title\":\"a\"}\n")
	a.Quiet(nil)
	b.Quiet(nil)
	if b.Read(record) == "" || b.Read(Plan+"tickets/T3.json") == "" {
		t.Error("the changes did not arrive")
	}
}

func TestUnknownFileIsNotStaged(t *testing.T) {
	r, a, _ := Machines(t)
	a.Write("notes.txt", "mine\n")
	a.Write(Plan+"tickets/"+token+".txt", token)
	said := a.Command(false, func() { a.Write(Body, Lines+"more\n") })
	Contains(t, said, "notes.txt is not a file that agi shares")
	if strings.Contains(history(r), "notes.txt") || strings.Contains(history(r), token) || a.Git("ls-files", "notes.txt") != "" {
		t.Error("an unknown file was shared or staged")
	}
	Contains(t, history(r), "+more")
	if shown := planrepo.Redact(said); strings.Contains(shown, token) || !strings.Contains(shown, "[redacted]") {
		t.Errorf("Redact left %q", shown)
	}
}

func TestSecretInAFileName(t *testing.T) {
	r, a, _ := Machines(t)
	name := Plan + "tickets/" + token + ".json"
	blocked(t, r, a, func() { a.Write(name, "{}\n") }, Plan+"tickets/[redacted].json (in its name: GitHub token)")
	if err := os.Rename(a.Path(name), a.Path(record)); err != nil { // nobody has it, so it may be renamed by hand
		t.Fatal(err)
	}
	a.Quiet(nil)
	// The name of a record is escaped, which can hide the text from the patterns.
	blocked(t, r, a, func() { a.Write(Plan+"tickets/bearer%20abcdefgh12345678.json", "{}\n") }, "tickets/[redacted] (in its name: Bearer token)")
	if err := os.Remove(a.Path(Plan + "tickets/bearer%20abcdefgh12345678.json")); err != nil {
		t.Fatal(err)
	}
	dir := "prds/bearer%20abcdefgh12345678/"
	a.Write(dir+"x.md", "text")
	a.Git("add", dir)
	blocked(t, r, a, nil, "prds/[redacted]/x.md (in its name: Bearer token)")
	a.Git("rm", "-q", "-r", "-f", dir)
	odd := Plan + "tickets/a%5Cn" + token + ".json"
	blocked(t, r, a, func() { a.Write(odd, "{}\n") }, "tickets/[redacted] (in its name: GitHub token)")
	if err := os.Remove(a.Path(odd)); err != nil {
		t.Fatal(err)
	}
	// Every message about a file goes through Redact.
	for _, name := range []string{odd, Plan + "tickets/bearer%20abcdefgh12345678.json"} {
		a.Write(name, "{")
		said := planrepo.Redact(a.Command(false, nil))
		silent(t, said)
		Contains(t, said, "plan repo git.example.com/team/plans: "+Plan+"tickets/[redacted] is not valid JSON")
		if strings.Contains(said, "abcdefgh") {
			t.Error(said)
		}
		if err := os.Remove(a.Path(name)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSecretInAMergedText(t *testing.T) {
	r, a, b := Machines(t)
	b.Quiet(nil)
	// Two harmless changes with an empty line between them make a header with a value.
	base := "one\n\ntwo\nthree\n"
	a.Quiet(func() { a.Write(Body, base) })
	b.Quiet(nil)
	mine := "one\n\nabcdefgh12345678\nthree\n"
	Both(a, b, Body, "Authorization:\n\ntwo\nthree\n", mine)
	blocked(t, r, b, nil, "secret scan: ", Body+" (line 1: Authorization header value), which is not in your file")
	if b.Read(Body) != mine {
		t.Error("the text of this machine changed")
	}
	b.Write(Body, "one\n\nchecked\nthree\n")
	b.Quiet(nil)
	Contains(t, b.Read(Body), "Authorization:\n\nchecked")
}

func TestSecretInCommitsMadeByHand(t *testing.T) {
	r, a, _ := Machines(t)
	a.Write(Body, Lines+token+"\n")
	a.Git("commit", "-q", "-a", "-m", "by hand")
	blocked(t, r, a, nil, Body+" (line 8: GitHub token)")
	a.Write(Body, Lines+"more\n")
	a.Quiet(nil)

	// The message of a commit is shared too.
	a.Write(Body, Lines+"again\n")
	a.Git("commit", "-q", "-a", "-m", "use "+token, "-m", "and more")
	a.Quiet(nil)
	Contains(t, history(r), "+again")
	a.Write(Body, Lines+"harmless\n")
	a.Git("commit", "-q", "-a", "-m", "a harmless message")
	a.Quiet(nil)
	Contains(t, history(r), "a harmless message")
	if strings.Contains(history(r), token) {
		t.Error("the secret is in the history of the remote")
	}
}

// TestSecretInAWidePage: Windows PowerShell writes UTF-16, and a page may hold any bytes.
func TestSecretInAWidePage(t *testing.T) {
	r, a, _ := Machines(t)
	blocked(t, r, a, func() {
		a.Write("sprints/roadmap.md", "\xff\xfe"+strings.Join(strings.Split(token, ""), "\x00")+"\x00")
	}, "sprints/roadmap.md (line 1: GitHub token)")
}

// TestSecretThatIsShared: what the file has in the plan repo already stops nobody, and a new one does.
func TestSecretThatIsShared(t *testing.T) {
	r, a, b := Machines(t)
	Upstream(r, func(git func(args ...string)) {
		r.A.Write(Body, Lines+token+"\n")
		git("commit", "-q", "-a", "-m", "by hand")
	})
	a.Quiet(nil)
	a.Quiet(func() { a.Write(Body, "zero\n"+a.Read(Body)) })
	b.Quiet(nil)
	Contains(t, b.Read(Body), "zero", token)
	Both(a, b, Body, "first\n"+a.Read(Body), b.Read(Body)+"last\n")
	b.Quiet(nil)
	text := b.Read(Body)
	blocked(t, r, b, func() { b.Write(record, "{\"title\":\""+token+"\"}\n") }, record)
	b.Write(record, "{}\n")
	blocked(t, r, b, func() { b.Write(Body, text+other+"\n") }, Body+" (line 12: GitLab token)")
	b.Write(Body, strings.Replace(text, token+"\n", "", 1))
	b.Quiet(nil)
}

func TestStoredCredential(t *testing.T) {
	r, a, _ := Machines(t)
	a.M.Use()
	store := credentials.ForPaths(paths.FromOS())
	mine := "no-known-shape"
	if err := store.Set("https://kaneo.example.com", mine); err != nil {
		t.Fatal(err)
	}
	if said := blocked(t, r, a, func() { a.Write(Body, mine) }, "a stored agi credential"); strings.Contains(said, mine) {
		t.Error("a message has the credential")
	}
	if _, err := a.C.AllowSecrets(t.Context(), a.Path(Body), Yes); err == nil || !strings.Contains(err.Error(), "cannot be allowed") {
		t.Errorf("err = %v", err)
	}
	a.Write(Body, Lines+"more\n")
	WriteText(t, store.Path(), "{"+mine, 0o600)
	if said := blocked(t, r, a, nil, "secret scan: ", store.Path()); strings.Contains(said, mine) {
		t.Error("a message has the credential")
	}
}

func TestAllowSecrets(t *testing.T) {
	r, a, b := Machines(t)
	example := "Authorization: required-for-oauth2-login"
	file := a.Path(Body)
	blocked(t, r, a, func() { a.Write(Body, Lines+example+"\n"+token+"\n") }, Body)
	if _, err := a.C.AllowSecrets(t.Context(), file, nil); err == nil || !strings.Contains(err.Error(), "only a person") {
		t.Errorf("without a person: %v", err)
	}
	var asked []string
	answer := func(yes bool) planrepo.Ask {
		return func(q string) (bool, error) {
			silent(t, q)
			asked = append(asked, q)
			return yes && strings.Contains(q, "Authorization"), nil
		}
	}
	if n, err := a.C.AllowSecrets(t.Context(), file, answer(false)); n != 0 || err == nil {
		t.Errorf("a person said no: %d, %v", n, err)
	}
	broken := func(string) (bool, error) { return false, errors.New("closed") }
	if _, err := a.C.AllowSecrets(t.Context(), file, broken); err == nil {
		t.Error("no answer counts as one")
	}
	asked = nil
	if n, err := a.C.AllowSecrets(t.Context(), file, answer(true)); n != 1 || err != nil || len(asked) != 2 {
		t.Errorf("allowed %d, %v, asked %q", n, err, asked)
	}
	Contains(t, asked[0], "Line 8 of the file", "Authorization header value")
	kept := ReadText(t, filepath.Join(a.C.Home, "allowed-secrets.json"))
	if strings.Contains(kept, "oauth2") || strings.Contains(kept, token) {
		t.Errorf("the file has the text: %s", kept)
	}
	// The other one still counts, and the allowed one does in every file.
	if said := blocked(t, r, a, nil, Body+" (line 9: GitHub token)"); strings.Contains(said, "header") {
		t.Error(said)
	}
	a.Write(Body, Lines+example+"\n")
	a.Write(record, "{\"title\":\""+example+"\"}\n")
	a.Quiet(nil)
	// The other machine allowed nothing, and works on the shared files as usual.
	b.Quiet(nil)
	b.Quiet(func() { b.Write(Body, "zero\n"+b.Read(Body)) })

	if n, err := a.C.AllowSecrets(t.Context(), a.Path(record), answer(false)); n != 0 || err != nil {
		t.Errorf("nothing to ask: %d, %v", n, err)
	}
	a.M.Use()
	WriteText(t, filepath.Join(a.C.Home, "allowed-secrets.json"), "{", 0o600)
	blocked(t, r, a, func() { a.Write(Body, token) }, "delete "+filepath.Join(a.C.Home, "allowed-secrets.json"))
}

// TestAllowedFolderName: the file that the message names is enough to allow the name of its folder.
func TestAllowedFolderName(t *testing.T) {
	r, a, _ := Machines(t)
	page := "prds/sk-learn-2-migration-for-models/x.md"
	a.Write(page, "text")
	a.Git("add", page)
	blocked(t, r, a, nil, "prds/[redacted]/x.md (in its name: sk- API key (OpenAI, Anthropic))")
	if n, err := a.C.AllowSecrets(t.Context(), a.Path(page), Yes); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	a.Quiet(nil)
}

// TestAllowedKeyExample: to allow the first line of a key in a sentence allows no key.
func TestAllowedKeyExample(t *testing.T) {
	r, a, _ := Machines(t)
	header := "-----BEGIN " + "PRIVATE KEY-----"
	blocked(t, r, a, func() { a.Write(Body, "The file starts with "+header+" and "+Lines) }, Body)
	if n, err := a.C.AllowSecrets(t.Context(), a.Path(Body), Yes); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	a.Quiet(nil)
	a.Quiet(func() { a.Write(Body, "The file starts with "+header+", then the key.\n") })
	blocked(t, r, a, func() { a.Write(Body, a.Read(Body)+header+"\n"+strings.Repeat("MIIa1", 12)+"\n") }, Body+" (line 2: private key block)")
}

func TestCheckWrite(t *testing.T) {
	_, a, _ := Machines(t)
	a.M.Use()
	dir := a.Path(strings.TrimSuffix(Plan, "/"))
	was := map[string][]byte{"tickets/T1.md": []byte("old " + token)}
	if err := a.C.CheckWrite(dir, map[string][]byte{"tickets/T1.md": []byte("new " + token), "tickets/T2.json": []byte("{}")}, was); err != nil {
		t.Errorf("a text that the file has: %v", err)
	}
	err := a.C.CheckWrite(dir, map[string][]byte{"tickets/T1.md": []byte(other), "progress/events/E1.json": []byte("\n" + token)}, was)
	var stop *planrepo.SecretError
	if !errors.As(err, &stop) || !stop.Write || len(stop.Files) != 2 {
		t.Fatalf("err = %v", err)
	}
	Contains(t, err.Error(), "wrote nothing", Plan+"progress/events/E1.json (line 2: GitHub token)", Body+" (line 1: GitLab token)")
	silent(t, err.Error())
}

// TestManyFiles: every blocked file counts, and the scan of a first import is a small part of its sync.
func TestManyFiles(t *testing.T) {
	r, a, _ := Machines(t)
	said := blocked(t, r, a, func() {
		for i := range 60 {
			a.Write(fmt.Sprintf("%stickets/N%02d.json", Plan, i), "{\"a\":\""+token+"\"}\n")
		}
	}, "tickets/N00.json", "tickets/N49.json", "and 10 more files")
	if strings.Contains(said, "N50") {
		t.Error("the message has no limit")
	}
	began := time.Now()
	files := map[string][]byte{}
	text := []byte("{\"title\":\"" + strings.Repeat("The task-list asks for a private page, see risk-notes. ", 20) + "\"}\n")
	for i := range 10000 {
		files[fmt.Sprintf("tickets/%d.json", i)] = text
	}
	if err := a.C.CheckWrite(a.C.Plans, files, nil); err != nil {
		t.Error(err)
	}
	t.Logf("10,000 files of %d bytes in %s", len(text), time.Since(began).Round(time.Millisecond))
}
