package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/elvisgastelum/agent-config/internal/content"
)

// sockets counts the open sockets of this process, 0 where /proc does not say.
func sockets() (n int) {
	fds, _ := os.ReadDir("/proc/self/fd")
	for _, fd := range fds {
		if to, err := os.Readlink("/proc/self/fd/" + fd.Name()); err == nil && strings.HasPrefix(to, "socket:") {
			n++
		}
	}
	return n
}

// TestMCP: the command serves the folder it is started in: a client lists and calls the tools, next offers only the
// tickets of the repository, stdout has protocol messages only, and no socket is opened.
func TestMCP(t *testing.T) {
	r, a, b, on := syncMachines(t)
	r.A.Git("-C", a.Dir, "remote", "add", "origin", "https://git.example.com/team/app.git")
	r.B.Git("-C", b.Dir, "remote", "add", "origin", "https://git.example.com/team/api.git")
	t1, t2 := claimFixture(t)
	mustRun(t, "run", "query", "UPDATE tickets SET repo = 'git.example.com/team/app' WHERE id = '"+t1+"'")
	mustRun(t, "run", "query", "UPDATE tickets SET repo = 'git.example.com/team/api' WHERE id = '"+t2+"'")
	mustRun(t, "run", "query", "UPDATE plan SET status = 'written'")

	before := sockets()
	for _, m := range []struct {
		use        func()
		has, hasNo string
	}{{func() { on(r.A, a) }, "SHOP-1", "SHOP-2"}, {func() { on(r.B, b) }, "SHOP-2", "SHOP-1"}} {
		m.use()
		inR, inW := io.Pipe()
		outR, outW := io.Pipe()
		var out, errs bytes.Buffer
		code := make(chan int, 1)
		go func() {
			code <- executeWith([]string{"run", "mcp"}, inR, io.MultiWriter(outW, &out), &errs)
			_ = outW.Close()
		}()
		c, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), &mcp.IOTransport{Reader: outR, Writer: inW}, nil)
		if err != nil {
			t.Fatal(err)
		}
		tools, err := c.ListTools(t.Context(), nil)
		if err != nil || len(tools.Tools) != len(content.MCPReadTools())+len(content.MCPWriteTools()) {
			t.Errorf("tools %v, %v", tools, err)
		}
		for tool, want := range map[string]string{"next": "ticket " + m.has, "inbox": "no updates for this session"} {
			res, err := c.CallTool(t.Context(), &mcp.CallToolParams{Name: tool})
			if err != nil || res.IsError {
				t.Fatalf("%s: %+v, %v", tool, res, err)
			}
			if text := res.Content[0].(*mcp.TextContent).Text; !strings.Contains(text, want) || strings.Contains(text, m.hasNo) {
				t.Errorf("%s:\n%s", tool, text)
			}
		}
		if runtime.GOOS == "linux" && sockets() != before {
			t.Errorf("%d sockets, before the server %d", sockets(), before)
		}
		_ = c.Close()
		if got := <-code; got != ExitOK {
			t.Errorf("code %d, stderr %q", got, errs.String())
		}
		for line := range strings.Lines(out.String()) {
			var msg struct{ JSONRPC string }
			if err := json.Unmarshal([]byte(line), &msg); err != nil || msg.JSONRPC != "2.0" {
				t.Errorf("stdout has %q", line)
			}
		}
	}

	if code, out, errs := run("run", "mcp", "x"); code != ExitUsage || out != "" || errs == "" {
		t.Errorf("a word: code=%d out=%q err=%q", code, out, errs)
	}
}
