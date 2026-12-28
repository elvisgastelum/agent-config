package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestOtherCommandsRefuseTheProductsFlags(t *testing.T) {
	withOldNames(t, "delegate", "fix-claude-code", "products", "company")
	contentEnv(t)
	hint := "Run agent-config --help for usage.\n"
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"install", "--path", "x"}, "error: --path only applies to company\n" + hint},
		{[]string{"status", "--name", "x"}, "error: --name only applies to products\n" + hint},
		{[]string{"status", "--prd-path", "x"}, "error: --prd-path only applies to products\n" + hint},
		{[]string{"status", "--saas-default", "n/a"}, "error: --saas-default only applies to products\n" + hint},
		{[]string{"catalog", "--url-template", "x"}, "error: --url-template only applies to products and company\n" + hint},
		{[]string{"self-update", "--path", "x"}, "error: --path only applies to company\n" + hint},
		{[]string{"fix-claude-code", "--name", "x"}, "error: --name only applies to products\n" + hint},
		{[]string{"--name", "x"}, "error: --name only applies to products\n" + hint},
		{[]string{"delegate", "read", "--path", "x", "task"}, "error: --path does not apply to delegate\n" + hint},
		{[]string{"status", "--tier", "fast"}, "error: --tier only applies to delegate\n" + hint},
		{[]string{"products", "list", "--pre"}, "error: --pre only applies to self-update\n" + hint},
		{[]string{"products", "list", "--tier", "fast"}, "error: --tier only applies to delegate\n" + hint},
		{[]string{"company", "show", "--binary", "x"}, "error: --binary only applies to fix-claude-code\n" + hint},
		{[]string{"company", "show", "--runtime", "x"}, "error: --runtime does not apply to company\n" + hint},
		{[]string{"products", "list", "--yes"}, "error: --yes does not apply to products\n" + hint},
	}
	for _, tt := range tests {
		code, out, errs := run(tt.args...)
		if code != ExitUsage || out != "" || errs != tt.want {
			t.Errorf("%v: code=%d stdout=%q stderr=%q, want stderr %q", tt.args, code, out, errs, tt.want)
		}
	}
}

// writeDesignRootConfig writes a config.json holding only design_root (when non-empty).
func writeDesignRootConfig(t *testing.T, home, root string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	if root == "" {
		return
	}
	dir := filepath.Join(home, ".config", "agent-config")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"design_root": root})
	if err := os.WriteFile(filepath.Join(dir, "config.json"), body, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestProductsListJSONDesignRoot(t *testing.T) {
	home := contentEnv(t)
	root := filepath.ToSlash(filepath.Join(home, "designs"))
	writeDesignRootConfig(t, home, root)
	var got map[string]any
	if err := json.Unmarshal([]byte(runOK(t, "products", "list", "--json")), &got); err != nil {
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
	if err := json.Unmarshal([]byte(runOK(t, "products", "list", "--json")), &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["design_root"]; ok {
		t.Errorf("design_root present without config: %v", got["design_root"])
	}
}
