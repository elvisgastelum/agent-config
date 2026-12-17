// Package products reads, validates and writes products.json, the file that tells agent-config
// where each product keeps its PRDs and where the company keeps its sprint pages. The format
// and every message text are specified in docs/products.md.
package products

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/paths"
)

// Product is one products[] entry. An empty optional field means the key is unset.
type Product struct {
	ID          string
	Name        string
	PRDPath     string
	PRDRemote   string
	URLTemplate string
	SaaSDefault string
}

// Company is the company block. An empty URLTemplate or Remote means the key is unset.
type Company struct {
	Path        string
	URLTemplate string
	Remote      string
}

// File is the validated content of products.json. A missing file is the zero File.
type File struct {
	Products []Product
	Company  *Company
}

// FileError is a validation or read failure of products.json; Error() is the exact spec message.
type FileError struct{ msg string }

func (e *FileError) Error() string { return e.msg }

func fileErr(format string, a ...any) *FileError { return &FileError{msg: fmt.Sprintf(format, a...)} }

// MarshalJSON writes the written form: schema key order, unset optional keys left out.
func (p Product) MarshalJSON() ([]byte, error) {
	return marshalNoEscape(struct {
		ID          string `json:"id"`
		Name        string `json:"name,omitempty"`
		PRDPath     string `json:"prd_path"`
		PRDRemote   string `json:"prd_remote,omitempty"`
		URLTemplate string `json:"url_template,omitempty"`
		SaaSDefault string `json:"saas_default,omitempty"`
	}(p))
}

// MarshalJSON writes the written form: schema key order, unset url_template and remote left out.
func (c Company) MarshalJSON() ([]byte, error) {
	return marshalNoEscape(struct {
		Path        string `json:"path"`
		URLTemplate string `json:"url_template,omitempty"`
		Remote      string `json:"remote,omitempty"`
	}(c))
}

// marshalNoEscape is json.Marshal without HTML escaping, so a template keeps & < > as written.
func marshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// DefaultPath returns the products.json path, next to config.json.
func DefaultPath() (string, error) {
	cfg := paths.FromOS().ConfigPath()
	if !filepath.IsAbs(cfg) {
		return "", errors.New("cannot resolve the config folder: set HOME or XDG_CONFIG_HOME")
	}
	return filepath.Join(filepath.Dir(cfg), "products.json"), nil
}

const (
	idHint      = "use 1-32 lowercase letters, digits and hyphens, starting with a letter, not ending with a hyphen"
	saasAllowed = "all-tenants, configurable, single-tenant, n/a"
)

var idPattern = regexp.MustCompile(`^[a-z](?:[a-z0-9-]{0,30}[a-z0-9])?$`)

// ValidateID checks a product id.
func ValidateID(subject, v string) error {
	if !idPattern.MatchString(v) {
		return fmt.Errorf("%s %q is not a valid product id; %s", subject, v, idHint)
	}
	return nil
}

// ValidatePath checks a required absolute path.
func ValidatePath(subject, v string) error {
	if v == "" {
		return fmt.Errorf("%s is missing", subject)
	}
	if !filepath.IsAbs(v) {
		return fmt.Errorf("%s %q must be an absolute path", subject, v)
	}
	return nil
}

// ValidateName checks a display name that is present.
func ValidateName(subject, v string) error {
	if v == "" {
		return fmt.Errorf("%s must not be empty", subject)
	}
	return nil
}

// ValidateProductURLTemplate checks a products[].url_template (placeholders {product}, {slug}).
func ValidateProductURLTemplate(subject, v string) error {
	return validateTemplate(subject, v, true)
}

// ValidateCompanyURLTemplate checks company.url_template (placeholder {slug}).
func ValidateCompanyURLTemplate(subject, v string) error {
	return validateTemplate(subject, v, false)
}

func validateTemplate(subject, v string, product bool) error {
	if !strings.HasPrefix(v, "https://") && !strings.HasPrefix(v, "http://") {
		return fmt.Errorf("%s %q must start with https:// or http://", subject, v)
	}
	open := false
	for _, r := range v {
		switch {
		case r == '{' && open, r == '}' && !open:
			return fmt.Errorf("%s %q has an unmatched brace", subject, v)
		case r == '{':
			open = true
		case r == '}':
			open = false
		}
	}
	if open {
		return fmt.Errorf("%s %q has an unmatched brace", subject, v)
	}
	allowed := "{slug}"
	if product {
		allowed = "{product}, {slug}"
	}
	rest := v
	for {
		i := strings.IndexByte(rest, '{')
		if i < 0 {
			break
		}
		j := strings.IndexByte(rest[i:], '}') + i
		ph := rest[i : j+1]
		if ph != "{slug}" && !(product && ph == "{product}") {
			return fmt.Errorf("%s has unknown placeholder %q; allowed: %s", subject, ph, allowed)
		}
		rest = rest[j+1:]
	}
	if !strings.Contains(v, "{slug}") {
		return fmt.Errorf("%s %q must contain {slug}", subject, v)
	}
	return nil
}

// ValidateSaaSDefault checks a saas_default value.
func ValidateSaaSDefault(subject, v string) error {
	switch v {
	case "all-tenants", "configurable", "single-tenant", "n/a":
		return nil
	}
	return fmt.Errorf("%s %q is invalid; allowed: %s", subject, v, saasAllowed)
}

// rawProduct and rawCompany carry keys with presence (nil = absent) so that a present empty
// value is checked by the value rules while an absent optional key is not.
type rawProduct struct{ id, name, prd, remote, url, saas *string }
type rawCompany struct{ path, url, remote *string }

func val(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// checkProduct runs the value rules of one product in schema order; prefix is "<path>: products[i]".
func checkProduct(prefix string, p rawProduct) error {
	if err := ValidateID(prefix+".id", val(p.id)); err != nil {
		return err
	}
	if p.name != nil {
		if err := ValidateName(prefix+".name", *p.name); err != nil {
			return err
		}
	}
	if err := ValidatePath(prefix+".prd_path", val(p.prd)); err != nil {
		return err
	}
	if p.remote != nil {
		if err := ValidatePRDRemote(prefix+".prd_remote", *p.remote); err != nil {
			return err
		}
	}
	if p.url != nil {
		if err := ValidateProductURLTemplate(prefix+".url_template", *p.url); err != nil {
			return err
		}
	}
	if p.saas != nil {
		return ValidateSaaSDefault(prefix+".saas_default", *p.saas)
	}
	return nil
}

func checkCompany(prefix string, c rawCompany) error {
	if err := ValidatePath(prefix+".path", val(c.path)); err != nil {
		return err
	}
	if c.url != nil {
		if err := ValidateCompanyURLTemplate(prefix+".url_template", *c.url); err != nil {
			return err
		}
	}
	if c.remote != nil {
		return ValidateCompanyRemote(prefix+".remote", *c.remote)
	}
	return nil
}

// orderedObject returns the keys of a JSON object in file order and the last value of each.
func orderedObject(raw json.RawMessage) ([]string, map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		return nil, nil, err
	}
	var keys []string
	vals := map[string]json.RawMessage{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		k, _ := t.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, nil, err
		}
		keys = append(keys, k)
		vals[k] = v
	}
	return keys, vals, nil
}

func isKind(raw json.RawMessage, first byte) bool {
	t := bytes.TrimSpace(raw)
	return len(t) > 0 && t[0] == first
}

var (
	productKeys = []string{"id", "name", "prd_path", "prd_remote", "url_template", "saas_default"}
	companyKeys = []string{"path", "url_template", "remote"}
)

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// stringKeys reads the known keys of one object as present-or-absent strings, reporting the
// first key that is not a JSON string. Keys are visited in schema order.
func stringKeys(path, where string, known []string, vals map[string]json.RawMessage) (map[string]*string, error) {
	out := map[string]*string{}
	for _, k := range known {
		raw, ok := vals[k]
		if !ok {
			continue
		}
		if !isKind(raw, '"') {
			return nil, fileErr("%s: %s.%s must be a string", path, where, k)
		}
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, fileErr("%s: %s.%s must be a string", path, where, k)
		}
		out[k] = &s
	}
	return out, nil
}

// Load reads and validates the whole file. A missing file is an empty File and creates nothing.
// Every failure is a *FileError.
func Load(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &File{}, nil
		}
		return nil, &FileError{msg: err.Error()}
	}
	var probe any
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, fileErr("%s: invalid JSON: %s", path, err.Error())
	}
	if !isKind(data, '{') {
		return nil, fileErr("%s: the top level must be an object", path)
	}
	topKeys, top, err := orderedObject(data)
	if err != nil {
		return nil, fileErr("%s: invalid JSON: %s", path, err.Error())
	}

	// Version first.
	ver, ok := top["version"]
	if !ok {
		return nil, fileErr(`%s: missing "version"; this agent-config reads version 1`, path)
	}
	if v := string(bytes.TrimSpace(ver)); v != "1" {
		return nil, fileErr("%s: unsupported version %s; this agent-config reads version 1", path, v)
	}

	// File-level rules, each over the whole document before the next.
	prodsRaw, ok := top["products"]
	if !ok || !isKind(prodsRaw, '[') {
		return nil, fileErr(`%s: "products" must be an array`, path)
	}
	var elems []json.RawMessage
	if err := json.Unmarshal(prodsRaw, &elems); err != nil {
		return nil, fileErr(`%s: "products" must be an array`, path)
	}
	for i, e := range elems {
		if !isKind(e, '{') {
			return nil, fileErr("%s: products[%d] must be an object", path, i)
		}
	}
	companyRaw, hasCompany := top["company"]
	if hasCompany && !isKind(companyRaw, '{') {
		return nil, fileErr(`%s: "company" must be an object`, path)
	}

	for _, k := range topKeys {
		if !contains([]string{"version", "products", "company"}, k) {
			return nil, fileErr("%s: unknown key %q in the top level", path, k)
		}
	}
	prodVals := make([]map[string]json.RawMessage, len(elems))
	for i, e := range elems {
		keys, vals, err := orderedObject(e)
		if err != nil {
			return nil, fileErr("%s: invalid JSON: %s", path, err.Error())
		}
		for _, k := range keys {
			if !contains(productKeys, k) {
				return nil, fileErr("%s: unknown key %q in products[%d]", path, k, i)
			}
		}
		prodVals[i] = vals
	}
	var compVals map[string]json.RawMessage
	if hasCompany {
		keys, vals, err := orderedObject(companyRaw)
		if err != nil {
			return nil, fileErr("%s: invalid JSON: %s", path, err.Error())
		}
		for _, k := range keys {
			if !contains(companyKeys, k) {
				return nil, fileErr("%s: unknown key %q in company", path, k)
			}
		}
		compVals = vals
	}

	raws := make([]rawProduct, len(elems))
	for i := range elems {
		m, err := stringKeys(path, fmt.Sprintf("products[%d]", i), productKeys, prodVals[i])
		if err != nil {
			return nil, err
		}
		raws[i] = rawProduct{m["id"], m["name"], m["prd_path"], m["prd_remote"], m["url_template"], m["saas_default"]}
	}
	var rc rawCompany
	if hasCompany {
		m, err := stringKeys(path, "company", companyKeys, compVals)
		if err != nil {
			return nil, err
		}
		rc = rawCompany{m["path"], m["url_template"], m["remote"]}
	}

	seen := map[string]bool{}
	for _, r := range raws {
		if r.id != nil {
			if seen[*r.id] {
				return nil, fileErr("%s: duplicate product id %q", path, *r.id)
			}
			seen[*r.id] = true
		}
	}

	// Value rules.
	f := &File{}
	for i, r := range raws {
		if err := checkProduct(fmt.Sprintf("%s: products[%d]", path, i), r); err != nil {
			return nil, &FileError{msg: err.Error()}
		}
		f.Products = append(f.Products, Product{*r.id, val(r.name), *r.prd, val(r.remote), val(r.url), val(r.saas)})
	}
	if hasCompany {
		if err := checkCompany(path+": company", rc); err != nil {
			return nil, &FileError{msg: err.Error()}
		}
		f.Company = &Company{Path: *rc.path, URLTemplate: val(rc.url), Remote: val(rc.remote)}
	}
	return f, nil
}

func validateFile(path string, f *File) error {
	seen := map[string]bool{}
	for _, p := range f.Products {
		if seen[p.ID] {
			return fileErr("%s: duplicate product id %q", path, p.ID)
		}
		seen[p.ID] = true
	}
	for i, p := range f.Products {
		r := rawProduct{&p.ID, opt(p.Name), &p.PRDPath, opt(p.PRDRemote), opt(p.URLTemplate), opt(p.SaaSDefault)}
		if err := checkProduct(fmt.Sprintf("%s: products[%d]", path, i), r); err != nil {
			return &FileError{msg: err.Error()}
		}
	}
	if f.Company != nil {
		if err := checkCompany(path+": company", rawCompany{&f.Company.Path, opt(f.Company.URLTemplate), opt(f.Company.Remote)}); err != nil {
			return &FileError{msg: err.Error()}
		}
	}
	return nil
}

// Save validates f and writes it in the written form: two-space indented JSON with a trailing
// newline, products sorted by id (on a copy; the caller's slice keeps its order). The file is
// written to a temporary file in the same folder and renamed over the target, so a failed write
// leaves the old file intact.
func Save(path string, f *File) error {
	if err := validateFile(path, f); err != nil {
		return err
	}
	prods := append([]Product{}, f.Products...)
	sort.SliceStable(prods, func(i, j int) bool { return prods[i].ID < prods[j].ID })
	doc := struct {
		Version  int       `json:"version"`
		Products []Product `json:"products"`
		Company  *Company  `json:"company,omitempty"`
	}{1, prods, f.Company}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return err
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".products-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	fail := func(err error) error {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		return fail(err)
	}
	// Chmod is unsupported on some platforms; the CreateTemp default 0600 is acceptable there.
	_ = tmp.Chmod(0o644)
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
