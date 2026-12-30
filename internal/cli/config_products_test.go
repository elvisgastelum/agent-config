package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigJSONPrintsDesignRoot(t *testing.T) {
	home := contentEnv(t)
	root := filepath.ToSlash(filepath.Join(home, "designs"))
	writeDesignRootConfig(t, home, root)
	var got struct {
		Config map[string]any `json:"config"`
	}
	if err := json.Unmarshal([]byte(runOK(t, "config", "--json")), &got); err != nil {
		t.Fatal(err)
	}
	if got.Config["design_root"] != root {
		t.Errorf("config.design_root = %v, want %q", got.Config["design_root"], root)
	}
}

// config.json keeps what this version does not know; products.json, beside it, refuses it.
// Neither command writes the other's file.
func TestConfigAndProductsSideBySide(t *testing.T) {
	home := sandbox(t)
	dir := filepath.Join(home, ".config/agent-config")
	configFile, productsFile := filepath.Join(dir, "config.json"), filepath.Join(dir, "products.json")
	writeFile(t, configFile, `{"laterKey": 1, "design_root": "/designs", "plans": {"tracking": "git"},
		"catalog": [{"item": "later-item", "runtimes": ["claude"], "settings": {}},
			{"item": "sprint", "runtimes": ["claude"], "settings": {}}]}`)

	before := readFile(t, configFile)
	writeFile(t, productsFile, `{"version":1,"products":[{"id":"shop","prd_path":`+jsonQuote(t.TempDir())+`}]}`)
	runWant(t, 0, "run", "products", "list")
	if got := readFile(t, configFile); got != before {
		t.Errorf("products list changed config.json:\n%s", got)
	}

	products := readFile(t, productsFile)
	runWant(t, 0, "install", "brief", "--runtime", "claude", "--yes")
	if got := readFile(t, productsFile); got != products {
		t.Errorf("install changed products.json:\n%s", got)
	}
	saved := readFile(t, configFile)
	for _, want := range []string{`"laterKey": 1`, `"design_root": "/designs"`, `"tracking": "git"`, `"later-item"`, `"brief"`} {
		if strings.Count(saved, want) != 1 {
			t.Errorf("config.json has %d of %s:\n%s", strings.Count(saved, want), want, saved)
		}
	}

	if err := os.WriteFile(productsFile, []byte(strings.Replace(products, "{", `{"laterKey": 1,`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := run("run", "products", "list"); code == 0 || !strings.Contains(errs, "laterKey") {
		t.Errorf("unknown products.json key: code = %d, stderr = %q", code, errs)
	}
}
