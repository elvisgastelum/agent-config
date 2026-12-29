package planrepo

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestSyncUsesNoProviderTool: neither planrepo nor an internal package it imports, directly or not,
// imports the code that knows one git server from another.
func TestSyncUsesNoProviderTool(t *testing.T) {
	const module = "github.com/elvisgastelum/agent-config/"
	queue := []string{"internal/planrepo"}
	seen := map[string]bool{queue[0]: true}
	for len(queue) > 0 {
		pkg := queue[0]
		queue = queue[1:]
		files, err := filepath.Glob(filepath.Join("..", "..", filepath.FromSlash(pkg), "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: no Go files: %v", pkg, err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, spec := range f.Imports {
				path, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					t.Fatal(err)
				}
				dep, ok := strings.CutPrefix(path, module)
				if !ok || !strings.HasPrefix(dep, "internal/") {
					continue
				}
				if dep == "internal/provider" || dep == "internal/progress" {
					t.Errorf("%s imports %s", pkg, dep)
				}
				if !seen[dep] {
					seen[dep] = true
					queue = append(queue, dep)
				}
			}
		}
	}
}
