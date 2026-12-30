package planstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	osexec "os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

const conflicted = "a\n<<<<<<< HEAD\nours\n=======\ntheirs\n>>>>>>> branch\nb\n"

// fenced is a body that shows a conflict and is none.
const fenced = "# How to\n\n```text\n" + conflicted + "```\n"

func bodyPath(p Plan, rel string) string { return filepath.Join(p.Dir, filepath.FromSlash(rel)) }

func setBody(t *testing.T, p Plan, table, id, text string) error {
	t.Helper()
	_, err := Query(context.Background(), p, "UPDATE "+table+" SET body = "+sqlText(text)+" WHERE id = '"+id+"'", Options{})
	return err
}

// asideFiles lists the body files that a query of p reports, and fails on anything else set aside.
func asideFiles(t *testing.T, p Plan) []string {
	t.Helper()
	var out []string
	for _, s := range mustQuery(t, p, "SELECT 1").SetAside {
		if s.File == "" || s.Why == "" || !strings.Contains(s.String(), s.File) {
			t.Errorf("set aside = %+v (%s), want a body file", s, s)
		}
		out = append(out, s.File)
	}
	return out
}

func TestBodyRoundTrip(t *testing.T) {
	t.Parallel()
	texts := map[string]string{
		"plain":            "# Title\n\nText.\n",
		"no final newline": "# Title\n\nText.",
		"empty":            "",
		"one newline":      "\n",
		"CRLF":             "# Title\r\n\r\nText.\r\n",
		"byte order mark":  "\ufeff# Title\n",
		"shell and SQL":    "It's `code`, \"$HOME\", $(id) and '' \\n % ; -- x\n",
		"heading":          "Title\n=======\n\n>>>>>>> quote\n",
		"fenced conflict":  fenced,
		"unicode":          "ñ 漢 🙂\u2028\n",
	}
	for _, fieldEvents := range []bool{false, true} {
		for name, text := range texts {
			t.Run(fmt.Sprintf("%s/%v", name, fieldEvents), func(t *testing.T) {
				p := textPlan(t)
				p.FieldEvents = fieldEvents
				mustQuery(t, p, "SELECT 1")
				before := snapshot(t, p.Dir)
				for _, r := range [][3]string{{"plan", "1", "plan.md"}, {"epics", "E1", "epics/E1.md"}, {"tickets", "T1", "tickets/T1.md"}} {
					if err := setBody(t, p, r[0], r[1], text); err != nil {
						t.Fatal(err)
					}
					if got := readFile(t, bodyPath(p, r[2])); got != text {
						t.Errorf("%s = %.80q, want %.80q", r[2], got, text)
					}
				}
				want := []string{"epics/E1.md", "plan.md", "tickets/T1.md"}
				if got := changedFiles(before, snapshot(t, p.Dir)); !reflect.DeepEqual(got, want) {
					t.Errorf("changed files = %v, want only the bodies", got)
				}
				hashesMatchFiles(t, p)
				removeEngine(t, p)
				before = snapshot(t, p.Dir)
				q := "SELECT p.body, e.body, t.body, (SELECT body FROM tickets WHERE id = 'T2') FROM plan p, epics e, tickets t WHERE e.id = 'E1' AND t.id = 'T1'"
				if got := mustQuery(t, p, q).Rows; !reflect.DeepEqual(got, [][]any{{text, text, text, nil}}) {
					t.Errorf("bodies after a rebuild = %.200q", fmt.Sprint(got))
				}
				mustQuery(t, p, "UPDATE tickets SET title = 'new' WHERE id = 'T1'")
				if got := changedFiles(before, snapshot(t, p.Dir)); len(got) != 1 || isBody(got[0]) {
					t.Errorf("a write to the title changed %v", got)
				}

				// A standalone export and the files written from it hold the same bytes.
				out := filepath.Join(t.TempDir(), "out.sqlite")
				if _, err := ExportPlan(context.Background(), p, out); err != nil {
					t.Fatal(err)
				}
				db, err := Open(out)
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				dir := t.TempDir()
				if _, err := WriteRecordDir(context.Background(), db, dir); err != nil {
					t.Fatal(err)
				}
				for _, rel := range want {
					if got := readFile(t, filepath.Join(dir, filepath.FromSlash(rel))); got != text {
						t.Errorf("%s from the export = %.80q", rel, got)
					}
				}
			})
		}
	}
}

// TestBodyFileIsPickedUp: a person or an agent writes the file itself.
func TestBodyFileIsPickedUp(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	mustQuery(t, p, "SELECT 1")
	q := "SELECT body FROM tickets WHERE id = 'T1'"
	for _, text := range []string{"one\n", strings.Repeat("0123456\n", maxBody/8), ""} {
		writeFile(t, bodyPath(p, "tickets/T1.md"), text)
		if got := one(t, p, q); got != text {
			t.Errorf("body = %.80v, want %.80q", got, text)
		}
	}
	if err := os.Remove(bodyPath(p, "tickets/T1.md")); err != nil {
		t.Fatal(err)
	}
	if got := one(t, p, q); got != nil {
		t.Errorf("body without a file = %v", got)
	}
	if got := extraIn(t, p); len(got) != 0 {
		t.Errorf("columns left: %v", got)
	}
}

func TestBodyFollowsItsRecord(t *testing.T) {
	t.Parallel()
	exists := func(p Plan, rel string) bool {
		_, err := os.Lstat(bodyPath(p, rel))
		return err == nil
	}
	t.Run("code repo", func(t *testing.T) {
		p := textPlan(t)
		mustQuery(t, p, addTicket("a/b", ", body", ", 'text'"))
		if got := readFile(t, bodyPath(p, "tickets/a%2Fb.md")); got != "text" {
			t.Errorf("body = %q", got)
		}
		mustQuery(t, p, "UPDATE tickets SET id = 'N2' WHERE id = 'a/b'")
		if exists(p, "tickets/a%2Fb.md") || readFile(t, bodyPath(p, "tickets/N2.md")) != "text" {
			t.Error("the body did not follow the new id")
		}
		mustQuery(t, p, "UPDATE tickets SET body = NULL WHERE id = 'N2'")
		if exists(p, "tickets/N2.md") || !exists(p, "tickets/N2.json") {
			t.Error("clearing the body did not remove just its file")
		}
		mustQuery(t, p, "UPDATE tickets SET body = 'again' WHERE id = 'N2'")
		mustQuery(t, p, "DELETE FROM tickets WHERE id = 'N2'")
		if exists(p, "tickets/N2.md") || exists(p, "tickets/N2.json") {
			t.Error("the deleted ticket left a file")
		}
		sameAfterRebuild(t, p)
	})
	t.Run("plan repo", func(t *testing.T) {
		p := eventPlan(t)
		mustQuery(t, p, addTicket("N1", ", body", ", 'text'"))
		mustQuery(t, p, "DELETE FROM tickets WHERE id = 'N1'")
		if got := readFile(t, bodyPath(p, "tickets/N1.md")); got != "text" {
			t.Errorf("body of the deleted ticket = %q, want it kept", got)
		}
		if got := asideFiles(t, p); len(got) != 0 {
			t.Errorf("set aside = %v", got)
		}
		// Nobody was shown the text of a deleted ticket, so a new one does not replace it.
		for _, q := range []string{addTicket("N1", "", ""), addTicket("N1", ", body", ", 'new'")} {
			if _, err := Query(context.Background(), p, q, Options{}); err == nil || !strings.Contains(err.Error(), "tickets/N1.md") {
				t.Errorf("%s: %v, want a refusal that names the file", q, err)
			}
		}
		mustQuery(t, p, addTicket("N1", ", body", ", 'text'"))
		if got := one(t, p, "SELECT body FROM tickets WHERE id = 'N1'"); got != "text" {
			t.Errorf("body = %v", got)
		}
		sameAfterRebuild(t, p)
	})
}

// TestBodySetAside: a file that cannot be a body is named, the rest of the plan works, and nothing
// writes over the file or leaves it without its record.
func TestBodySetAside(t *testing.T) {
	t.Parallel()
	file := func(text string) func(*testing.T, string) {
		return func(t *testing.T, path string) { writeFile(t, path, text) }
	}
	for name, tc := range map[string]struct {
		put func(*testing.T, string)
		why string
	}{
		"conflict":      {file(conflicted), "conflict marker"},
		"CRLF conflict": {file(strings.ReplaceAll(conflicted, "\n", "\r\n")), "conflict marker"},
		"NUL":           {file("a\x00b"), "NUL"},
		"UTF-16":        {file("\xff\xfea\x00"), "NUL"},
		"Latin-1":       {file("caf\xe9\n"), "UTF-8"},
		"too large":     {file(strings.Repeat("x", maxBody+1)), "larger than"},
		"folder":        {func(t *testing.T, path string) { writeFile(t, filepath.Join(path, "x"), "x") }, "regular file"},
		"symlink": {func(t *testing.T, path string) {
			target := filepath.Join(t.TempDir(), "secret")
			writeFile(t, target, "secret")
			if err := os.Symlink(target, path); err != nil {
				t.Skip(err)
			}
		}, "regular file"},
	} {
		for _, fieldEvents := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%v", name, fieldEvents), func(t *testing.T) {
				p := textPlan(t)
				p.FieldEvents = fieldEvents
				if err := setBody(t, p, "epics", "E1", "fine"); err != nil {
					t.Fatal(err)
				}
				tc.put(t, bodyPath(p, "tickets/T1.md"))
				for range 2 { // from the files, then from the engine
					res := mustQuery(t, p, "SELECT t.title, t.body, e.body FROM tickets t, epics e WHERE t.id = 'T1' AND e.id = 'E1'")
					if len(res.Rows) != 1 || res.Rows[0][0] == nil || res.Rows[0][1] != nil || res.Rows[0][2] != "fine" {
						t.Errorf("rows = %v", res.Rows)
					}
					if len(res.SetAside) != 1 || res.SetAside[0].File != "tickets/T1.md" || !strings.Contains(res.SetAside[0].String(), tc.why) {
						t.Errorf("set aside = %v, want T1.md and %q", res.SetAside, tc.why)
					}
				}
				before := snapshot(t, p.Dir)
				for _, q := range []string{"UPDATE tickets SET body = 'mine' WHERE id = 'T1'",
					"DELETE FROM tickets WHERE id = 'T1'", "UPDATE tickets SET id = 'T9' WHERE id = 'T1'"} {
					_, err := Query(context.Background(), p, q, Options{})
					if err == nil || (!strings.Contains(err.Error(), "T1.md") && !strings.Contains(err.Error(), "FOREIGN KEY")) {
						t.Errorf("%s: %v, want a refusal that names the file", q, err)
					}
				}
				if got := changedFiles(before, snapshot(t, p.Dir)); len(got) != 0 {
					t.Errorf("refused writes changed %v", got)
				}
				mustQuery(t, p, "UPDATE tickets SET title = 'other' WHERE id = 'T1'")
				mustQuery(t, p, "UPDATE epics SET body = 'better' WHERE id = 'E1'")
				for _, rel := range changedFiles(before, snapshot(t, p.Dir)) {
					if strings.HasPrefix(rel, "tickets/T1.md") {
						t.Errorf("a write changed %s", rel)
					}
				}
				if got := asideFiles(t, p); !reflect.DeepEqual(got, []string{"tickets/T1.md"}) {
					t.Errorf("set aside after a write = %v", got)
				}

				if err := os.RemoveAll(bodyPath(p, "tickets/T1.md")); err != nil {
					t.Fatal(err)
				}
				writeFile(t, bodyPath(p, "tickets/T1.md"), "resolved\n")
				if got := asideFiles(t, p); len(got) != 0 || one(t, p, "SELECT body FROM tickets WHERE id = 'T1'") != "resolved\n" {
					t.Errorf("set aside after the fix = %v", got)
				}
				sameAfterRebuild(t, p)
			})
		}
	}
}

// TestBodyDeleteOfAConflict: a ticket nothing refers to is not deleted either while its body is in
// conflict.
func TestBodyDeleteOfAConflict(t *testing.T) {
	t.Parallel()
	for _, p := range []Plan{textPlan(t), eventPlan(t)} {
		mustQuery(t, p, addTicket("N1", "", ""))
		writeFile(t, bodyPath(p, "tickets/N1.md"), conflicted)
		before := snapshot(t, p.Dir)
		for _, q := range []string{"DELETE FROM tickets WHERE id = 'N1'", "UPDATE tickets SET id = 'N2' WHERE id = 'N1'"} {
			if _, err := Query(context.Background(), p, q, Options{}); err == nil || !strings.Contains(err.Error(), "tickets/N1.md") {
				t.Errorf("%s: %v, want a refusal that names the file", q, err)
			}
		}
		if got := changedFiles(before, snapshot(t, p.Dir)); len(got) != 0 {
			t.Errorf("changed files = %v", got)
		}
	}
}

func TestBodyWithoutRecord(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	writeFile(t, bodyPath(p, "tickets/N1.md"), "early\n")
	writeFile(t, bodyPath(p, "epics/README.md"), "notes\n")
	lock := bodyPath(p, "tickets/.#T1.md") // what an editor makes
	if err := os.Symlink("nobody@host", lock); err != nil && runtime.GOOS != "windows" {
		t.Fatal(err)
	}
	want := []string{"epics/README.md", "tickets/N1.md"}
	if got := asideFiles(t, p); !reflect.DeepEqual(got, want) {
		t.Errorf("set aside = %v, want %v", got, want)
	}
	_ = os.Remove(lock)
	before := snapshot(t, p.Dir)
	for _, q := range []string{addTicket("N1", "", ""), addTicket("N1", ", body", ", 'mine'")} {
		if _, err := Query(context.Background(), p, q, Options{}); err == nil || !strings.Contains(err.Error(), "tickets/N1.md") {
			t.Errorf("%s: %v, want a refusal that names the file", q, err)
		}
	}
	mustQuery(t, p, addTicket("N2", "", ""))
	mustQuery(t, p, "DELETE FROM tickets WHERE id = 'N2'")
	mustQuery(t, p, "UPDATE epics SET title = 'x'")
	after := snapshot(t, p.Dir)
	for _, rel := range want {
		if !sameState(before[rel], after[rel]) {
			t.Errorf("%s changed", rel)
		}
	}
	if got := asideFiles(t, p); !reflect.DeepEqual(got, want) {
		t.Errorf("set aside after writes = %v, want %v", got, want)
	}
	// The record that arrives with a pull takes its body.
	writeFile(t, bodyPath(p, "tickets/N1.json"), strings.Replace(readFile(t, bodyPath(p, "tickets/T1.json")), `"T1"`, `"N1"`, 1))
	if got := one(t, p, "SELECT body FROM tickets WHERE id = 'N1'"); got != "early\n" {
		t.Errorf("body = %v", got)
	}
}

// TestBodyNamesThatDifferInCase: two files that are there already block no other write, and a new one is
// not written beside a name that is the same on Windows and macOS.
func TestBodyNamesThatDifferInCase(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	writeFile(t, bodyPath(p, "tickets/t1.md"), "small\n")
	if err := setBody(t, p, "tickets", "T1", "mine"); err == nil {
		t.Error("T1.md was written beside t1.md")
	}
	if _, err := os.Lstat(bodyPath(p, "tickets/T1.md")); err == nil {
		t.Skip("the file system ignores case")
	}
	writeFile(t, bodyPath(p, "tickets/T1.md"), "large\n")
	if got := asideFiles(t, p); !reflect.DeepEqual(got, []string{"tickets/t1.md"}) {
		t.Errorf("set aside = %v", got)
	}
	mustQuery(t, p, "UPDATE tickets SET title = 'x' WHERE id = 'T1'")
	if got := one(t, p, "SELECT body FROM tickets WHERE id = 'T1'"); got != "large\n" {
		t.Errorf("body = %v", got)
	}
}

// TestBodyTextIsRefused: agi writes no body that it would then set aside.
func TestBodyTextIsRefused(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	before := snapshot(t, p.Dir)
	for name, value := range map[string]string{
		"conflict": sqlText(conflicted), "NUL": "'a' || char(0)", "not UTF-8": "CAST(x'ff' AS TEXT)", "too large": fmt.Sprintf("zeroblob(%d)", maxBody+1),
		"larger": fmt.Sprintf("replace(hex(zeroblob(%d)), '00', 'x')", maxBody+1),
	} {
		_, err := Query(context.Background(), p, "UPDATE tickets SET body = "+value+" WHERE id = 'T1'", Options{})
		if err == nil || !strings.Contains(err.Error(), "tickets/T1.md") {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
	if got := changedFiles(before, snapshot(t, p.Dir)); len(got) != 0 {
		t.Errorf("changed files = %v", got)
	}
	writeFile(t, bodyPath(p, "tickets/T1.json"), strings.Replace(readFile(t, bodyPath(p, "tickets/T1.json")), "{", `{"body": "x",`, 1))
	if _, err := Query(context.Background(), p, "SELECT 1", Options{}); err == nil || !strings.Contains(err.Error(), "tickets/T1.md") {
		t.Errorf("a body in the JSON file: %v, want a refusal", err)
	}
}

func TestHasConflictMarkers(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{
		conflicted:                      true,
		"<<<<<<< HEAD":                  true,
		"<<<<<<<\n":                     true,
		"<<<<<<<< eight\n":              false,
		" <<<<<<< indented\n":           false,
		"a <<<<<<< b\n":                 false,
		"Title\n=======\n>>>>>>> x\n":   false,
		fenced:                          false,
		"~~~\n" + conflicted + "~~~~\n": false,
		"~~~\n" + conflicted + "```\n":  true, // never closed
		"````\n" + conflicted + "```\n": true,
		"```a`b\n" + conflicted + "```": true, // inline code opens no block
		"```\nx\n```\n" + conflicted:    true,
		fenced + conflicted:             true,
		"```\na\n<<<<<<< o\nb\n```\nmore\n=======\nc\n```\n>>>>>>> t\n": true, // one side closes the fence
	} {
		if got := planrepo.HasConflictMarkers(text); got != want {
			t.Errorf("HasConflictMarkers(%q) = %v", text, got)
		}
	}
}

// TestConflictScanIsLinear: a hostile body of the largest size does not hang the plan.
func TestConflictScanIsLinear(t *testing.T) {
	t.Parallel()
	for name, line := range map[string]string{"never closed": "```a\n", "closed": "```a\n```\n", "mixed": "```a\n~~~\n"} {
		start := time.Now()
		planrepo.HasConflictMarkers(strings.Repeat(line, maxBody/len(line)) + "x<<<<<<<")
		if d := time.Since(start); d > 10*time.Second { // milliseconds; minutes when it is quadratic
			t.Errorf("%s: %s", name, d)
		}
	}
}

// bodyRepo is a JSON plan in a git repository with a body of T1 on main.
func bodyRepo(t *testing.T, fieldEvents bool, text string) (string, Plan) {
	t.Helper()
	pubEnv(t)
	repo := t.TempDir()
	p := Plan{ID: "12-2026/text", Month: "12-2026", Slug: "text", Format: FormatText, FieldEvents: fieldEvents, Origin: testOrigin,
		Dir: filepath.Join(repo, ".plans", "12-2026", "text"), DB: filepath.Join(t.TempDir(), "plan.sqlite")}
	db := applied(t)
	seedPlan(t, db)
	if _, err := WriteRecordDir(context.Background(), db, p.Dir); err != nil {
		t.Fatal(err)
	}
	if err := setBody(t, p, "tickets", "T1", text); err != nil {
		t.Fatal(err)
	}
	pgit(t, repo, "init", "-q", "-b", "main")
	pgit(t, repo, "config", "core.autocrlf", "false")
	pgit(t, repo, "add", "-A")
	pgit(t, repo, "commit", "-q", "-m", "base")
	return repo, p
}

// mergeBodies edits the body on two branches and merges them, and returns git's error.
func mergeBodies(t *testing.T, repo string, p Plan, ours, theirs string) error {
	t.Helper()
	pgit(t, repo, "checkout", "-q", "-b", "theirs")
	if err := setBody(t, p, "tickets", "T1", theirs); err != nil {
		t.Fatal(err)
	}
	pgit(t, repo, "commit", "-q", "-a", "-m", "theirs")
	pgit(t, repo, "checkout", "-q", "main")
	if err := setBody(t, p, "tickets", "T1", ours); err != nil {
		t.Fatal(err)
	}
	pgit(t, repo, "commit", "-q", "-a", "-m", "ours")
	cmd := osexec.Command("git", "merge", "-q", "--no-edit", "theirs")
	cmd.Dir = repo
	return cmd.Run()
}

func TestBodyMergesByLine(t *testing.T) {
	for _, fieldEvents := range []bool{false, true} {
		repo, p := bodyRepo(t, fieldEvents, "one\ntwo\nthree\nfour\nfive\n")
		if err := mergeBodies(t, repo, p, "ONE\ntwo\nthree\nfour\nfive\n", "one\ntwo\nthree\nfour\nFIVE\n"); err != nil {
			t.Fatal(err)
		}
		if got := one(t, p, "SELECT body FROM tickets WHERE id = 'T1'"); got != "ONE\ntwo\nthree\nfour\nFIVE\n" {
			t.Errorf("merged body = %q", got)
		}
	}
}

// TestBodyMergeConflict: two people change the same line. The second case is a conflict inside a code
// fence, whose text alone reads as an example, so only git's index tells.
func TestBodyMergeConflict(t *testing.T) {
	for name, frame := range map[string]string{"text": "a\n%s\nb\n", "fence": "```\n%s\n```\n"} {
		t.Run(name, func(t *testing.T) {
			body := func(s string) string { return fmt.Sprintf(frame, s) }
			repo, p := bodyRepo(t, false, body("base"))
			if err := mergeBodies(t, repo, p, body("ours"), body("theirs")); err == nil {
				t.Fatal("git merged the same line")
			}
			path := bodyPath(p, "tickets/T1.md")
			text := readFile(t, path)
			if planrepo.HasConflictMarkers(text) != (name == "text") {
				t.Fatalf("unexpected conflict text:\n%s", text)
			}
			if got := asideFiles(t, p); !reflect.DeepEqual(got, []string{"tickets/T1.md"}) {
				t.Errorf("set aside = %v", got)
			}
			mustQuery(t, p, "UPDATE tickets SET title = 'x' WHERE id = 'T1'")
			if err := setBody(t, p, "tickets", "T1", "mine"); err == nil {
				t.Error("a write replaced the conflict")
			}
			if got := readFile(t, path); got != text {
				t.Errorf("the conflict changed to %q", got)
			}
			// Resolved in the text, but git still waits for the person to say so.
			writeFile(t, path, body("both"))
			if got := asideFiles(t, p); len(got) != 1 {
				t.Errorf("set aside before git add = %v", got)
			}
			pgit(t, repo, "add", "-A")
			if got := asideFiles(t, p); len(got) != 0 || one(t, p, "SELECT body FROM tickets WHERE id = 'T1'") != body("both") {
				t.Errorf("set aside after git add = %v", got)
			}
		})
	}
}

func TestImportBody(t *testing.T) {
	t.Parallel()
	for _, fieldEvents := range []bool{false, true} {
		t.Run(fmt.Sprint(fieldEvents), func(t *testing.T) {
			info, p := jsonPlanWithEngine(t)
			p.FieldEvents, p.Origin = fieldEvents, testOrigin
			if err := setBody(t, p, "tickets", "T1", "base\n"); err != nil {
				t.Fatal(err)
			}
			path := bodyPath(p, "tickets/T1.md")
			importPlan := func() error {
				_, err := ImportPlan(context.Background(), info.Root, p)
				return err
			}

			// Changed in the engine only: the file follows.
			cacheSQL(t, p, "UPDATE tickets SET body = 'engine' WHERE id = 'T1'")
			if _, err := Query(context.Background(), p, "SELECT 1", Options{}); err == nil {
				t.Error("the query did not notice the changed engine")
			}
			if err := importPlan(); err != nil {
				t.Fatal(err)
			}
			if got := readFile(t, path); got != "engine" {
				t.Errorf("file = %q, want the engine's text", got)
			}
			sameAfterRebuild(t, p)

			// Changed in the file only: the engine follows.
			writeFile(t, path, "file")
			if err := importPlan(); err != nil {
				t.Fatal(err)
			}
			if got := one(t, p, "SELECT body FROM tickets WHERE id = 'T1'"); got != "file" {
				t.Errorf("body = %v, want the file's text", got)
			}

			// Changed in both: neither side is overwritten.
			writeFile(t, path, "file 2")
			cacheSQL(t, p, "UPDATE tickets SET body = 'engine 2' WHERE id = 'T1'")
			var conflict *ImportConflictError
			if err := importPlan(); !errors.As(err, &conflict) {
				t.Errorf("import = %v, want a conflict", err)
			}
			var state *CacheStateError
			if _, err := Query(context.Background(), p, "SELECT 1", Options{}); !errors.As(err, &state) {
				t.Errorf("query = %v, want a refusal", err)
			}
			if got := readFile(t, path); got != "file 2" {
				t.Errorf("file = %q", got)
			}
			db, err := Open(p.DB)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var got string
			if err := db.QueryRow("SELECT body FROM tickets WHERE id = 'T1'").Scan(&got); err != nil || got != "engine 2" {
				t.Errorf("engine = %q, %v", got, err)
			}
		})
	}
}

// TestImportOverStrayBody: the first import of a SQLite plan finds body files in the folder already.
func TestImportOverStrayBody(t *testing.T) {
	t.Parallel()
	info := testInfo(t, false)
	p := legacyPlan(t, info.MainCheckout, "alpha", func(db *sql.DB) { mustExec(t, db, "SELECT 1") })
	path := filepath.Join(info.Root, ".plans", "12-2026", "alpha", "tickets", "T1.md")
	writeFile(t, path, "early")
	if _, err := ImportPlan(context.Background(), info.Root, p); err == nil || !strings.Contains(err.Error(), "tickets/T1.md") {
		t.Errorf("import = %v, want a refusal that names the file", err)
	}
	if err := os.Rename(path, filepath.Join(filepath.Dir(path), "other.md")); err != nil {
		t.Fatal(err)
	}
	rep, err := ImportPlan(context.Background(), info.Root, p)
	if err != nil || len(rep.SetAside) != 1 || rep.SetAside[0].File != "tickets/other.md" {
		t.Errorf("import = %+v, %v", rep, err)
	}
	if got := readFile(t, filepath.Join(filepath.Dir(path), "other.md")); got != "early" {
		t.Errorf("other.md = %q", got)
	}
}

// TestBodyWriteRollsBack: a failed write leaves the bodies as they were, and one edited by hand while
// agi writes is not replaced.
func TestBodyWriteRollsBack(t *testing.T) {
	p := textPlan(t)
	mustQuery(t, p, "UPDATE tickets SET body = 'old ' || id")
	ageFiles(t, p.Dir)
	before := snapshot(t, p.Dir)
	write := "UPDATE tickets SET title = 'x', body = CASE id WHEN 'T1' THEN 'new' END"

	t.Run("commit fails", func(t *testing.T) {
		faultVars(t)
		injected := errors.New("injected")
		commitHook = func(func() error) error { return injected }
		if _, err := Query(context.Background(), p, write, Options{}); !errors.Is(err, injected) {
			t.Errorf("err = %v", err)
		}
		if got := changedFiles(before, snapshot(t, p.Dir)); len(got) != 0 {
			t.Errorf("changed files = %v", got)
		}
	})
	t.Run("edited meanwhile", func(t *testing.T) {
		faultVars(t)
		create := recordFS.createTemp
		recordFS.createTemp = func(dir, pattern string) (*os.File, error) {
			writeFile(t, bodyPath(p, "tickets/T1.md"), "by hand")
			return create(dir, pattern)
		}
		if _, err := Query(context.Background(), p, write, Options{}); err == nil || !strings.Contains(err.Error(), "tickets/T1.md changed") {
			t.Errorf("err = %v, want a refusal", err)
		}
		if got := changedFiles(before, snapshot(t, p.Dir)); !reflect.DeepEqual(got, []string{"tickets/T1.md"}) {
			t.Errorf("changed files = %v", got)
		}
	})
	noTempFiles(t, p.Dir)
	if got := one(t, p, "SELECT group_concat(body, '|') FROM (SELECT body FROM tickets ORDER BY id)"); got != "by hand|old T2" {
		t.Errorf("bodies = %v", got)
	}
}

func TestPublishBodies(t *testing.T) {
	root, _ := pubRepo(t, true)
	p := pubPlan(t, root)
	pubWrite(t, p, "tickets/T1.json", pubTicket)
	pubWrite(t, p, "tickets/T1.md", "# T1\n\nkey: ghp_"+strings.Repeat("a1B2", 9)+"\n")
	ref := pubRefused(t, root, p, PublishOptions{}, "secrets")
	if !strings.Contains(ref.Error(), "tickets/T1.md:3") {
		t.Errorf("refusal = %v, want the line of the body", ref)
	}
	pubWrite(t, p, "tickets/T1.md", conflicted)
	if ref := pubRefused(t, root, p, PublishOptions{}, "schema"); !strings.Contains(ref.Error(), "tickets/T1.md") {
		t.Errorf("refusal = %v, want the name of the body", ref)
	}
	pubWrite(t, p, "tickets/T1.md", "# T1\n")
	if _, err := Publish(context.Background(), root, p, PublishOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := pgit(t, root, "show", "origin/main:.plans/"+p.ID+"/tickets/T1.md"); got != "# T1" {
		t.Errorf("published body = %q", got)
	}
}
