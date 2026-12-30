// Package mcpserver is `agi run mcp`: the MCP server through which an agent reads and records the work of its team. It talks over
// stdin and stdout only and never listens on a network. The runtime of the agent starts it, one for each session or for
// several, and it ends when stdin closes.
//
// The tools that only read are in read.go, those that write in write.go. A runtime can allow the first and ask before
// the second, and the guards of /planning, /prd and /sprint deny every tool that content.MCPReadTools does not name.
package mcpserver

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// Name is the name of the server in the configuration of a runtime.
const Name = content.MCPServer

// callLimit is how long a call takes at most, with the wait for the calls before it. Codex and Pi give a call up after 60
// seconds.
const callLimit = 55 * time.Second

// readLimit is the part of callLimit that is left to open and read the plans: the sync waits for the
// remote only before it, and a call that waited so long that only this part is left does not sync.
const readLimit = 20 * time.Second

// endLimit is how long the server waits for the call that works when its client is gone.
const endLimit = 5 * time.Second

// maxError is how much of an error the agent sees, in bytes.
const maxError = 1000

// Options is what the server needs from the command.
type Options struct {
	Version string
	DataDir string // paths.DataDir
	// Open opens the plans of the repository that the server works for.
	Open func(ctx context.Context) (planstore.Store, error)
	// Fetch brings in what others pushed and holds no lock afterwards. It waits for others at most as long as limit, and
	// works on the files until ctx ends: cut off earlier, it would leave a mix of old and new ones, which Team does not
	// read. It reports
	// whether that worked, or there was nothing to do.
	Fetch func(ctx context.Context, limit time.Duration) bool
	// FetchToWrite is Fetch for a call that writes afterwards. push then shares what it wrote: it waits at most as long as
	// limit and works on the files until ctx ends. Whether that worked is in the plans (planstore.Plan.Sent), since what
	// stays behind goes with a later push.
	FetchToWrite func(ctx context.Context, limit time.Duration) (fresh bool, push func(ctx context.Context, limit time.Duration))
	// Warn tells the person something. It never writes to the output of the server.
	Warn func(text string)
}

// Serve answers the client until in ends or ctx is done. Only messages of the protocol go to out.
func Serve(ctx context.Context, in io.ReadCloser, out io.WriteCloser, opt Options) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	s := &server{Options: opt, ctx: ctx, working: make(chan struct{}, 1), sent: map[string]func(){}}
	srv := mcp.NewServer(&mcp.Implementation{Name: Name, Title: "agent-config", Version: opt.Version}, &mcp.ServerOptions{
		Instructions: instructions,
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}}, // the tools never change
	})
	s.addReadTools(srv)
	s.addWriteTools(srv)
	err := srv.Run(ctx, &transport{Transport: &mcp.IOTransport{Reader: in, Writer: out}, s: s})
	stopped := ctx.Err() != nil
	stop()
	select { // the process ends now, so a call that still works on the files undoes or completes its step first
	case s.working <- struct{}{}:
	case <-time.After(endLimit):
	}
	if stopped || errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

type server struct {
	Options
	ctx     context.Context // of Serve: the SDK does not end the calls with it
	working chan struct{}   // holds the one tool that works: they share the clone, and the inbox its cursor

	mu   sync.Mutex
	last int
	sent map[string]func() // see afterSent
}

// answer is what every tool does: it syncs, as every agi command does, opens the plans for the session of the call, and
// has read answer from them. fresh is whether the sync worked.
func (s *server) answer(ctx context.Context, req *mcp.CallToolRequest, read func(ctx context.Context, store planstore.Store, fresh bool) (*mcp.CallToolResult, error)) (*mcp.CallToolResult, any, error) {
	ctx, leave, err := s.turn(ctx)
	if err != nil {
		return nil, nil, failed(err)
	}
	defer leave()
	fresh := s.fetch(ctx)
	if ctx.Err() != nil {
		return nil, nil, failed(ctx.Err())
	}
	store, err := s.Open(ctx)
	if err != nil {
		return nil, nil, failed(err)
	}
	res, err := read(ctx, store.InSession(sessionOf(req.Params.Meta)), fresh)
	var alone *planrepo.NotConnectedError
	switch {
	case errors.As(err, &alone): // no error: the server runs in every repository of a person who installed it for the user
		return textResult(notConnected+"\n", true), nil, nil
	case err != nil:
		return nil, nil, failed(err)
	}
	return res, nil, nil
}

// turn waits until no other tool works. The context that it returns ends with the call, after callLimit or with the
// server, and the function ends the turn.
func (s *server) turn(ctx context.Context) (context.Context, func(), error) {
	in, cancel := context.WithTimeout(ctx, callLimit)
	unhook := context.AfterFunc(s.ctx, cancel)
	end := func() {
		unhook()
		cancel()
	}
	select {
	case s.working <- struct{}{}:
		// The turn of the call before can end just when this one's time does, before the context says so.
		if until, _ := in.Deadline(); in.Err() == nil && time.Now().Before(until) {
			return in, func() { <-s.working; end() }, nil
		}
		<-s.working
	case <-in.Done():
	}
	err := cmp.Or(in.Err(), context.DeadlineExceeded)
	end()
	return nil, nil, err
}

// fetch is Fetch in the time that the call has before readLimit.
func (s *server) fetch(ctx context.Context) bool {
	end, _ := ctx.Deadline()
	left := time.Until(end) - readLimit
	return left > 0 && s.Fetch(ctx, left)
}

// sessionKeys are where a runtime that does not name its session in the environment of the server does so in a call:
// OpenCode and Codex.
var sessionKeys = []string{"ai.opencode/sessionID", "threadId"}

func sessionOf(meta mcp.Meta) string {
	for _, key := range sessionKeys {
		if id, ok := meta[key].(string); ok && id != "" {
			return id
		}
	}
	return ""
}

const stale = "agi could not bring the plans up to date just now, so this is what this machine has, and newer changes can be missing.\n"

// textResult is the result with a text. There is no structured copy of it: a runtime may show an agent that one alone,
// and the text is what marks the words of teammates as data.
func textResult(text string, fresh bool) *mcp.CallToolResult {
	if !fresh {
		text = stale + text
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// failed is the error of a tool as the agent may read it: on one line, without credentials and cut.
func failed(err error) error {
	return errors.New("agi failed: " + planstore.PlainText(planrepo.Redact(err.Error()), maxError))
}

// sentKey is the key in the _meta of a result that names what to do once the client got it.
const sentKey = "agi/sent"

// afterSent has then run once the client was sent the result, and never when that fails.
func (s *server) afterSent(res *mcp.CallToolResult, then func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last++
	id := strconv.Itoa(s.last)
	s.sent[id] = then
	res.Meta = mcp.Meta{sentKey: id}
}

// takeSent returns what to do once the client got msg, nil for nothing, and forgets it.
func (s *server) takeSent(msg jsonrpc.Message) func() {
	res, ok := msg.(*jsonrpc.Response)
	if !ok || res.Error != nil {
		return nil
	}
	var result struct {
		Meta map[string]any `json:"_meta"`
	}
	if json.Unmarshal(res.Result, &result) != nil {
		return nil
	}
	id, _ := result.Meta[sentKey].(string)
	s.mu.Lock()
	defer s.mu.Unlock()
	then := s.sent[id]
	delete(s.sent, id)
	return then
}

// transport tells the server which results reached the client.
type transport struct {
	mcp.Transport
	s *server
}

func (t *transport) Connect(ctx context.Context) (mcp.Connection, error) {
	c, err := t.Transport.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &connection{Connection: c, s: t.s, dropped: map[jsonrpc.ID]bool{}}, nil
}

type connection struct {
	mcp.Connection
	s *server

	mu      sync.Mutex
	dropped map[jsonrpc.ID]bool
}

// DropResponse is how the SDK says that the client cancelled a call. It ignores an answer that still comes, so none is
// sent.
func (c *connection) DropResponse(id jsonrpc.ID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dropped[id] = true
}

func (c *connection) isDropped(msg jsonrpc.Message) bool {
	res, ok := msg.(*jsonrpc.Response)
	if !ok {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	was := c.dropped[res.ID]
	delete(c.dropped, res.ID)
	return was
}

func (c *connection) Write(ctx context.Context, msg jsonrpc.Message) error {
	then := c.s.takeSent(msg)
	if c.isDropped(msg) {
		return nil
	}
	if err := c.Connection.Write(ctx, msg); err != nil {
		return fmt.Errorf("the client did not get a message: %w", err)
	}
	if then != nil {
		then()
	}
	return nil
}
