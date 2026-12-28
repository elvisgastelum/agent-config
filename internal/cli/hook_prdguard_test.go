package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/hookfixtures"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/products"
)

// prdGuardCase is one case of testdata/hooks/prd-guard.json, a Go-only suite with its own
// schema: {sandbox} stands for the per-case sandbox folder wherever it appears.
type prdGuardCase struct {
	Name       string            `json:"name"`
	Transcript []json.RawMessage `json:"transcript"`
	Repos      map[string]struct {
		Origin bool `json:"origin"`
		// OriginURL replaces the default origin URL https://example.invalid/<folder>.git.
		OriginURL string `json:"origin_url"`
		// PushURL, when set, is origin's remote.origin.pushurl.
		PushURL string `json:"push_url"`
	} `json:"repos"`
	Products []struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		PRDPath   string `json:"prd_path"`
		PRDRemote string `json:"prd_remote"`
	} `json:"products"`
	Cwd       string         `json:"cwd"`
	ToolName  string         `json:"tool_name"`
	ToolInput map[string]any `json:"tool_input"`
	Decision  string         `json:"decision"`
	Reason    string         `json:"reason"`
}

func loadPRDGuardCases(t *testing.T) ([]json.RawMessage, int) {
	t.Helper()
	dir, err := hookfixtures.Dir()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "prd-guard.json"))
	if err != nil {
		t.Fatal(err)
	}
	var suite struct {
		Name  string            `json:"name"`
		Cases []json.RawMessage `json:"cases"`
	}
	if err := json.Unmarshal(data, &suite); err != nil {
		t.Fatal(err)
	}
	if suite.Name != "prd-guard" {
		t.Fatalf("suite name %q", suite.Name)
	}
	const want = 196
	if len(suite.Cases) != want {
		t.Fatalf("%d prd-guard cases, want %d", len(suite.Cases), want)
	}
	return suite.Cases, want
}

// gitSetup runs git in dir with the user's and the system's git config out of the way.
func gitSetup(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(paths.FromOS().Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// TestHookReplaysPRDGuard replays testdata/hooks/prd-guard.json through `agi run hook prd-guard`
// in process: each case builds a sandbox with git repositories (with or without an origin
// remote), a products.json under HOME and a transcript, then checks stdout, stderr and the exit
// code.
func TestHookReplaysPRDGuard(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the prd-guard fixtures use POSIX paths and commands")
	}
	raws, _ := loadPRDGuardCases(t)
	for _, raw := range raws {
		var name struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(raw, &name); err != nil {
			t.Fatal(err)
		}
		t.Run(name.Name, func(t *testing.T) {
			sandbox, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			quoted, _ := json.Marshal(sandbox)
			text := strings.ReplaceAll(string(raw), "{sandbox}", strings.Trim(string(quoted), `"`))
			var c prdGuardCase
			if err := json.Unmarshal([]byte(text), &c); err != nil {
				t.Fatal(err)
			}

			home := filepath.Join(sandbox, "home")
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("CLAUDE_CONFIG_DIR", "")
			for dir, repo := range c.Repos {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				gitSetup(t, dir, "init", "-q")
				if repo.Origin {
					url := repo.OriginURL
					if url == "" {
						url = "https://example.invalid/" + filepath.Base(dir) + ".git"
					}
					gitSetup(t, dir, "remote", "add", "origin", url)
					if repo.PushURL != "" {
						gitSetup(t, dir, "config", "remote.origin.pushurl", repo.PushURL)
					}
				}
			}
			file := &products.File{}
			for _, p := range c.Products {
				file.Products = append(file.Products, products.Product{ID: p.ID, Name: p.Name, PRDPath: p.PRDPath, PRDRemote: p.PRDRemote})
			}
			path, err := products.DefaultPath()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := products.Save(path, file); err != nil {
				t.Fatal(err)
			}

			var lines []string
			for _, e := range c.Transcript {
				var line bytes.Buffer
				if err := json.Compact(&line, e); err != nil {
					t.Fatal(err)
				}
				lines = append(lines, line.String())
			}
			transcript := filepath.Join(sandbox, "transcript.jsonl")
			if err := os.WriteFile(transcript, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			stdin, err := json.Marshal(map[string]any{
				"session_id": "s", "transcript_path": transcript, "cwd": c.Cwd,
				"hook_event_name": "PreToolUse", "tool_name": c.ToolName, "tool_input": c.ToolInput,
			})
			if err != nil {
				t.Fatal(err)
			}

			t.Chdir(c.Cwd)
			withStdin(t, string(stdin))
			code, out, errs := run("run", "hook", "prd-guard")
			want := ""
			if c.Decision == "deny" {
				// The hook writes < and > as they are, so the expected JSON does too.
				var buf bytes.Buffer
				enc := json.NewEncoder(&buf)
				enc.SetEscapeHTML(false)
				_ = enc.Encode(c.Reason)
				reason := bytes.TrimRight(buf.Bytes(), "\n")
				want = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":` + string(reason) + `}}`
			} else if c.Decision != "allow" {
				t.Fatalf("decision %q", c.Decision)
			}
			if code != 0 || errs != "" || out != want {
				t.Errorf("got code %d stdout %q stderr %q\nwant code 0 stdout %q stderr \"\"", code, out, errs, want)
			}
		})
	}
}
