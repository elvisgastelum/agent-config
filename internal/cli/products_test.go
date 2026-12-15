package cli

import "testing"

func TestOtherCommandsRefuseTheProductsFlags(t *testing.T) {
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
