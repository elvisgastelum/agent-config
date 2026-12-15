package products

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// absDir is an absolute path on the host OS; absJSON is its JSON-escaped form for embedding
// between quotes in a document.
func absDir(t *testing.T) (string, string) {
	t.Helper()
	d := t.TempDir()
	b, _ := json.Marshal(d)
	return d, strings.Trim(string(b), `"`)
}

func writeDoc(t *testing.T, doc string) string {
	t.Helper()
	_, esc := absDir(t)
	doc = strings.ReplaceAll(doc, "ABS", esc)
	p := filepath.Join(t.TempDir(), "products.json")
	if err := os.WriteFile(p, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

const (
	okProduct = `{"id":"yoomi","prd_path":"ABS"}`
	satMsg    = `saas_default "global" is invalid; allowed: all-tenants, configurable, single-tenant, n/a`
)

func TestLoadErrors(t *testing.T) {
	cases := []struct{ name, doc, want string }{
		{"invalid json", `{`, `invalid JSON: unexpected end of JSON input`},
		{"top array", `[]`, `the top level must be an object`},
		{"top string", `"x"`, `the top level must be an object`},
		{"version missing", `{}`, `missing "version"; this agent-config reads version 1`},
		{"version 2", `{"version":2}`, `unsupported version 2; this agent-config reads version 1`},
		{"version fraction", `{"version":1.5}`, `unsupported version 1.5; this agent-config reads version 1`},
		{"version string", `{"version":"1"}`, `unsupported version "1"; this agent-config reads version 1`},
		{"products missing", `{"version":1}`, `"products" must be an array`},
		{"products object", `{"version":1,"products":{}}`, `"products" must be an array`},
		{"product not object", `{"version":1,"products":[` + okProduct + `,3]}`, `products[1] must be an object`},
		{"company not object", `{"version":1,"products":[],"company":[]}`, `"company" must be an object`},
		{"unknown top", `{"version":1,"products":[],"x":1}`, `unknown key "x" in the top level`},
		{"unknown product", `{"version":1,"products":[{"id":"a","prd_dir":"x"}]}`, `unknown key "prd_dir" in products[0]`},
		{"unknown company", `{"version":1,"products":[],"company":{"dir":"x"}}`, `unknown key "dir" in company`},
		{"type product", `{"version":1,"products":[` + okProduct + `,{"id":"b","name":5}]}`, `products[1].name must be a string`},
		{"type company", `{"version":1,"products":[],"company":{"path":5}}`, `company.path must be a string`},
		{"duplicate", `{"version":1,"products":[` + okProduct + `,` + okProduct + `]}`, `duplicate product id "yoomi"`},
		{"id invalid", `{"version":1,"products":[{"id":"Yoomi","prd_path":"ABS"}]}`, `products[0].id "Yoomi" is not a valid product id; use 1-32 lowercase letters, digits and hyphens, starting with a letter, not ending with a hyphen`},
		{"id missing", `{"version":1,"products":[{"prd_path":"ABS"}]}`, `products[0].id "" is not a valid product id; use 1-32 lowercase letters, digits and hyphens, starting with a letter, not ending with a hyphen`},
		{"prd_path missing", `{"version":1,"products":[{"id":"a"}]}`, `products[0].prd_path is missing`},
		{"prd_path empty", `{"version":1,"products":[{"id":"a","prd_path":""}]}`, `products[0].prd_path is missing`},
		{"prd_path relative", `{"version":1,"products":[{"id":"a","prd_path":"rel/x"}]}`, `products[0].prd_path "rel/x" must be an absolute path`},
		{"name empty", `{"version":1,"products":[{"id":"a","prd_path":"ABS","name":""}]}`, `products[0].name must not be empty`},
		{"scheme", `{"version":1,"products":[{"id":"a","prd_path":"ABS","url_template":"ftp://x/{slug}"}]}`, `products[0].url_template "ftp://x/{slug}" must start with https:// or http://`},
		{"brace", `{"version":1,"products":[{"id":"a","prd_path":"ABS","url_template":"https://x/{{slug}}"}]}`, `products[0].url_template "https://x/{{slug}}" has an unmatched brace`},
		{"placeholder", `{"version":1,"products":[{"id":"a","prd_path":"ABS","url_template":"https://x/{slug}/{foo}"}]}`, `products[0].url_template has unknown placeholder "{foo}"; allowed: {product}, {slug}`},
		{"placeholder empty", `{"version":1,"products":[{"id":"a","prd_path":"ABS","url_template":"https://x/{}"}]}`, `products[0].url_template has unknown placeholder "{}"; allowed: {product}, {slug}`},
		{"no slug", `{"version":1,"products":[{"id":"a","prd_path":"ABS","url_template":"https://x/{product}"}]}`, `products[0].url_template "https://x/{product}" must contain {slug}`},
		{"saas", `{"version":1,"products":[` + okProduct + `,{"id":"b","prd_path":"ABS","saas_default":"global"}]}`, `products[1].` + satMsg},
		{"company path missing", `{"version":1,"products":[],"company":{}}`, `company.path is missing`},
		{"company path relative", `{"version":1,"products":[],"company":{"path":"x"}}`, `company.path "x" must be an absolute path`},
		{"company product placeholder", `{"version":1,"products":[],"company":{"path":"ABS","url_template":"https://x/{product}/{slug}"}}`, `company.url_template has unknown placeholder "{product}"; allowed: {slug}`},
		// Check order.
		{"version beats unknown key", `{"version":2,"zzz":1}`, `unsupported version 2; this agent-config reads version 1`},
		{"products array beats unknown key", `{"zzz":1,"version":1}`, `"products" must be an array`},
		{"unknown key beats value error", `{"version":1,"products":[{"id":"BAD","zzz":1}]}`, `unknown key "zzz" in products[0]`},
		{"unknown key beats type", `{"version":1,"products":[{"name":5,"zzz":1}]}`, `unknown key "zzz" in products[0]`},
		{"first unknown key in file order", `{"version":1,"products":[{"b":1,"a":2}]}`, `unknown key "b" in products[0]`},
		{"type beats duplicate", `{"version":1,"products":[` + okProduct + `,` + okProduct + `,{"name":1}]}`, `products[2].name must be a string`},
		{"duplicate beats value", `{"version":1,"products":[{"id":"a"},{"id":"a"}]}`, `duplicate product id "a"`},
		{"first product error wins", `{"version":1,"products":[{"id":"a","prd_path":"rel"},{"id":"B"}]}`, `products[0].prd_path "rel" must be an absolute path`},
		{"product keys in schema order", `{"version":1,"products":[{"saas_default":"x","name":"","id":"a","prd_path":"ABS"}]}`, `products[0].name must not be empty`},
		{"products before company", `{"version":1,"company":{"path":"x"},"products":[{"id":"a"}]}`, `products[0].prd_path is missing`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := writeDoc(t, c.doc)
			f, err := Load(p)
			var fe *FileError
			if !errors.As(err, &fe) {
				t.Fatalf("want *FileError, got %v (file %v)", err, f)
			}
			if want := p + ": " + c.want; err.Error() != want {
				t.Fatalf("got  %q\nwant %q", err.Error(), want)
			}
		})
	}
}

func TestLoadUnreadable(t *testing.T) {
	var fe *FileError
	_, err := Load(t.TempDir()) // a directory
	if !errors.As(err, &fe) {
		t.Fatalf("want *FileError, got %v", err)
	}
}

func TestLoadMissingFileIsEmpty(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sub", "products.json")
	f, err := Load(p)
	if err != nil || f == nil || len(f.Products) != 0 || f.Company != nil {
		t.Fatalf("got %+v, %v", f, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "sub")); !os.IsNotExist(err) {
		t.Fatal("Load created something")
	}
}

func TestLoadValid(t *testing.T) {
	p := writeDoc(t, `{"version":1,"products":[{"id":"boxha","name":"Boxha Boox","prd_path":"ABS","url_template":"https://d/{product}/{slug}","saas_default":"n/a"},{"id":"yoomi","prd_path":"ABS"}],"company":{"path":"ABS","url_template":"http://d/c/{slug}"}}`)
	f, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Products) != 2 || f.Products[0].Name != "Boxha Boox" || f.Products[0].SaaSDefault != "n/a" ||
		f.Products[0].URLTemplate != "https://d/{product}/{slug}" || f.Products[1].Name != "" ||
		f.Company == nil || f.Company.URLTemplate != "http://d/c/{slug}" {
		t.Fatalf("unexpected %+v", f)
	}
}

func TestValidators(t *testing.T) {
	long := "a" + strings.Repeat("b", 32)
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"id ok", ValidateID("id", "a"), ""},
		{"id ok 32", ValidateID("id", "a"+strings.Repeat("1", 30)+"z"), ""},
		{"id ok hyphen", ValidateID("id", "a-b"), ""},
		{"id upper", ValidateID("id", "Yoomi"), `id "Yoomi" is not a valid product id; use 1-32 lowercase letters, digits and hyphens, starting with a letter, not ending with a hyphen`},
		{"id empty", ValidateID("id", ""), `id "" is not a valid product id; use 1-32 lowercase letters, digits and hyphens, starting with a letter, not ending with a hyphen`},
		{"id digit first", ValidateID("id", "1a"), `id "1a" is not a valid product id; use 1-32 lowercase letters, digits and hyphens, starting with a letter, not ending with a hyphen`},
		{"id trailing hyphen", ValidateID("id", "a-"), `id "a-" is not a valid product id; use 1-32 lowercase letters, digits and hyphens, starting with a letter, not ending with a hyphen`},
		{"id too long", ValidateID("id", long), `id "` + long + `" is not a valid product id; use 1-32 lowercase letters, digits and hyphens, starting with a letter, not ending with a hyphen`},
		{"path empty", ValidatePath("--prd-path", ""), `--prd-path is missing`},
		{"path relative", ValidatePath("--path", "x"), `--path "x" must be an absolute path`},
		{"path ok", ValidatePath("--path", t.TempDir()), ""},
		{"name empty", ValidateName("--name", ""), `--name must not be empty`},
		{"name ok", ValidateName("--name", "X"), ""},
		{"url scheme", ValidateProductURLTemplate("--url-template", "x"), `--url-template "x" must start with https:// or http://`},
		{"url brace open", ValidateProductURLTemplate("--url-template", "https://x/{slug"), `--url-template "https://x/{slug" has an unmatched brace`},
		{"url brace close", ValidateProductURLTemplate("--url-template", "https://x/}{slug}"), `--url-template "https://x/}{slug}" has an unmatched brace`},
		{"url placeholder", ValidateProductURLTemplate("--url-template", "https://x/{a}{slug}"), `--url-template has unknown placeholder "{a}"; allowed: {product}, {slug}`},
		{"url no slug", ValidateProductURLTemplate("--url-template", "https://x/"), `--url-template "https://x/" must contain {slug}`},
		{"url ok", ValidateProductURLTemplate("--url-template", "https://x/{product}/{slug}"), ""},
		{"company url placeholder", ValidateCompanyURLTemplate("--url-template", "https://x/{product}"), `--url-template has unknown placeholder "{product}"; allowed: {slug}`},
		{"company url ok", ValidateCompanyURLTemplate("--url-template", "https://x/{slug}"), ""},
		{"saas bad", ValidateSaaSDefault("--saas-default", "global"), `--saas-default "global" is invalid; allowed: all-tenants, configurable, single-tenant, n/a`},
		{"saas ok", ValidateSaaSDefault("--saas-default", "single-tenant"), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.want == "" {
				if c.err != nil {
					t.Fatalf("unexpected %v", c.err)
				}
				return
			}
			if c.err == nil || c.err.Error() != c.want {
				t.Fatalf("got %v\nwant %q", c.err, c.want)
			}
		})
	}
}

func specFile(t *testing.T) *File {
	d, _ := absDir(t)
	return &File{
		Products: []Product{
			{ID: "yoomi", Name: "Yoomi", PRDPath: d, URLTemplate: "https://d/yoomi/{slug}"},
			{ID: "boxha", Name: "Boxha Boox", PRDPath: d, URLTemplate: "https://d/boxha/{slug}", SaaSDefault: "n/a"},
		},
		Company: &Company{Path: d, URLTemplate: "https://d/company/{slug}"},
	}
}

func TestSaveBytes(t *testing.T) {
	f := specFile(t)
	d := f.Company.Path
	p := filepath.Join(t.TempDir(), "products.json")
	if err := Save(p, f); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	q, _ := json.Marshal(d)
	dq := string(q)
	want := `{
  "version": 1,
  "products": [
    {
      "id": "boxha",
      "name": "Boxha Boox",
      "prd_path": ` + dq + `,
      "url_template": "https://d/boxha/{slug}",
      "saas_default": "n/a"
    },
    {
      "id": "yoomi",
      "name": "Yoomi",
      "prd_path": ` + dq + `,
      "url_template": "https://d/yoomi/{slug}"
    }
  ],
  "company": {
    "path": ` + dq + `,
    "url_template": "https://d/company/{slug}"
  }
}
`
	if string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if f.Products[0].ID != "yoomi" {
		t.Fatal("Save reordered the caller's slice")
	}
}

func TestSaveOmitsOptionalAndEmpty(t *testing.T) {
	d, _ := absDir(t)
	p := filepath.Join(t.TempDir(), "products.json")
	if err := Save(p, &File{}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	if string(got) != "{\n  \"version\": 1,\n  \"products\": []\n}\n" {
		t.Fatalf("got %q", got)
	}
	if err := Save(p, &File{Products: []Product{{ID: "a", PRDPath: d}}, Company: &Company{Path: d}}); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(p)
	for _, k := range []string{`"name"`, `"url_template"`, `"saas_default"`, "null", `""`} {
		if strings.Contains(string(got), k) {
			t.Fatalf("%s written: %s", k, got)
		}
	}
}

func TestSaveRoundTripCreatesFolderNoTemp(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	p := filepath.Join(dir, "products.json")
	f := specFile(t)
	if err := Save(p, f); err != nil {
		t.Fatal(err)
	}
	g, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Products) != 2 || g.Products[0].ID != "boxha" || g.Products[1] != f.Products[0] || *g.Company != *f.Company {
		t.Fatalf("round trip mismatch: %+v", g)
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 || ents[0].Name() != "products.json" {
		t.Fatalf("leftover files: %v", ents)
	}
}

func TestSaveValidates(t *testing.T) {
	d, _ := absDir(t)
	cases := []struct {
		name string
		f    *File
		want string
	}{
		{"id", &File{Products: []Product{{ID: "ok", PRDPath: d}, {ID: "Bad", PRDPath: d}}}, `products[1].id "Bad" is not a valid product id; use 1-32 lowercase letters, digits and hyphens, starting with a letter, not ending with a hyphen`},
		{"prd_path", &File{Products: []Product{{ID: "a"}}}, `products[0].prd_path is missing`},
		{"saas", &File{Products: []Product{{ID: "a", PRDPath: d, SaaSDefault: "global"}}}, `products[0].` + satMsg},
		{"duplicate", &File{Products: []Product{{ID: "a", PRDPath: d}, {ID: "a", PRDPath: d}}}, `duplicate product id "a"`},
		{"company", &File{Company: &Company{Path: "x"}}, `company.path "x" must be an absolute path`},
		{"company url", &File{Company: &Company{Path: d, URLTemplate: "https://x/"}}, `company.url_template "https://x/" must contain {slug}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "products.json")
			err := Save(p, c.f)
			var fe *FileError
			if !errors.As(err, &fe) || err.Error() != p+": "+c.want {
				t.Fatalf("got %v\nwant %q", err, p+": "+c.want)
			}
			if _, e := os.Stat(p); !os.IsNotExist(e) {
				t.Fatal("invalid Save wrote a file")
			}
		})
	}
}

func TestMarshalJSON(t *testing.T) {
	b, _ := json.Marshal(Product{ID: "a", PRDPath: "/p", SaaSDefault: "n/a"})
	if string(b) != `{"id":"a","prd_path":"/p","saas_default":"n/a"}` {
		t.Fatalf("got %s", b)
	}
	b, _ = json.Marshal(Company{Path: "/c"})
	if string(b) != `{"path":"/c"}` {
		t.Fatalf("got %s", b)
	}
}

func TestDefaultPath(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	p, err := DefaultPath()
	if err != nil || p != filepath.Join(xdg, "agent-config", "products.json") {
		t.Fatalf("got %q, %v", p, err)
	}
}

func TestSaveKeepsAmpersandUnescaped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "products.json")
	f := &File{Products: []Product{{ID: "a", PRDPath: t.TempDir(), URLTemplate: "https://h/{slug}?a=1&b=<2>"}}}
	if err := Save(path, f); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "?a=1&b=<2>") {
		t.Fatalf("escaped: %s", b)
	}
}
