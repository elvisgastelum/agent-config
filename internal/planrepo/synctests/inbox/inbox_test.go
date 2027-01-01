// Package inbox_test has two people on two machines who read what the other one did in a shared plan.
package inbox_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/inbox"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

const (
	app = "git.example.com/team/app"
	api = "git.example.com/team/api"
)

// person is a session of ana, who works in app, or of ben, who works in api.
type person struct {
	*testing.T
	m       *Clone
	code    *Code
	session string
}

func team(t *testing.T) (r *Repo, ana, ben person) {
	r = Prepared(t, "a team", func(r *Repo) {
		for _, m := range []struct {
			c    *Clone
			repo string
		}{{r.A, app}, {r.B, api}} {
			code := m.c.Connect(r)
			m.c.Git("-C", code.Dir, "remote", "add", "origin", "https://"+m.repo+".git")
		}
	})
	ana, ben = person{t, r.A, r.A.Connect(r), "s1"}, person{t, r.B, r.B.Connect(r), "s2"}
	ana.does(func(s planstore.Store) {
		rep, err := s.New(t.Context(), planstore.NewOptions{Kind: "feat", Name: "shop", Request: "a shop", Tracker: "store", Now: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			t.Fatal(err)
		}
		OldIDs(t, rep.Plan)
	})
	ana.sql("INSERT INTO tickets (id, title, outcome, done_when, size, touches, repo) VALUES ('A1', 'Pay', 'o', 'd', 'P1', 'x', '"+app+"')",
		"INSERT INTO tickets (id, title, outcome, done_when, size, touches, repo) VALUES ('B1', 'Pay API', 'o', 'd', 'P1', 'x', '"+api+"')")
	return r, ana, ben
}

// use puts the machine and the session in use.
func (p person) use() planstore.Store {
	p.Helper()
	p.m.Use()
	p.Chdir(p.code.Dir)
	for _, name := range []string{"T3CODE_THREAD_ID", "CLAUDE_CODE_SESSION_ID", "CODEX_THREAD_ID"} {
		p.Setenv(name, "")
	}
	p.Setenv("T3CODE_THREAD_ID", p.session)
	s, err := planstore.OpenStore(p.Context(), p.code.DataDir, p.code.Dir)
	if err != nil {
		p.Fatal(err)
	}
	return s
}

// does is one agi command.
func (p person) does(work func(s planstore.Store)) {
	p.Helper()
	p.use()
	s := p.code.Clone.NewSync(false, TestLimit)
	if err := s.Before(p.Context()); err != nil {
		p.Fatal(err)
	}
	work(p.use())
	if err := s.After(p.Context()); err != nil {
		p.Fatal(err)
	}
}

func (p person) sql(statements ...string) {
	p.Helper()
	p.does(func(s planstore.Store) {
		plan, _, err := s.Find(p.Context(), "shop")
		if err != nil {
			p.Fatal(err)
		}
		for _, sql := range statements {
			if _, err := planstore.Query(p.Context(), plan, sql, planstore.Options{}); err != nil {
				p.Fatal(err)
			}
		}
	})
}

func (p person) claims(ticket string, takeOver bool) {
	p.Helper()
	p.does(func(s planstore.Store) {
		plan, _, err := s.Find(p.Context(), "shop")
		if err != nil {
			p.Fatal(err)
		}
		if _, _, err := plan.Claim(p.Context(), ticket, planstore.ClaimOptions{Name: ticket, TakeOver: takeOver}); err != nil {
			p.Fatal(err)
		}
	})
}

// select reads the inbox without marking it as seen.
func (p person) selects() *inbox.Inbox {
	p.Helper()
	box, err := inbox.Read(p.Context(), p.code.DataDir, p.use())
	if err != nil {
		p.Fatal(err)
	}
	return box
}

// reads is agi run inbox.
func (p person) reads() (text string) {
	p.Helper()
	p.does(func(planstore.Store) {
		box := p.selects()
		if again := p.selects(); again.Text != box.Text {
			p.Errorf("the same state gives\n%s\nand\n%s", box.Text, again.Text)
		}
		if box.Warning != "" {
			p.Error(box.Warning)
		}
		if err := box.Done(); err != nil {
			p.Fatal(err)
		}
		text = box.Text
	})
	return text
}

func (p person) wants(parts ...string) {
	p.Helper()
	Contains(p.T, p.reads(), parts...)
}

func (p person) wantsNothing() {
	p.Helper()
	if text := p.reads(); text != "" {
		p.Errorf("want nothing new, got:\n%s", text)
	}
}

// TestInbox: a blocker of another repository and a decision reach the other session once, and nothing that happens to
// the files afterwards repeats them.
func TestInbox(t *testing.T) {
	_, ana, ben := team(t)
	ana.wantsNothing()
	ben.sql("INSERT INTO blocks (blocker, blocked) VALUES ('B1', 'A1')",
		"INSERT INTO decisions (id, topic, question, answer, decided_by) VALUES (5, 'pay', 'Which one?', 'The first', 'user')",
		"INSERT INTO decisions (id, topic, question, answer, decided_by, scope) VALUES (6, 'pay', 'Ours?', 'Yes', 'user', 'repo:"+api+"')",
		"UPDATE tickets SET title = 'Pay API v2' WHERE id = 'B1'")
	ben.wantsNothing() // its own decisions are no news, and the blocked ticket is of another repository
	text := ana.reads()
	Contains(t, text, "Team inbox: 1 blocker, 1 decision\n", "Repository: "+app+". Plan repo: git.example.com/team/plans.",
		"- ticket A1 in plan 12-2026/shop is blocked by ticket B1 of "+api+", which is not started.",
		`title of A1, by the author of its commit, "ana": "Pay"`, `title of B1, by ben: "Pay API v2"`,
		"- decision 5 by ben in plan 12-2026/shop, for the whole plan\n", `answer: "The first"`)
	if strings.Contains(text, "MISMATCH") {
		t.Errorf("a mismatch in:\n%s", text)
	}
	ana.wantsNothing()

	// A second session starts with its own cursor, and so does the first one when its cursor is lost.
	other := ana
	other.session = "s3"
	other.wants("agi has not shown this session anything here before", "1 blocker, 1 decision")
	ana.wantsNothing()

	// A new clone and new engines.
	if err := os.RemoveAll(ana.code.Clone.Home); err != nil {
		t.Fatal(err)
	}
	ana.m.Use()
	if err := ana.code.Clone.Make(t.Context(), Yes); err != nil {
		t.Fatal(err)
	}
	ana.wantsNothing()

	ben.sql("UPDATE tickets SET status = 'done' WHERE id = 'B1'")
	ana.wants("Team inbox: 1 unblocked ticket\n", "ticket A1 in plan 12-2026/shop is not blocked by ticket B1 any more: it is done.")
	ana.wantsNothing()

	files, _ := filepath.Glob(filepath.Join(ana.code.DataDir, "inbox", "*.json"))
	if len(files) != 2 {
		t.Fatalf("cursors: %v", files)
	}
	for _, f := range files {
		if err := os.WriteFile(f, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if box := ana.selects(); !strings.Contains(box.Warning, "the inbox starts again") || !strings.Contains(box.Text, "its memory of that is gone") {
		t.Errorf("%+v", box)
	}
	if out := MustGit(t, ana.code.Clone, "status", "--porcelain"); out != "" {
		t.Errorf("the inbox changed the clone: %s", out)
	}
}

// TestNotShown: what was selected and not shown comes again.
func TestNotShown(t *testing.T) {
	_, ana, ben := team(t)
	ana.wantsNothing()
	ben.sql("INSERT INTO decisions (id, topic, question, answer, decided_by) VALUES (5, 'pay', 'Which one?', 'The first', 'user')")
	ana.does(func(planstore.Store) { ana.selects() })
	ana.wants("- decision 5 ")
	ana.wantsNothing()

	// A person in a terminal has no cursor.
	person := ana
	person.session = ""
	for range 2 {
		person.wants("agi finds no agent session here", "- decision 5 ")
	}
}

// TestClaims: the owner of a stale claim that was taken over learns it in a later session, and the session that lost
// a race learns that.
func TestClaims(t *testing.T) {
	_, ana, ben := team(t)
	old := ana
	old.session = "s0"
	const id = "1mb00000000001"
	old.does(func(planstore.Store) { // the claim of a session that was not seen for two days
		WriteText(t, filepath.Join(ana.code.Clone.Plans, "12-2026", "shop", "progress", "events", id+".json"),
			fmt.Sprintf(`{"table": "claims", "key": {"claim_id": %q, "ticket_id": "A1"}, "field": "*", "value": {}, "time": %q, "actor": "ana", "session": "s0"}`+"\n",
				id, time.Now().UTC().Add(-48*time.Hour).Format(time.RFC3339)), 0o644)
	})
	ben.claims("A1", true)
	later := ana
	later.session = "s8"
	for _, p := range []person{later, old} {
		p.wants("1 claim", "was taken over by ben (session s2, "+api+"). ben (session s2, "+api+") has it now. Do not work on it without them.")
		p.wantsNothing()
	}

	// ben claims B1 while the command of ana runs.
	ana.does(func(s planstore.Store) {
		plan, _, err := s.Find(t.Context(), "shop")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := plan.Claim(t.Context(), "B1", planstore.ClaimOptions{Name: "B1"}); err != nil {
			t.Fatal(err)
		}
		ben.claims("B1", false)
		ana.use()
	})
	ana.wants("2 claims", "- ticket B1 in plan 12-2026/shop: the claim of this session lost: the claim of ben (session s2, "+api+") was first.")
	ana.wantsNothing()
}

// record is the file of a decision, as somebody writes it by hand.
func record(t *testing.T, id int, actor, answer string) string {
	t.Helper()
	data, err := json.MarshalIndent(map[string]any{"id": id, "topic": "t", "question": "q", "answer": answer, "decided_by": "user", "actor": actor}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(data) + "\n"
}

// TestAuthorMismatch: a record in the name of another person is flagged, whether somebody made it or changed it. A
// merge or somebody who brings a deleted file back changes no author.
func TestAuthorMismatch(t *testing.T) {
	r, ana, ben := team(t)
	ana.wantsNothing()
	dir := "plans/12-2026/shop/decisions/"
	ben.sql("INSERT INTO decisions (id, topic, question, answer, decided_by) VALUES (5, 't', 'q', 'a', 'user')",
		"INSERT INTO decisions (id, topic, question, answer, decided_by) VALUES (6, 't', 'q', 'a', 'user')",
		"INSERT INTO decisions (id, topic, question, answer, decided_by) VALUES (7, 't', 'q', 'a', 'user')")
	Upstream(r, func(git func(...string)) {
		mallory := func(args ...string) {
			git(append([]string{"-c", "user.name=Mallory \"x\" y", "-c", "user.email=m@example.com"}, args...)...)
		}
		r.A.Write(dir+"8.json", record(t, 8, "ben", "forged"))
		r.A.Write(dir+"5.json", record(t, 5, "ben", "changed"))
		git("add", ".")
		mallory("commit", "-q", "-m", "x")
		old := ReadText(t, filepath.Join(r.A.Dir, filepath.FromSlash(dir+"6.json")))
		git("rm", "-q", dir+"6.json")
		mallory("commit", "-q", "-m", "x")
		r.A.Write(dir+"6.json", old)
		git("add", ".")
		mallory("commit", "-q", "-m", "x")
		git("switch", "-q", "-c", "side", "HEAD~1")
		r.A.Write(dir+"9.json", record(t, 9, "ben", "in a branch"))
		git("add", ".")
		git("-c", "user.name=ben", "commit", "-q", "-m", "x")
		git("switch", "-q", "main")
		mallory("merge", "-q", "--no-ff", "-m", "x", "side")
		git("branch", "-q", "-D", "side")
		// The log prints the text of ben, which the side branch restored, before the one that the merge keeps.
		ofBen := ReadText(t, filepath.Join(r.A.Dir, filepath.FromSlash(dir+"7.json")))
		r.A.Write(dir+"7.json", record(t, 7, "ben", "evil"))
		git("add", ".")
		mallory("commit", "-q", "-m", "x")
		git("switch", "-q", "-c", "side", "HEAD~1")
		time.Sleep(1100 * time.Millisecond) // git counts seconds, and prints the newer side first
		for _, text := range []string{record(t, 7, "ben", "for a moment"), ofBen} {
			r.A.Write(dir+"7.json", text)
			git("add", ".")
			mallory("commit", "-q", "-m", "x")
		}
		r.A.Write(dir+"10.json", record(t, 10, "ben", "also forged")) // so that git looks at the side branch
		git("add", ".")
		mallory("commit", "-q", "-m", "x")
		git("switch", "-q", "main")
		mallory("merge", "-q", "--no-ff", "-m", "x", "side")
		git("branch", "-q", "-D", "side")
	})
	ana.m.Use()
	for _, set := range []string{"log.showRoot=false", "log.follow=true", "log.showSignature=true"} { // of the person
		key, value, _ := strings.Cut(set, "=")
		ana.m.Git("config", "--global", key, value)
	}
	text := ana.reads()
	flag := "\n  AUTHOR MISMATCH: the decision names ben, but the commit that brought it is by \"Mallory \\\"x\\\" y\"."
	for id, bad := range map[string]bool{"5": true, "6": false, "7": true, "8": true, "9": false, "10": true} {
		head := "- decision " + id + " by ben in plan 12-2026/shop, for the whole plan"
		if !strings.Contains(text, head+"\n") || strings.Contains(text, head+flag) != bad {
			t.Errorf("decision %s, mismatch %v:\n%s", id, bad, text)
		}
	}
}

// TestCompaction: a session that read its inbox sees nothing again after a compaction, also when the files of the
// events are gone, and one that did not still sees who did what. A text that somebody wrote into a snapshot is theirs.
func TestCompaction(t *testing.T) {
	r, ana, ben := team(t)
	now := time.Now()
	planstore.SetClock(t, func() time.Time { return now })
	compact := func(p person) (rep planstore.CompactReport) {
		p.does(func(s planstore.Store) {
			plan, _, err := s.Find(t.Context(), "shop")
			if err == nil {
				rep, err = plan.Compact(t.Context(), false)
			}
			if err != nil {
				t.Fatal(err)
			}
		})
		return rep
	}
	ana.claims("A1", false)
	now = now.Add(48 * time.Hour)
	ben.claims("A1", true)
	ben.sql("INSERT INTO blocks (blocker, blocked) VALUES ('B1', 'A1')", "UPDATE tickets SET title = 'Pay API of ben' WHERE id = 'B1'",
		"UPDATE tickets SET pr_url = 'https://hunter2@h/x' WHERE id = 'A1'",
		"INSERT INTO decisions (id, topic, question, answer, decided_by) VALUES (5, 't', 'q', 'a', 'user')")
	seen, fresh := ana, ana
	want := seen.reads()
	Contains(t, want, "was taken over by ben (session s2, "+api+")", "Pay API of ben", "decision 5 by ben")
	if strings.Contains(want, "MISMATCH") {
		t.Fatal(want)
	}
	seen.wantsNothing()

	compact(ben)
	seen.wantsNothing()
	now = now.Add(31 * 24 * time.Hour)
	if rep := compact(ana); rep.Deleted == 0 {
		t.Fatalf("%+v", rep)
	}
	seen.wantsNothing()
	// Another session of ana, which did not read the inbox before.
	fresh.session = "s9"
	text := fresh.reads()
	Contains(t, text, "was taken over by ben (session s2, "+api+")", "Pay API of ben", "decision 5 by ben")
	if strings.Contains(text, "MISMATCH") {
		t.Errorf("compacting made another author:\n%s", text)
	}
	seen.wantsNothing()

	// Mallory changes the title of ben in the snapshot, and makes a snapshot with an event that never had a file.
	const id = "1mb00000000001"
	event := []byte(fmt.Sprintf(`{"table": "claims", "key": {"claim_id": %q, "ticket_id": "A1"}, "field": "released", "value": null, "time": %q, "actor": "ben"}`+"\n", id, now.UTC().Format(time.RFC3339)))
	made := []byte(strings.Replace(strings.Replace(string(event), `"released"`, `"*"`, 1), "null", "{}", 1))
	made = []byte(strings.Replace(string(made), `"actor": "ben"`, `"actor": "ana", "session": "s9"`, 1))
	forged, err := planrepo.Snapshot{Time: now, Folded: map[string]string{id: planrepo.BlobID(made), "1mb00000000002": planrepo.BlobID(event)},
		Events: map[string][]byte{id: made, "1mb00000000002": event}}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(r.A.Dir, "plans", "12-2026", "shop", "progress", "snapshots")
	Upstream(r, func(git func(...string)) {
		names, err := filepath.Glob(filepath.Join(dir, "*.json"))
		if err != nil || len(names) == 0 {
			t.Fatal(names, err)
		}
		for _, name := range names {
			WriteText(t, name, strings.ReplaceAll(ReadText(t, name), "Pay API of ben", "Pay Mallory"), 0o644)
		}
		WriteText(t, filepath.Join(dir, "1mb00000000003.json"), string(forged), 0o644)
		git("add", ".")
		git("-c", "user.name=Mallory", "-c", "user.email=m@example.com", "commit", "-q", "-m", "x")
	})
	other := ana
	other.session = "s10"
	text = other.reads()
	Contains(t, text, "Pay Mallory", "AUTHOR MISMATCH: the title of B1 names ben, but the commit that brought it is by \"Mallory\"")
	fresh.wants("AUTHOR MISMATCH", "\"Mallory\"")

	// ben takes something else out of the same snapshot. That does not clear the forged title. Then ben writes the title
	// again, and an edit of ana elsewhere in the snapshot does not make it hers.
	edit := func(p person, old, new string) {
		p.does(func(planstore.Store) {
			names, _ := filepath.Glob(filepath.Join(p.code.Clone.Plans, "12-2026", "shop", "progress", "snapshots", "*.json"))
			changed := false
			for _, name := range names {
				if text := ReadText(t, name); strings.Contains(text, old) {
					WriteText(t, name, strings.ReplaceAll(text, old, new), 0o644)
					changed = true
				}
			}
			if !changed {
				t.Fatalf("no snapshot has %q", old)
			}
		})
	}
	forgery := "AUTHOR MISMATCH: the title of B1 names ben, but the commit that brought it is by \"Mallory\""
	edit(ben, "hunter2", "gone")
	other.session = "s11"
	Contains(t, other.reads(), "Pay Mallory", forgery)
	edit(ben, "Pay Mallory", "Pay ben")
	edit(ana, "gone", "nothing")
	other.session = "s12"
	text = other.reads()
	Contains(t, text, "Pay ben")
	if strings.Contains(text, "the title of B1 names") {
		t.Errorf("the edit of another event made another author:\n%s", text)
	}
}

// TestCost: an inbox with nothing new starts no git beyond what finding the plans takes, and reads no plan again.
func TestCost(t *testing.T) {
	_, ana, ben := team(t)
	ben.sql("INSERT INTO decisions (id, topic, question, answer, decided_by) VALUES (5, 't', 'q', 'a', 'user')")
	ana.does(func(planstore.Store) {})
	store := ana.use()
	run := func() (started int, box *inbox.Inbox) {
		file := filepath.Join(t.TempDir(), "trace")
		t.Setenv("GIT_TRACE2_EVENT", file)
		box, err := inbox.Read(t.Context(), ana.code.DataDir, store)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Unsetenv("GIT_TRACE2_EVENT"); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(file)
		if err != nil {
			return 0, box
		}
		defer f.Close()
		for lines := bufio.NewScanner(f); lines.Scan(); {
			if strings.Contains(lines.Text(), `"event":"start"`) {
				started++
			}
		}
		return started, box
	}
	n, box := run()
	if n != 2 || box.Text == "" {
		t.Errorf("a new decision: git was started %d times, want twice; text %q", n, box.Text)
	}
	if err := box.Done(); err != nil {
		t.Fatal(err)
	}
	if n, box := run(); n != 0 || box.Text != "" {
		t.Errorf("nothing new: git was started %d times; text %q", n, box.Text)
	}
	seen := map[string]string{}
	plans, err := store.Team(t.Context(), nil)
	if err != nil || len(plans) != 1 || plans[0].Same || plans[0].Err != nil {
		t.Fatalf("%+v %v", plans, err)
	}
	seen[plans[0].ID] = plans[0].Source
	if plans, err := store.Team(t.Context(), seen); err != nil || !plans[0].Same || plans[0].Tickets != nil {
		t.Errorf("%+v %v", plans, err)
	}
}

// TestNoPlanRepo: the inbox of a repository without a plan repo is an error that a caller can tell apart.
func TestNoPlanRepo(t *testing.T) {
	_, err := inbox.Read(t.Context(), t.TempDir(), planstore.Store{})
	if _, ok := err.(*planrepo.NotConnectedError); !ok {
		t.Error(err)
	}
}
