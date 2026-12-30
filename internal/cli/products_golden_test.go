package cli

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/golden"
)

// updatingGoldens reports whether -update was given: rewrite the products and sprint goldens. The
// flag belongs to the golden package that apptest links into this test binary.
func updatingGoldens() bool {
	f := flag.Lookup("update")
	return f != nil && f.Value.String() == "true"
}

// productsGoldenDir is absolute because every test changes the working directory.
var productsGoldenDir = func() string {
	d, err := filepath.Abs("../../testdata/golden/products")
	if err != nil {
		panic(err)
	}
	return d
}()

// splitCmd splits a cmd file line on spaces; a double-quoted run is one argument, so "" is an
// empty argument and "Boxha Boox" keeps its space.
func splitCmd(t *testing.T, line string) []string {
	t.Helper()
	var args []string
	var cur strings.Builder
	inQuote, started := false, false
	for _, r := range line {
		switch {
		case r == '"':
			inQuote, started = !inQuote, true
		case r == ' ' && !inQuote:
			if started {
				args = append(args, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(r)
			started = true
		}
	}
	if started {
		args = append(args, cur.String())
	}
	if len(args) == 0 || args[0] != "agent-config" {
		t.Fatalf("cmd %q must start with agent-config", line)
	}
	return args[1:]
}

// jsonEscape is s as it appears inside a JSON string.
func jsonEscape(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}

var tokenTail = regexp.MustCompile(`<(?:HOME|CWD)>[^\s"'<>]*`)

// normalizeProducts writes the temporary HOME and CWD as <HOME> and <CWD>, in their native and
// JSON-escaped forms, and the separators after a token as "/".
func normalizeProducts(s string, home, cwd string) string {
	for _, p := range []struct{ path, token string }{{home, "<HOME>"}, {cwd, "<CWD>"}} {
		for _, form := range []string{jsonEscape(p.path), p.path} {
			s = strings.ReplaceAll(s, form, p.token)
		}
	}
	return tokenTail.ReplaceAllStringFunc(s, func(m string) string {
		i := strings.Index(m, ">") + 1
		tail := strings.ReplaceAll(m[i:], `\\`, "/")
		return m[:i] + strings.ReplaceAll(tail, `\`, "/")
	})
}

func TestProductsGolden(t *testing.T) {
	flows, err := os.ReadDir(productsGoldenDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, flow := range flows {
		if !flow.IsDir() {
			continue
		}
		t.Run(flow.Name(), func(t *testing.T) { runProductsFlow(t, filepath.Join(productsGoldenDir, flow.Name())) })
	}
}

func runProductsFlow(t *testing.T, dir string) {
	home := contentEnv(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	saveInstalls(t, "", "sprint")
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, ".config", "agent-config", "products.json")

	if seed, err := os.ReadFile(filepath.Join(dir, "seed.json")); err == nil {
		seed = []byte(strings.ReplaceAll(string(seed), "<HOME>", jsonEscape(home)))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, seed, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var steps []string
	for _, e := range entries {
		if e.IsDir() {
			steps = append(steps, e.Name())
		}
	}
	sort.Strings(steps)
	for _, step := range steps {
		stepDir := filepath.Join(dir, step)
		raw, err := os.ReadFile(filepath.Join(stepDir, "cmd"))
		if err != nil {
			t.Fatal(err)
		}
		args := splitCmd(t, strings.TrimRight(string(raw), "\n"))
		code, stdout, stderr := run(args...)
		got := map[string]string{
			"stdout":    normalizeProducts(stdout, home, cwd),
			"stderr":    normalizeProducts(golden.UsageGuideLine(stderr), home, cwd),
			"exit_code": strconv.Itoa(code) + "\n",
		}
		if b, err := os.ReadFile(file); err == nil {
			got["products.json"] = normalizeProducts(string(b), home, cwd)
		}
		for _, name := range []string{"stdout", "stderr", "exit_code", "products.json"} {
			path := filepath.Join(stepDir, name)
			content, present := got[name]
			if updatingGoldens() {
				if present {
					if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
						t.Fatal(err)
					}
				} else if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
				continue
			}
			want, err := os.ReadFile(path)
			switch {
			case err != nil && present:
				t.Errorf("%s/%s: missing expected file, got %q", step, name, content)
			case err == nil && !present:
				t.Errorf("%s/%s: expected a file, the command left none", step, name)
			case err == nil && string(want) != content:
				t.Errorf("%s (%v) %s:\nwant %q\ngot  %q", step, args, name, string(want), content)
			}
		}
	}
}
