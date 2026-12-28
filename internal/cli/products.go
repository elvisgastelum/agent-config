package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/products"
)

// productsFlagsFor is the flags each products subcommand accepts (step 3 of the flag rule in
// docs/products.md).
var productsFlagsFor = map[string][]string{
	"list":   {"json"},
	"add":    {"name", "prd-path", "prd-remote", "url-template", "saas-default"},
	"set":    {"name", "prd-path", "prd-remote", "url-template", "saas-default"},
	"remove": {},
}

// productsCompanyFlags is the help section of the products and company flags.
const productsCompanyFlags = `Products and company flags (` + "`" + `run products add|set` + "`" + `, ` + "`" + `run company set` + "`" + `; see docs/products.md):
  --name <name>                  products: display name (set: "" removes it)
  --prd-path <dir>               products: folder where /prd keeps the PRDs (relative: resolved here; ~/ ok)
  --prd-remote <url>             products: the PRD repository URL /prd may push to (set: "" removes it)
  --url-template <tpl>           products, company: public URL of one page, with {slug} (products: {product})
  --saas-default <value>         products: all-tenants | configurable | single-tenant | n/a
  --path <dir>                   company: folder where /sprint keeps the sprint pages and the roadmap
  --remote <url>                 company: the company repository URL /sprint may push to (set: "" removes it)`

func init() {
	register("products", registration{
		build:       newProductsCommand,
		refuseFlags: func(v flagValues) error { return refuseForProductsCommand(v, "products", productsFlags) },
		usage: []usageLine{
			{form: "products list [--json]", text: "list the products in products.json (PRD folder, PRD remote, URL template)"},
			{form: "products add <id> --prd-path <dir> [--name <name>] [--prd-remote <url>] [--url-template <tpl>] [--saas-default <value>]", text: ""},
			{form: "products set <id> [--name <name>] [--prd-path <dir>] [--prd-remote <url>] [--url-template <tpl>] [--saas-default <value>]", text: ""},
			{form: "products remove <id>", text: ""},
		},
		flags: productsCompanyFlags,
	})
}

func newProductsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "products",
		Short: "list, add, change or remove the products in products.json",
		Args:  cobra.ArbitraryArgs,
		RunE:  runProducts,
	}
	useGlobalFlags(cmd)
	return cmd
}

// refuseForProductsCommand is steps 1 and 2 of the flag rule of products and company (see
// docs/products.md): a flag of delegate, self-update or fix-claude-code keeps its own message,
// then any flag that is not --json or one of the command's own does not apply to it.
func refuseForProductsCommand(v flagValues, command string, own []string) error {
	for _, g := range v.given {
		switch {
		case slices.Contains(delegateOnlyFlags, g):
			return onlyAppliesTo(g, "delegate")
		case slices.Contains(fixOnlyFlags, g):
			return onlyAppliesTo(g, "fix-claude-code")
		case slices.Contains(updateOnlyFlags, g):
			return onlyAppliesTo(g, "self-update")
		}
	}
	for _, g := range v.given {
		if g != "help" && g != "version" && g != "json" && !slices.Contains(own, g) {
			return usageErrorf("--%s does not apply to %s", g, typedName(command))
		}
	}
	return nil
}

// refuseSubcommandFlags is step 3 of the flag rule: a flag of the command that the subcommand
// does not take. command is "products" or "company".
func refuseSubcommandFlags(v flagValues, command, sub string, allowed []string) error {
	for _, g := range v.given {
		if g == "help" || g == "version" || slices.Contains(allowed, g) {
			continue
		}
		return usageErrorf("--%s does not apply to %s %s", g, typedName(command), sub)
	}
	return nil
}

// failure is an exit 1 error: products.json cannot be read, is invalid or cannot be written.
func failure(err error) error { return &ExitError{Code: ExitFailure, Err: err} }

// loadProducts resolves products.json and loads it.
func loadProducts() (string, *products.File, error) {
	path, err := products.DefaultPath()
	if err != nil {
		return "", nil, failure(err)
	}
	f, err := products.Load(path)
	if err != nil {
		return "", nil, failure(err)
	}
	return path, f, nil
}

// designRoot is this machine's design root from agent-config's config, the folder FigCraft
// links resolve against, or empty when it is unset or the config cannot be read: run products list
// never fails because of the config.
func designRoot(cmd *cobra.Command) string {
	cfg, err := newApp(cmd).LoadConfig()
	if err != nil {
		return ""
	}
	return cfg.DesignRoot
}

// saveProducts writes the file; a failure is exit 1.
func saveProducts(path string, f *products.File) error {
	if err := products.Save(path, f); err != nil {
		return failure(err)
	}
	return nil
}

// resolvePath expands a leading "~/" to the home folder and makes a relative path absolute
// against the current directory. An empty value stays empty so the validator reports it.
func resolvePath(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	if rest, ok := strings.CutPrefix(v, "~/"); ok {
		return filepath.Join(paths.FromOS().Home(), rest), nil
	}
	if filepath.IsAbs(v) {
		return v, nil
	}
	abs, err := filepath.Abs(v)
	if err != nil {
		return "", failure(err)
	}
	return abs, nil
}

// pathFlag reads, resolves and validates a required path flag. The subject is the flag.
func pathFlag(v flagValues, name string) (string, error) {
	p, err := resolvePath(v.str(name))
	if err != nil {
		return "", err
	}
	if err := products.ValidatePath("--"+name, p); err != nil {
		return "", usageErrorf("%v", err)
	}
	return p, nil
}

// writeJSON prints doc as two-space indented JSON with a trailing newline, without HTML escaping.
func writeJSON(w io.Writer, doc any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes())
	return err
}

func runProducts(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return usageErrorf("run products needs a subcommand: list, add, set or remove")
	}
	sub, args := args[0], args[1:]
	allowed, ok := productsFlagsFor[sub]
	if !ok {
		return usageErrorf("unknown run products subcommand %q; expected list, add, set or remove", sub)
	}
	v := newFlagValues(cmd)
	if err := refuseSubcommandFlags(v, "products", sub, allowed); err != nil {
		return err
	}
	if sub == "list" {
		if len(args) > 0 {
			return usageErrorf("run products list takes no argument, got %q", args[0])
		}
		return productsList(cmd, v)
	}
	if len(args) != 1 {
		return usageErrorf("run products %s needs exactly one product id", sub)
	}
	id := args[0]
	if err := products.ValidateID("id", id); err != nil {
		return usageErrorf("%v", err)
	}
	if sub == "remove" {
		return productsRemove(cmd, id)
	}
	return productsWrite(cmd, v, sub, id)
}

func productsList(cmd *cobra.Command, v flagValues) error {
	path, f, err := loadProducts()
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	list := f.Products
	if list == nil {
		list = []products.Product{}
	}
	sorted := slices.SortedStableFunc(slices.Values(list), func(a, b products.Product) int { return strings.Compare(a.ID, b.ID) })
	if v.flag("json") {
		return writeJSON(out, struct {
			Path       string             `json:"path"`
			Products   []products.Product `json:"products"`
			DesignRoot string             `json:"design_root,omitempty"`
		}{path, append([]products.Product{}, sorted...), designRoot(cmd)})
	}
	if len(sorted) == 0 {
		_, err := fmt.Fprintln(out, "No products. Add one with: agent-config run products add <id> --prd-path <dir>")
		return err
	}
	notSet := func(s string) string {
		if s == "" {
			return "(not set)"
		}
		return s
	}
	blocks := make([]string, 0, len(sorted))
	for _, p := range sorted {
		head := p.ID
		if p.Name != "" {
			head += "  " + p.Name
		}
		blocks = append(blocks, strings.Join([]string{
			head,
			fmt.Sprintf("  %-15s%s", "prd_path:", p.PRDPath),
			fmt.Sprintf("  %-15s%s", "prd_remote:", notSet(p.PRDRemote)),
			fmt.Sprintf("  %-15s%s", "url_template:", notSet(p.URLTemplate)),
			fmt.Sprintf("  %-15s%s", "saas_default:", notSet(p.SaaSDefault)),
		}, "\n"))
	}
	_, err = fmt.Fprintln(out, strings.Join(blocks, "\n\n"))
	return err
}

// optionalValue reads an optional product key flag: given reports whether it was passed, and the
// value is validated unless clearEmpty (set) makes an empty value remove the key.
func optionalValue(v flagValues, flagName string, clearEmpty bool, validate func(subject, v string) error) (val string, given bool, err error) {
	if !v.has(flagName) {
		return "", false, nil
	}
	val = v.str(flagName)
	if clearEmpty && val == "" {
		return "", true, nil
	}
	if err := validate("--"+flagName, val); err != nil {
		return "", true, usageErrorf("%v", err)
	}
	return val, true, nil
}

func productsWrite(cmd *cobra.Command, v flagValues, sub, id string) error {
	set := sub == "set"
	if set && !v.has("name") && !v.has("prd-path") && !v.has("prd-remote") && !v.has("url-template") && !v.has("saas-default") {
		return usageErrorf("run products set needs at least one of --name, --prd-path, --prd-remote, --url-template, --saas-default")
	}
	var prd string
	var prdGiven bool
	readPath := func() error {
		if !v.has("prd-path") {
			if set {
				return nil
			}
			return usageErrorf("--prd-path is missing")
		}
		p, err := pathFlag(v, "prd-path")
		prd, prdGiven = p, err == nil
		return err
	}
	var name, remote, tpl, saas string
	var nameGiven, remoteGiven, tplGiven, saasGiven bool
	var err error
	steps := []func() error{
		func() (e error) { name, nameGiven, e = optionalValue(v, "name", set, products.ValidateName); return },
		func() (e error) {
			remote, remoteGiven, e = optionalValue(v, "prd-remote", set, products.ValidatePRDRemote)
			return
		},
		func() (e error) {
			tpl, tplGiven, e = optionalValue(v, "url-template", set, products.ValidateProductURLTemplate)
			return
		},
		func() (e error) {
			saas, saasGiven, e = optionalValue(v, "saas-default", set, products.ValidateSaaSDefault)
			return
		},
	}
	// Values are checked in the order of the synopsis: add has --prd-path first, set has it second.
	order := []func() error{readPath, steps[0], steps[1], steps[2], steps[3]}
	if set {
		order = []func() error{steps[0], readPath, steps[1], steps[2], steps[3]}
	}
	for _, step := range order {
		if err = step(); err != nil {
			return err
		}
	}

	path, f, err := loadProducts()
	if err != nil {
		return err
	}
	idx := slices.IndexFunc(f.Products, func(p products.Product) bool { return p.ID == id })
	if !set {
		if idx >= 0 {
			return usageErrorf("product %q already exists; change it with agent-config run products set %s", id, id)
		}
		f.Products = append(f.Products, products.Product{ID: id, Name: name, PRDPath: prd, PRDRemote: remote, URLTemplate: tpl, SaaSDefault: saas})
	} else {
		if idx < 0 {
			return usageErrorf("product %q not found; see agent-config run products list", id)
		}
		p := f.Products[idx]
		if nameGiven {
			p.Name = name
		}
		if prdGiven {
			p.PRDPath = prd
		}
		if remoteGiven {
			p.PRDRemote = remote
		}
		if tplGiven {
			p.URLTemplate = tpl
		}
		if saasGiven {
			p.SaaSDefault = saas
		}
		f.Products[idx] = p
	}
	if err := saveProducts(path, f); err != nil {
		return err
	}
	verb := "Added"
	if set {
		verb = "Updated"
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s product %s.\n", verb, id)
	return err
}

func productsRemove(cmd *cobra.Command, id string) error {
	path, f, err := loadProducts()
	if err != nil {
		return err
	}
	idx := slices.IndexFunc(f.Products, func(p products.Product) bool { return p.ID == id })
	if idx < 0 {
		return usageErrorf("product %q not found; see agent-config run products list", id)
	}
	f.Products = slices.Delete(f.Products, idx, idx+1)
	if err := saveProducts(path, f); err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Removed product %s.\n", id)
	return err
}
