package mcpserver

import (
	"context"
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

// TestCutSync: after a sync that was cut off, a call without the time for one does not read the files, and the next sync
// makes them fit to read again.
func TestCutSync(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hang := true
		s := &server{ctx: t.Context(), working: make(chan struct{}, 1), Options: Options{
			Fetch: func(ctx context.Context, _ time.Duration) bool {
				if hang {
					<-ctx.Done()
				}
				return !hang
			},
			Open: func(context.Context) (planstore.Store, error) { return planstore.Store{}, nil },
		}}
		reads := 0
		call := func() error {
			_, _, err := s.answer(t.Context(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{}},
				func(context.Context, planstore.Store, bool) (*mcp.CallToolResult, error) {
					reads++
					return textResult("x", true), nil
				})
			return err
		}
		first, second := make(chan error), make(chan error)
		go func() { first <- call() }()
		time.Sleep(time.Second)
		go func() { second <- call() }()
		if err := <-first; err == nil {
			t.Error("the call whose sync was cut off has an answer")
		}
		if err := <-second; err == nil || !strings.Contains(err.Error(), "call the tool again") || reads != 0 {
			t.Errorf("the call behind it: %v, %d reads", err, reads)
		}
		hang = false
		if err := call(); err != nil || reads != 1 {
			t.Errorf("the next call: %v, %d reads", err, reads)
		}
	})
}
