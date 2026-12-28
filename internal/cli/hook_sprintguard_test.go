package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/hookfixtures"
	"github.com/elvisgastelum/agent-config/internal/products"
)

// sprintGuardCase is one case of testdata/hooks/sprint-guard.json, a Go-only suite with its own
// schema: {sandbox} stands for the per-case sandbox folder wherever it appears.
type sprintGuardCase struct {
	Name       string            `json:"name"`
	Transcript []json.RawMessage `json:"transcript"`
	Repos      map[string]struct {
		Origin bool `json:"origin"`
		// OriginURL replaces the default origin URL https://example.invalid/<folder>.git.
		OriginURL string `json:"origin_url"`
		// PushURL, when set, is origin's remote.origin.pushurl.
		PushURL string `json:"push_url"`
	} `json:"repos"`
	// Company, when set, is the company block of products.json.
	Company *struct {
		Path   string `json:"path"`
		Remote string `json:"remote"`
	} `json:"company"`
	Products []struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		PRDPath   string `json:"prd_path"`
		PRDRemote string `json:"prd_remote"`
	} `json:"products"`
	// Files are created empty (with their parent folders) before Links.
	Files []string `json:"files"`
	// Links maps a symlink path to its target; the target may not exist.
	Links     map[string]string `json:"links"`
	Cwd       string            `json:"cwd"`
	ToolName  string            `json:"tool_name"`
	ToolInput map[string]any    `json:"tool_input"`
	Decision  string            `json:"decision"`
	Reason    string            `json:"reason"`
}

func loadSprintGuardCases(t *testing.T) ([]json.RawMessage, int) {
	t.Helper()
	dir, err := hookfixtures.Dir()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "sprint-guard.json"))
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
	if suite.Name != "sprint-guard" {
		t.Fatalf("suite name %q", suite.Name)
	}
	const want = 117
	if len(suite.Cases) != want {
		t.Fatalf("%d sprint-guard cases, want %d", len(suite.Cases), want)
	}
	return suite.Cases, want
}

// TestHookReplaysSprintGuard replays testdata/hooks/sprint-guard.json through `agi run hook sprint-guard`
// in process: each case builds a sandbox with git repositories (with or without an origin
// remote), a products.json under HOME and a transcript, then checks stdout, stderr and the exit
// code.
func TestHookReplaysSprintGuard(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the sprint-guard fixtures use POSIX paths and commands")
	}
	raws, _ := loadSprintGuardCases(t)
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
			var c sprintGuardCase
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
			for _, f := range c.Files {
				if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(f, nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for link, target := range c.Links {
				if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, link); err != nil {
					t.Fatal(err)
				}
			}
			file := &products.File{}
			for _, p := range c.Products {
				file.Products = append(file.Products, products.Product{ID: p.ID, Name: p.Name, PRDPath: p.PRDPath, PRDRemote: p.PRDRemote})
			}
			if c.Company != nil {
				file.Company = &products.Company{Path: c.Company.Path, Remote: c.Company.Remote}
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
			code, out, errs := run("run", "hook", "sprint-guard")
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
