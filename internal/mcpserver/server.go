// Package mcpserver is `agi run mcp`: the MCP server through which an agent reads the work of its team. It talks over
// stdin and stdout only and never listens on a network. The runtime of the agent starts it, one for each session or for
// several, and it ends when stdin closes.
//
// The tools that only read are in read.go. A tool that writes belongs in a file and a list of its own.
package mcpserver

import (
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

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// Name is the name of the server in the configuration of a runtime.
const Name = "agi"

// readLimit is how long a tool waits for other agi processes once the sync is over. Together with the limit of the
// sync it stays below the 60 seconds after which Codex and Pi give a call up.
const readLimit = 20 * time.Second

// maxError is how much of an error the agent sees, in bytes.
const maxError = 1000

// Options is what the server needs from the command.
type Options struct {
	Version string
	DataDir string // paths.DataDir
	// Open opens the plans of the repository that the server works for.
	Open func(ctx context.Context) (planstore.Store, error)
	// Fetch brings in what others pushed, within a time limit and without holding a lock afterwards. It reports
	// whether that worked, or there was nothing to do.
	Fetch func(ctx context.Context) bool
	// Warn tells the person something. It never writes to the output of the server.
	Warn func(text string)
}

// Serve answers the client until in ends or ctx is done. Only messages of the protocol go to out.
func Serve(ctx context.Context, in io.ReadCloser, out io.WriteCloser, opt Options) error {
	s := &server{Options: opt, sent: map[string]func(){}}
	srv := mcp.NewServer(&mcp.Implementation{Name: Name, Title: "agent-config", Version: opt.Version}, &mcp.ServerOptions{
		Instructions: instructions,
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}}, // the tools never change
	})
	s.addReadTools(srv)
	err := srv.Run(ctx, &transport{Transport: &mcp.IOTransport{Reader: in, Writer: out}, s: s})
	if ctx.Err() != nil || errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

type server struct {
	Options
	working sync.Mutex // one tool at a time: they share the clone, and the inbox its cursor

	mu   sync.Mutex
	last int
	sent map[string]func() // see afterSent
}

// store syncs and opens the plans for a call. Every call syncs, as every agi command does.
func (s *server) store(ctx context.Context, req *mcp.CallToolRequest) (store planstore.Store, fresh bool, err error) {
	fresh = s.Fetch(ctx)
	if err := ctx.Err(); err != nil {
		return store, false, err
	}
	store, err = s.Open(ctx)
	if err != nil {
		return store, fresh, err
	}
	return store.InSession(sessionOf(req.Params.Meta)), fresh, nil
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

func (s *server) wasSent(msg jsonrpc.Message) {
	res, ok := msg.(*jsonrpc.Response)
	if !ok || res.Error != nil {
		return
	}
	var result struct {
		Meta map[string]any `json:"_meta"`
	}
	if json.Unmarshal(res.Result, &result) != nil {
		return
	}
	id, _ := result.Meta[sentKey].(string)
	s.mu.Lock()
	then := s.sent[id]
	delete(s.sent, id)
	s.mu.Unlock()
	if then != nil {
		then()
	}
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
	return &connection{Connection: c, s: t.s}, nil
}

type connection struct {
	mcp.Connection
	s *server
}

func (c *connection) Write(ctx context.Context, msg jsonrpc.Message) error {
	if err := c.Connection.Write(ctx, msg); err != nil {
		return fmt.Errorf("the client did not get a message: %w", err)
	}
	c.s.wasSent(msg)
	return nil
}
