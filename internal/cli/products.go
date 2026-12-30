package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planstore"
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

func init() {
	register("products", registration{
		build:       newProductsCommand,
		refuseFlags: func(v flagValues) error { return refuseForProductsCommand(v, "products", productsFlags) },
		usage: []usageLine{
			{form: "products list [--json]", text: "list the products of the plan repo, with their PRD folders"},
		},
	})
}

func newProductsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "products",
		Short: "list the products of the plan repo",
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

// failure is an exit 1 error, such as a products.json that cannot be read.
func failure(err error) error { return &ExitError{Code: ExitFailure, Err: err} }

// loadProducts loads the old products.json.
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
	return usageErrorf("agi run products %s is gone: the products of a team are in %s of its plan repo. Edit that file in your own clone of the plan repo and push it, see docs/plan-repo.md", sub, planrepo.SettingsFile)
}

// openedProducts are the products that a command works with.
type openedProducts struct {
	path string // the file that lists them
	list []products.Product
	repo *planrepo.Clone // nil when they come from products.json
}

// openProducts reads the products of the plan repo that the repository of the current folder is connected to. In a
// repository that is not connected they are the ones of the old products.json, which agi only reads. leave ends the
// use of the plan repo.
func openProducts(cmd *cobra.Command) (in context.Context, o openedProducts, leave func(), err error) {
	fail := func(err error) (context.Context, openedProducts, func(), error) {
		return nil, openedProducts{}, nil, failure(err)
	}
	wd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	dataDir := paths.FromOS().DataDir()
	var repo *planrepo.Clone
	info, err := gitroot.Resolve(wd)
	if err == nil {
		if err := planstore.NotManaged(dataDir, info.Root); err != nil {
			return fail(err)
		}
		if repo, err = planrepo.Find(dataDir, info.Root); err != nil {
			return fail(err)
		}
	}
	if repo == nil {
		path, f, err := loadProducts()
		if err != nil {
			return nil, openedProducts{}, nil, err
		}
		return cmd.Context(), openedProducts{path: path, list: f.Products}, func() {}, nil
	}
	in, leave, err = repo.Enter(cmd.Context())
	if err != nil {
		return fail(err)
	}
	settings, notice, err := planrepo.Load(repo.Root)
	if err != nil {
		leave()
		return fail(err)
	}
	if notice != "" {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", notice)
	}
	o = openedProducts{path: filepath.Join(repo.Root, planrepo.SettingsFile), repo: repo}
	for _, p := range settings.Products {
		o.list = append(o.list, products.Product{ID: p.ID, Name: p.Name, URLTemplate: p.URLTemplate,
			PRDPath: filepath.Join(repo.Root, planrepo.PRDsDir, p.ID)})
	}
	return in, o, leave, nil
}

func productsList(cmd *cobra.Command, v flagValues) error {
	_, o, leave, err := openProducts(cmd)
	if err != nil {
		return err
	}
	defer leave()
	out := cmd.OutOrStdout()
	sorted := slices.SortedStableFunc(slices.Values(o.list), func(a, b products.Product) int { return strings.Compare(a.ID, b.ID) })
	doc := struct {
		Path       string             `json:"path"`
		PlanRepo   string             `json:"plan_repo,omitempty"`
		Product    string             `json:"product,omitempty"` // the one of this repository
		Products   []products.Product `json:"products"`
		DesignRoot string             `json:"design_root,omitempty"`
	}{Path: o.path, Products: append([]products.Product{}, sorted...)}
	if o.repo != nil {
		doc.PlanRepo, doc.Product = o.repo.Key, o.repo.Product
	} else if len(sorted) > 0 {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: this repository is not connected to a plan repo, so these products are the ones of the old %s, which agi no longer changes. "+
			"/prd needs a plan repo; connect with `%s <remote> --product <id>`\n", o.path, planrepo.ConnectCommand)
	}
	if v.flag("json") {
		doc.DesignRoot = designRoot(cmd)
		return writeJSON(out, doc)
	}
	if len(sorted) == 0 {
		text := "No products: this repository is not connected to a plan repo. Connect it with: " + planrepo.ConnectCommand + " <remote> --product <id>"
		if o.repo != nil {
			text = "No products in " + o.path
		}
		_, err := fmt.Fprintln(out, text)
		return err
	}
	blocks := make([]string, 0, len(sorted))
	for _, p := range sorted {
		head := p.ID
		if p.Name != "" {
			head += "  " + p.Name
		}
		lines := []string{head, fmt.Sprintf("  %-15s%s", "prd_path:", p.PRDPath)}
		for _, f := range [][2]string{{"prd_remote:", p.PRDRemote}, {"url_template:", p.URLTemplate}, {"saas_default:", p.SaaSDefault}} {
			if f[1] != "" {
				lines = append(lines, fmt.Sprintf("  %-15s%s", f[0], f[1]))
			}
		}
		blocks = append(blocks, strings.Join(lines, "\n"))
	}
	_, err = fmt.Fprintln(out, strings.Join(blocks, "\n\n"))
	return err
}
