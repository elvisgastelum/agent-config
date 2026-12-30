package basic_test

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// TestSyncCost keeps the number of git processes of one agi command low, since every command pays for them. It counts
// what agi starts, not what git starts then. The time is only logged.
func TestSyncCost(t *testing.T) {
	_, a, b := Machines(t)
	planrepo.OnlySteps(t)
	a.Quiet(nil)
	b.Quiet(nil)
	for _, c := range []struct {
		name string
		most int
		work func()
	}{
		{"nothing to do", 5, func() { a.Quiet(nil) }},
		{"a changed file and its push", 22, func() { a.Quiet(func() { a.Write(Body, Lines+"a\n") }) }},
		{"a changed file and no push", 14, func() { a.Command(true, func() { a.Write(Body, Lines+"b\n") }) }},
		{"something to push from before", 17, func() { a.Quiet(nil) }},
		{"something to fetch", 27, func() { b.Quiet(nil) }},
	} {
		file := filepath.Join(t.TempDir(), "trace")
		t.Setenv("GIT_TRACE2_EVENT", file)
		began := time.Now()
		c.work()
		took := time.Since(began)
		if err := os.Unsetenv("GIT_TRACE2_EVENT"); err != nil {
			t.Fatal(err)
		}
		started := startedByAgi(t, file)
		t.Logf("%s: %d git processes in %s: %s", c.name, len(started), took.Round(time.Millisecond), strings.Join(started, ", "))
		if len(started) > c.most {
			t.Errorf("%s: agi started git %d times, more than %d", c.name, len(started), c.most)
		}
	}
}

// startedByAgi reads the git commands that no other git started from a trace.
func startedByAgi(t *testing.T, file string) (commands []string) {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	Lines := bufio.NewScanner(f)
	Lines.Buffer(nil, 1<<20)
	for Lines.Scan() {
		var event struct{ Event, Sid, Name string }
		if err := json.Unmarshal(Lines.Bytes(), &event); err != nil {
			t.Fatal(err)
		}
		if event.Event == "cmd_name" && !strings.Contains(event.Sid, "/") {
			commands = append(commands, event.Name)
		}
	}
	if err := Lines.Err(); err != nil {
		t.Fatal(err)
	}
	return commands
}
