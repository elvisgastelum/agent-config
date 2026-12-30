package mcpserver

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/elvisgastelum/agent-config/internal/planstore"
)

type written struct {
	mcp.Connection
	n int
}

func (w *written) Write(context.Context, jsonrpc.Message) error { w.n++; return nil }

// TestDroppedAnswer: an answer to a cancelled call is not written, and what waits for it does not run.
func TestDroppedAnswer(t *testing.T) {
	s := &server{sent: map[string]func(){}}
	out := &written{}
	c := &connection{Connection: out, s: s, dropped: map[jsonrpc.ID]bool{}}
	ran := 0
	for i, drop := range []bool{true, false} {
		id, err := jsonrpc.MakeID(float64(i + 1))
		if err != nil {
			t.Fatal(err)
		}
		if drop {
			c.DropResponse(id)
		}
		res := textResult("x", true)
		s.afterSent(res, func() { ran++ })
		if err := c.Write(t.Context(), &jsonrpc.Response{ID: id, Result: []byte(`{"_meta":{"` + sentKey + `":"` + res.Meta[sentKey].(string) + `"}}`)}); err != nil {
			t.Fatal(err)
		}
	}
	if out.n != 1 || ran != 1 || len(s.sent) != 0 || len(c.dropped) != 0 {
		t.Errorf("%d written, %d ran, %d and %d left", out.n, ran, len(s.sent), len(c.dropped))
	}
}

// TestCallLimit: calls that come together all end within callLimit, also behind a slow sync, and with time left to read.
func TestCallLimit(t *testing.T) {
	for name, test := range map[string]struct {
		remote, files, read time.Duration // how long each part takes
		answered, fresh     int
	}{
		"slow sync":            {25 * time.Second, 0, 0, 3, 1},
		"sync without an end":  {time.Hour, 0, 0, 3, 0},
		"slow read":            {0, 0, 30 * time.Second, 1, 1},
		"slow files":           {25 * time.Second, 15 * time.Second, 0, 3, 1},
		"files without an end": {0, time.Hour, 0, 0, 0}, // nothing reads the half of them
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				wait := func(ctx context.Context, d time.Duration) error {
					select {
					case <-time.After(d):
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				s := &server{ctx: t.Context(), working: make(chan struct{}, 1), Options: Options{
					Fetch: func(ctx context.Context, limit time.Duration) bool {
						err := wait(ctx, min(test.remote, limit))
						return wait(ctx, test.files) == nil && err == nil && test.remote <= limit
					},
					Open: func(context.Context) (planstore.Store, error) { return planstore.Store{}, nil },
				}}
				type answer struct {
					took  time.Duration
					fresh bool
					err   error
				}
				answers := make(chan answer)
				for range 3 {
					go func() {
						began, a := time.Now(), answer{}
						_, _, a.err = s.answer(t.Context(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{}},
							func(ctx context.Context, _ planstore.Store, fresh bool) (*mcp.CallToolResult, error) {
								a.fresh = fresh
								return textResult("x", fresh), wait(ctx, test.read)
							})
						a.took = time.Since(began)
						answers <- a
					}()
				}
				answered, fresh := 0, 0
				for range 3 {
					a := <-answers
					if a.took > callLimit {
						t.Errorf("a call took %s", a.took)
					}
					if a.err == nil {
						answered++
					} else if !strings.Contains(a.err.Error(), "deadline") {
						t.Error(a.err)
					}
					if a.err == nil && a.fresh {
						fresh++
					}
				}
				if answered != test.answered || fresh != test.fresh {
					t.Errorf("%d answered and %d fresh, want %d and %d", answered, fresh, test.answered, test.fresh)
				}
			})
		})
	}
}

// TestWriteLimits: a call that writes answers within callLimit whatever the remote does, and its push gets the time that
// the fetch and the wait left, never less than what the answer needs.
func TestWriteLimits(t *testing.T) {
	for name, fetch := range map[string]time.Duration{"fast": 0, "slow": time.Hour} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var pushes int
				s := &server{ctx: t.Context(), working: make(chan struct{}, 1), Options: Options{
					FetchToWrite: func(_ context.Context, limit time.Duration) (bool, func(context.Context, time.Duration)) {
						time.Sleep(min(fetch, limit))
						return true, func(ctx context.Context, limit time.Duration) {
							pushes++
							if limit < 5*time.Second && fetch == 0 {
								t.Errorf("the push may wait %s", limit)
							}
							<-ctx.Done() // it works on the files until the end
						}
					},
					Open: func(context.Context) (planstore.Store, error) { return planstore.Store{}, nil },
					Warn: func(string) {},
				}}
				do := func(context.Context, planstore.Store) (wrote, error) { return wrote{}, nil }
				_, _, err := s.write(t.Context(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{}}, do)
				if err == nil || !strings.Contains(err.Error(), "not connected") || pushes != 0 {
					t.Errorf("without a plan repo: %v, %d pushes", err, pushes)
				}
				ctx, leave, err := s.turn(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				defer leave()
				end, _ := ctx.Deadline()
				began := time.Now()
				_, push := s.FetchToWrite(ctx, max(0, time.Until(end)-writeLimit))
				res := s.finish(ctx, wrote{saved: "saved.", answer: func(ctx context.Context) (string, error) {
					if left := time.Until(end); ctx.Err() != nil || left < answerLimit {
						t.Errorf("%s are left for the answer", left)
					}
					return "", ctx.Err()
				}}, push)
				if res.err != nil || pushes != 1 || time.Since(began) > callLimit {
					t.Errorf("%v, %d pushes, %s", res.err, pushes, time.Since(began))
				}
			})
		})
	}
}

// TestUnknownEnd: a write whose end cannot be found out is not reported as an error, which the agent would take for no
// write.
func TestUnknownEnd(t *testing.T) {
	s := &server{Options: Options{Warn: func(string) {}}}
	ctx, cancel := context.WithTimeout(t.Context(), callLimit)
	defer cancel()
	push := func(context.Context, time.Duration) {}
	got := s.finish(ctx, wrote{"recorded.", func(context.Context) (string, error) { return "", errors.New("no\nluck") }}, push)
	if got.err != nil || !strings.Contains(got.text, `recorded. It is saved on this machine`) || !strings.Contains(got.text, `no\nluck`) {
		t.Errorf("%+v", got)
	}
	got = s.finish(ctx, wrote{"claimed.", func(context.Context) (string, error) { return "", &lostError{"lost"} }}, push)
	if got.err == nil || got.err.Error() != "lost" {
		t.Errorf("%+v", got)
	}
}
