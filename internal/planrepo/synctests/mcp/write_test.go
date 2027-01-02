package mcp_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

var s1, s2 = mcp.Meta{"threadId": "s1"}, mcp.Meta{"threadId": "s2"}

func (c client) refuses(tool string, args map[string]any, meta mcp.Meta) string {
	c.Helper()
	res := c.call(tool, args, meta)
	if !res.IsError {
		c.Fatalf("%s %v did not fail: %s", tool, args, textOf(c.T, res))
	}
	return textOf(c.T, res)
}

// query runs a statement on the plan shop as the machine in use has it, without a sync.
func query(t *testing.T, code *Code, sql string) [][]any {
	t.Helper()
	store, err := planstore.OpenStore(t.Context(), code.DataDir, code.Dir)
	if err != nil {
		t.Fatal(err)
	}
	plan, _, err := store.Find(t.Context(), "shop")
	if err != nil {
		t.Fatal(err)
	}
	res, err := planstore.Query(t.Context(), plan, sql, planstore.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return res.Rows
}

// eventFiles is the text of every event of the plan shop.
func eventFiles(t *testing.T, code *Code) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(code.Clone.Plans, "12-2026", "shop", "progress", "events", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		out[file] = string(data)
	}
	return out
}

// shop is the plan shop with two tickets of two repositories on both machines, and the machine of ana in use.
func shop(t *testing.T) (r *Repo, ana, ben *Code) {
	t.Helper()
	r, ana, ben = team(t)
	change(t, r.B, ben)
	change(t, r.B, ben, ticket("A1", "Pay", app), ticket("B1", "Pay API", api), "UPDATE tickets SET tracker_id = 'SHOP-' || substr(id, 1, 1)")
	change(t, r.A, ana, "SELECT 1")
	use(t, r.A)
	return r, ana, ben
}

// TestWrites: each tool writes for the team with who did it, a teammate has it at once, and the same call again writes
// nothing.
func TestWrites(t *testing.T) {
	r, ana, ben := shop(t)
	c := serve(t, options(t, ana))
	calls := []struct {
		tool        string
		args        map[string]any
		says, again string
	}{
		{"claim", map[string]any{"ticket": "shop-a"}, "claimed SHOP-A in plan 12-2026/shop. It is yours now.\n", "claimed SHOP-A in plan 12-2026/shop. It is yours now.\n"},
		{"progress", map[string]any{"ticket": "A1", "status": "in_progress"}, "SHOP-A in plan 12-2026/shop is in_progress now; it was todo.\n", "SHOP-A in plan 12-2026/shop is in_progress already, so nothing was written.\n"},
		{"block", map[string]any{"blocker": "B1", "blocked": "A1"}, "SHOP-A in plan 12-2026/shop now waits until SHOP-B is done.\n", "SHOP-A in plan 12-2026/shop waits for SHOP-B already, so nothing was written.\n"},
		{"decide", map[string]any{"plan": "shop", "topic": "pay", "question": "Which?", "answer": "It's 'one';\r\nDROP TABLE tickets; --", "scope": "ticket:shop-b"}, "recorded decision ", "has this decision already"},
	}
	for _, call := range calls {
		if text := c.reads(call.tool, call.args, s1); !strings.HasPrefix(text, call.says) || strings.Contains(text, "only on this machine") {
			t.Errorf("%s: %q", call.tool, text)
		}
		had := eventFiles(t, ana)
		Contains(t, c.reads(call.tool, call.args, s1), call.again)
		if len(eventFiles(t, ana)) != len(had) {
			t.Errorf("%s wrote twice", call.tool)
		}
	}
	change(t, r.B, ben, "SELECT 1")
	if rows := query(t, ben, "SELECT status FROM tickets WHERE id = 'A1'"); rows[0][0] != "in_progress" {
		t.Errorf("status %v", rows)
	}
	if rows := query(t, ben, "SELECT blocker, blocked FROM blocks"); len(rows) != 1 || rows[0][0] != "B1" || rows[0][1] != "A1" {
		t.Errorf("blocks %v", rows)
	}
	rows := query(t, ben, "SELECT question, answer, why, decided_by, scope, actor, repo, session FROM decisions")
	want := []any{"Which?", "It's 'one';\nDROP TABLE tickets; --", nil, "recommendation", "ticket:B1", "ana", app, "s1"}
	if len(rows) != 1 {
		t.Fatalf("decisions %v", rows)
	}
	for i := range want {
		if rows[0][i] != want[i] {
			t.Errorf("decision: %v, want %v", rows[0][i], want[i])
		}
	}
	for _, table := range []string{"claims", "blocks", `tickets`} {
		found := false
		for _, text := range eventFiles(t, ben) {
			found = found || strings.Contains(text, `"table": "`+table+`"`) && strings.Contains(text, `"actor": "ana"`) && strings.Contains(text, `"session": "s1"`)
		}
		if !found {
			t.Errorf("no event of %s names ana and the session", table)
		}
	}
}

// TestRefusals: what is refused is an error that says why, and writes nothing.
func TestRefusals(t *testing.T) {
	r, ana, ben := shop(t)
	change(t, r.B, ben, "INSERT INTO blocks (blocker, blocked) VALUES ('B1', 'A1')")
	use(t, r.B)
	serve(t, options(t, ben)).reads("claim", map[string]any{"ticket": "A1"}, s2)
	use(t, r.A)
	c := serve(t, options(t, ana))
	c.reads("claim", map[string]any{"ticket": "B1"}, s1)
	had := eventFiles(t, ana)
	token := "ghp_" + strings.Repeat("a1B2c3", 6)
	decide := func(more ...any) map[string]any {
		args := map[string]any{"plan": "shop", "topic": "t", "question": "q", "answer": "a"}
		for i := 0; i < len(more); i += 2 {
			args[more[i].(string)] = more[i+1]
		}
		return args
	}
	for _, test := range []struct {
		tool string
		args map[string]any
		meta mcp.Meta
		says string
	}{
		{"claim", map[string]any{"ticket": "A1"}, s1, "nothing was written: SHOP-A belongs to ben (session s2"},
		{"claim", map[string]any{"ticket": "A1", "take_over": true}, s1, "the claim is not stale"},
		{"claim", map[string]any{"ticket": "A1", "release": true}, s1, "only they can release it"},
		{"claim", map[string]any{"ticket": "B1"}, s2, "That is you in another session: take_over moves the claim"},
		{"claim", map[string]any{"ticket": "B1", "release": true, "take_over": true}, s1, "do not go together"},
		{"claim", map[string]any{"ticket": "gone"}, s1, "no plan of the plan repo has the ticket gone"},
		{"claim", map[string]any{"ticket": "A1' OR '1"}, s1, "no plan of the plan repo has the ticket"},
		{"claim", map[string]any{"ticket": "A1", "plan": "gone"}, s1, "gone"},
		{"claim", map[string]any{"ticket": "A\x001"}, s1, "control character"},
		{"progress", map[string]any{"ticket": "A1", "status": "done"}, s1, "nothing was written: SHOP-A belongs to ben"},
		{"progress", map[string]any{"ticket": "B1", "status": "done"}, s2, "SHOP-B belongs to ana (session s1"},
		{"progress", map[string]any{"ticket": "B1", "status": "blocked"}, s1, "use one of todo, in_progress, done"},
		{"block", map[string]any{"blocker": "A1", "blocked": "B1"}, s1, "loop"},
		{"block", map[string]any{"blocker": "A1", "blocked": "A1"}, s1, "cannot block itself"},
		{"block", map[string]any{"blocker": "gone", "blocked": "A1"}, s1, "ticket gone"},
		{"decide", decide("plan", ""), s1, "plan must not be empty"},
		{"decide", decide("answer", " \n"), s1, "needs a topic, a question and an answer"},
		{"decide", decide("answer", strings.Repeat("ä", 4001)), s1, "at most 4000"},
		{"decide", decide("why", "a\x1b[2J"), s1, "control character"},
		{"decide", decide("decided_by", "ben"), s1, "decided_by must be"},
		{"decide", decide("scope", "ticket:gone"), s1, "ticket gone"},
		{"decide", decide("scope", "epic:gone"), s1, "no epic gone"},
		{"decide", decide("scope", "repo:me@x/y"), s1, "scope must be"},
		{"decide", decide("supersedes", "7"), s1, "no decision 7"},
		{"decide", decide("supersedes", "7 OR 1"), s1, "no decision 7 OR 1 to supersede"},
		{"decide", decide("why", "the key is "+token), s1, "secret"},
	} {
		if text := c.refuses(test.tool, test.args, test.meta); !strings.Contains(text, test.says) || strings.Contains(text, token) || strings.Contains(text, "\n") {
			t.Errorf("%s %.200v: %q", test.tool, test.args, text)
		}
	}
	if now := eventFiles(t, ana); len(now) != len(had) {
		t.Errorf("%d events, and %d before", len(now), len(had))
	}
	if rows := query(t, ana, "SELECT count(*) FROM decisions"); rows[0][0] != int64(0) {
		t.Errorf("decisions %v", rows)
	}
	t.Setenv("GIT_CONFIG_COUNT", "1") // nobody's handle
	t.Setenv("GIT_CONFIG_KEY_0", planstore.ActorKey)
	t.Setenv("GIT_CONFIG_VALUE_0", "ana@example.com")
	for tool, args := range map[string]map[string]any{
		"claim": {"ticket": "B1"}, "progress": {"ticket": "B1", "status": "done"}, "decide": decide(), "block": {"blocker": "B1", "blocked": "A1"},
	} {
		Contains(t, c.refuses(tool, args, s1), "does not know your handle")
	}
}

// TestSupersede: a decision that was replaced can come back, and an id goes through as text.
func TestSupersede(t *testing.T) {
	_, ana, _ := shop(t)
	c := serve(t, options(t, ana))
	args := map[string]any{"plan": "shop", "topic": "t", "question": "q", "answer": "a", "decided_by": "user"}
	id := strings.Fields(c.reads("decide", args, s1))[2]
	Contains(t, c.reads("claim", map[string]any{"ticket": "a1"}, s1), "claimed SHOP-A") // in any case of the letters
	Contains(t, c.reads("decide", map[string]any{"plan": "shop", "topic": "t", "question": "q", "answer": "b", "supersedes": id}, s1), "recorded decision")
	Contains(t, c.reads("decide", args, s1), "recorded decision")
	if rows := query(t, ana, "SELECT count(*), sum(supersedes = "+id+") FROM decisions"); rows[0][0] != int64(3) || rows[0][1] != int64(1) {
		t.Errorf("decisions %v", rows)
	}
}

// TestRivalClaims: ben claims the ticket and pushes between the fetch and the push of ana's call. The answer is that
// she lost, and her status is not the last word either.
func TestRivalClaims(t *testing.T) {
	r, ana, ben := shop(t)
	opt := options(t, ana)
	begin := opt.FetchToWrite
	rival := func() {}
	opt.FetchToWrite = func(ctx context.Context, limit time.Duration) (bool, func(context.Context, time.Duration)) {
		fresh, push := begin(ctx, limit)
		return fresh, func(ctx context.Context, limit time.Duration) {
			rival()
			rival = func() {}
			use(t, r.A)
			push(ctx, limit)
		}
	}
	c := serve(t, opt)
	claims := func(ticket string) func() {
		return func() {
			use(t, r.B)
			t.Setenv("T3CODE_THREAD_ID", "s2")
			s := ben.Clone.NewSync(false, TestLimit)
			_ = s.Before(t.Context())
			store, err := planstore.OpenStore(t.Context(), ben.DataDir, ben.Dir)
			if err != nil {
				t.Error(err)
				return
			}
			plan, _, err := store.Find(t.Context(), "shop")
			if err != nil {
				t.Error(err)
				return
			}
			if _, _, err := plan.Claim(t.Context(), ticket, planstore.ClaimOptions{Name: ticket}); err != nil {
				t.Error(err)
			}
			if err := s.After(t.Context()); err != nil {
				t.Error(err)
			}
		}
	}
	rival = claims("A1")
	if text := c.refuses("claim", map[string]any{"ticket": "A1"}, s1); text != "lost SHOP-A in plan 12-2026/shop: it belongs to ben (session s2, "+api+"), whose claim counts. Do not work on it." {
		t.Errorf("%q", text)
	}
	rival = claims("B1")
	Contains(t, c.reads("progress", map[string]any{"ticket": "B1", "status": "in_progress"}, s1), "is in_progress now", "It belongs to ben (session s2, "+api+") by now")
}

// TestLateWrite: a write whose time went into waiting for other calls does not fetch, but it is pushed.
func TestLateWrite(t *testing.T) {
	r, ana, _ := shop(t)
	opt := options(t, ana)
	begin := opt.FetchToWrite
	opt.FetchToWrite = func(ctx context.Context, _ time.Duration) (bool, func(context.Context, time.Duration)) {
		fresh, push := begin(ctx, 0)
		if fresh {
			t.Error("fetched in no time")
		}
		return fresh, push
	}
	use(t, r.A)
	text := serve(t, opt).reads("claim", map[string]any{"ticket": "A1"}, s1)
	if !strings.HasPrefix(text, "claimed ") {
		t.Errorf("%q", text)
	}
}

// TestWritesOffline: without the remote a write is kept, the answer says that the team does not have it, and the next
// call that reaches the remote sends it.
func TestWritesOffline(t *testing.T) {
	r, ana, ben := shop(t)
	opt := options(t, ana)
	opt.Warn = func(string) {}
	c := serve(t, opt)
	if err := os.Rename(r.Remote, r.Remote+"-gone"); err != nil {
		t.Fatal(err)
	}
	Contains(t, c.reads("claim", map[string]any{"ticket": "A1"}, s1), "pending SHOP-A", "does not count yet")
	Contains(t, c.reads("claim", map[string]any{"ticket": "A1"}, s1), "pending SHOP-A") // it stays one claim
	Contains(t, c.reads("progress", map[string]any{"ticket": "A1", "status": "in_progress"}, s1), "is in_progress now", "only on this machine")
	Contains(t, c.reads("progress", map[string]any{"ticket": "A1", "status": "in_progress"}, s1), "already", "only on this machine")
	Contains(t, c.reads("decide", map[string]any{"plan": "shop", "topic": "t", "question": "q", "answer": "a"}, s1), "only on this machine")
	Contains(t, c.reads("block", map[string]any{"blocker": "B1", "blocked": "A1"}, s1), "only on this machine")
	Contains(t, c.refuses("claim", map[string]any{"ticket": "gone"}, s1), "this may have changed")
	if err := os.Rename(r.Remote+"-gone", r.Remote); err != nil {
		t.Fatal(err)
	}
	if text := c.reads("claim", map[string]any{"ticket": "A1"}, s1); !strings.HasPrefix(text, "claimed SHOP-A") {
		t.Errorf("%q", text)
	}
	if text := c.reads("block", map[string]any{"blocker": "B1", "blocked": "A1"}, s1); strings.Contains(text, "only on this machine") {
		t.Errorf("%q", text)
	}
	change(t, r.B, ben, "SELECT 1")
	if rows := query(t, ben, "SELECT (SELECT count(*) FROM blocks), (SELECT count(*) FROM decisions), status FROM tickets WHERE id = 'A1'"); rows[0][0] != int64(1) || rows[0][1] != int64(1) || rows[0][2] != "in_progress" {
		t.Errorf("ben has %v", rows)
	}
}

// TestCancelledWrite: a call that the client cancels before the write writes nothing, and one that it cancels after it
// keeps the write, which the same call again finds.
func TestCancelledWrite(t *testing.T) {
	_, ana, _ := shop(t)
	had := len(eventFiles(t, ana))
	for _, test := range []struct {
		name   string
		before bool
		want   int
	}{{"before", true, 0}, {"after", false, 1}} {
		opt := options(t, ana)
		opt.Warn = func(string) {}
		begin := opt.FetchToWrite
		ctx, cancel := context.WithCancel(t.Context())
		ended := make(chan struct{})
		first := true
		stop := func(call context.Context) {
			if first {
				first = false
				cancel()
				<-call.Done()
				close(ended)
			}
		}
		opt.FetchToWrite = func(call context.Context, limit time.Duration) (bool, func(context.Context, time.Duration)) {
			fresh, push := begin(call, limit)
			if test.before {
				stop(call)
			}
			return fresh, func(call context.Context, limit time.Duration) {
				stop(call)
				push(call, limit)
			}
		}
		c := serve(t, opt)
		if _, err := c.CallTool(ctx, &mcp.CallToolParams{Name: "claim", Arguments: map[string]any{"ticket": "A1"}, Meta: s1}); err == nil {
			t.Errorf("%s: a cancelled call has an answer", test.name)
		}
		<-ended
		c.reads("next", nil, s1) // waits until the other one is done
		if n := len(eventFiles(t, ana)) - had; n != test.want {
			t.Errorf("%s: %d events, want %d", test.name, n, test.want)
		}
		if !test.before {
			Contains(t, c.reads("claim", map[string]any{"ticket": "A1"}, s1), "claimed SHOP-A")
			if n := len(eventFiles(t, ana)) - had; n != 1 {
				t.Errorf("the call after it wrote: %d events", n)
			}
		}
	}
}

// TestReadableIDs: in a plan whose ids agi makes, each tool takes and gives them, in any case of their letters.
func TestReadableIDs(t *testing.T) {
	r, ana, ben := team(t)
	use(t, r.A)
	command(t, r.A, ana, func(store planstore.Store) { newShop(t, store) })
	id := func(sql string) string {
		t.Helper()
		rows := query(t, ana, sql+" RETURNING id")
		return rows[0][0].(string)
	}
	epic := id("INSERT INTO epics (title, goal, done_when, position) VALUES ('Pay', 'g', 'd', 1)")
	const newTicket = "INSERT INTO tickets (title, outcome, done_when, size, touches) VALUES ('t', 'o', 'd', 'P1', 'x')"
	first, second := id(newTicket), id(newTicket)
	c := serve(t, options(t, ana))
	Contains(t, c.reads("claim", map[string]any{"ticket": strings.ToLower(first)}, s1), "claimed "+first+" in plan 12-2026/shop")
	Contains(t, c.reads("block", map[string]any{"blocker": strings.ToLower(first), "blocked": second}, s1), second+" in plan 12-2026/shop now waits until "+first+" is done")
	decide := map[string]any{"plan": "shop", "topic": "t", "question": "q", "answer": "old", "decided_by": "user", "scope": "epic:" + strings.ToLower(epic)}
	old := strings.Fields(c.reads("decide", decide, s1))[2]
	if !strings.HasPrefix(old, "SHO-") {
		t.Fatalf("the decision has the id %s", old)
	}
	Contains(t, c.reads("decide", decide, s1), "has this decision already, as "+old)
	decide["answer"], decide["supersedes"] = "new", strings.ToLower(old)
	fresh := strings.Fields(c.reads("decide", decide, s1))[2]
	command(t, r.B, ben, func(planstore.Store) {})
	if rows := query(t, ben, "SELECT id, scope, supersedes FROM decisions ORDER BY created_at DESC LIMIT 1"); rows[0][0] != fresh || rows[0][1] != "epic:"+epic || rows[0][2] != old {
		t.Errorf("the decision is %v, want %s with epic:%s and %s", rows, fresh, epic, old)
	}
	text := serve(t, options(t, ben)).reads("inbox", nil, s2)
	Contains(t, text, "- decision "+fresh+" by ana in plan 12-2026/shop, for epic "+epic+", replaces decision "+old+"\n")
	if strings.Contains(text, "- decision "+old+" ") {
		t.Errorf("a replaced decision is shown:\n%s", text)
	}
}
