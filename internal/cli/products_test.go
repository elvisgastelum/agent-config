package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestOtherCommandsRefuseTheProductsFlags(t *testing.T) {
	contentEnv(t)
	saveInstalls(t, "", "sprint")
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"install", "--path", "x"}, "error: --path only applies to run company\n" + usageTailFor("install")},
		{[]string{"status", "--name", "x"}, "error: --name only applies to run products\n" + usageTailFor("status")},
		{[]string{"status", "--prd-path", "x"}, "error: --prd-path only applies to run products\n" + usageTailFor("status")},
		{[]string{"status", "--saas-default", "n/a"}, "error: --saas-default only applies to run products\n" + usageTailFor("status")},
		{[]string{"catalog", "--url-template", "x"}, "error: --url-template only applies to run products and run company\n" + usageTailFor("catalog")},
		{[]string{"self-update", "--path", "x"}, "error: --path only applies to run company\n" + usageTailFor("self-update")},
		{[]string{"run", "fix-claude-code", "--name", "x"}, "error: --name only applies to run products\n" + usageTailFor("fix-claude-code")},
		{[]string{"--name", "x"}, "error: --name only applies to run products\n" + usageTailFor("list")},
		{[]string{"run", "delegate", "read", "--path", "x", "task"}, "error: --path does not apply to run delegate\n" + usageTailFor("delegate")},
		{[]string{"status", "--tier", "fast"}, "error: --tier only applies to run delegate\n" + usageTailFor("status")},
		{[]string{"run", "products", "list", "--pre"}, "error: --pre only applies to self-update\n" + usageTailFor("products")},
		{[]string{"run", "products", "list", "--tier", "fast"}, "error: --tier only applies to run delegate\n" + usageTailFor("products")},
		{[]string{"run", "company", "show", "--binary", "x"}, "error: --binary only applies to run fix-claude-code\n" + usageTailFor("company")},
		{[]string{"run", "company", "show", "--runtime", "x"}, "error: --runtime does not apply to run company\n" + usageTailFor("company")},
		{[]string{"run", "products", "list", "--yes"}, "error: --yes does not apply to run products\n" + usageTailFor("products")},
	}
	for _, tt := range tests {
		code, out, errs := run(tt.args...)
		if code != ExitUsage || out != "" || errs != tt.want {
			t.Errorf("%v: code=%d stdout=%q stderr=%q, want stderr %q", tt.args, code, out, errs, tt.want)
		}
	}
}

// writeDesignRootConfig writes a config.json holding design_root (when non-empty) and the item
// sprint, which `agi run` needs installed.
func writeDesignRootConfig(t *testing.T, home, root string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	dir := filepath.Join(home, ".config", "agent-config")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{"catalog": []any{map[string]any{"item": "sprint", "runtimes": []string{"claude"}, "settings": map[string]any{}}}}
	if root != "" {
		doc["design_root"] = root
	}
	body, _ := json.Marshal(doc)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), body, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestProductsListJSONDesignRoot(t *testing.T) {
	home := contentEnv(t)
	root := filepath.ToSlash(filepath.Join(home, "designs"))
	writeDesignRootConfig(t, home, root)
	var got map[string]any
	if err := json.Unmarshal([]byte(runOK(t, "run", "products", "list", "--json")), &got); err != nil {
		t.Fatal(err)
	}
	if got["design_root"] != root {
		t.Errorf("design_root = %v, want %q", got["design_root"], root)
	}
}

func TestProductsListJSONNoDesignRoot(t *testing.T) {
	home := contentEnv(t)
	writeDesignRootConfig(t, home, "")
	var got map[string]any
	if err := json.Unmarshal([]byte(runOK(t, "run", "products", "list", "--json")), &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["design_root"]; ok {
		t.Errorf("design_root present without config: %v", got["design_root"])
	}
}
