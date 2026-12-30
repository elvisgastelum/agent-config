package mcpserver

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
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
