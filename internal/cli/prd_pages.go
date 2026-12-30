package cli

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/prd"
	"github.com/elvisgastelum/agent-config/internal/products"
)

// maxSlug keeps the path of a PRD short.
const maxSlug = 100

var slugRE = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// needRepo fails for products that do not come from a plan repo: agi writes PRDs only there.
func (o openedProducts) needRepo() error {
	if o.repo != nil {
		return nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return failure(err)
	}
	return &ExitError{Code: ExitUsage, Err: &planrepo.NotConnectedError{Root: wd}}
}

// prdNew makes a PRD. The sync after the command shares it, and may give it the next number when somebody else was
// faster, so the command says which id it has after that.
func prdNew(cmd *cobra.Command, args []string) error {
	if len(args) < 2 || len(args) > 3 {
		return usageErrorf("run prd new needs a product id and a slug, and may have a title")
	}
	id, slug, title := args[0], args[1], ""
	if err := products.ValidateID("id", id); err != nil {
		return usageErrorf("%v", err)
	}
	if len(slug) > maxSlug || !slugRE.MatchString(slug) {
		return usageErrorf("the slug %q must be at most %d lowercase letters (a to z), digits and single hyphens", slug, maxSlug)
	}
	if len(args) == 3 {
		if title = strings.TrimSpace(args[2]); title == "" || prd.BadTitle(title) {
			return usageErrorf("the title must be one line of visible characters")
		}
	}
	in, o, leave, err := openProducts(cmd)
	if err != nil {
		return err
	}
	defer leave()
	if err := o.needRepo(); err != nil {
		return err
	}
	p, err := o.product(id)
	if err != nil {
		return err
	}
	next, err := prd.NextInRepo(o.repo.Root, p.ID)
	if err != nil {
		return failure(err)
	}
	text, err := prd.NewText(next, p.ID, title, time.Now())
	if err != nil {
		return failure(err)
	}
	if err := o.repo.AddPage(in, path.Join(planrepo.PRDsDir, p.ID, slug+".md"), text); err != nil {
		return failure(err)
	}
	file := filepath.Join(p.PRDPath, slug+".md")
	return afterSync(cmd, func() error {
		if data, err := os.ReadFile(file); err == nil {
			if fm, ok, err := prd.ParseFrontmatter(data); ok && err == nil && fm.ID != "" {
				next = fm.ID
			}
		}
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\n%s\n", next, file)
		return err
	})
}

// prdRemove removes a PRD, named by its id, its URL or its file, which also works for a page without a readable id.
func prdRemove(cmd *cobra.Command, args []string) error {
	if len(args) != 1 {
		return usageErrorf("run prd remove needs exactly one PRD id, URL or file")
	}
	in, o, leave, err := openProducts(cmd)
	if err != nil {
		return err
	}
	defer leave()
	if err := o.needRepo(); err != nil {
		return err
	}
	file := ""
	arg := strings.ToLower(args[0])
	if strings.HasSuffix(arg, ".md") && !strings.HasPrefix(arg, "http://") && !strings.HasPrefix(arg, "https://") {
		file, err = filepath.Abs(args[0])
	} else {
		file, err = prd.Find(o.list, args[0])
	}
	if err != nil {
		return failure(err)
	}
	name, ok := o.pageName(file)
	if !ok {
		return usageErrorf("%s is not in the PRD folder of a product of the plan repo %s", file, o.repo.Key)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return failure(err)
	}
	commit, err := o.repo.RemovePage(in, name)
	if err != nil {
		return failure(err)
	}
	lines := []string{fmt.Sprintf("Removed %s. agi removes it for everyone with its next push. git -C %s show %s still shows it.", name, planrepo.ShellWord(o.repo.Root), planrepo.ShellWord(commit[:12]+":"+name))}
	if fm, ok, err := prd.ParseFrontmatter(data); ok && err == nil && fm.ID != "" {
		if mentions, err := prd.Mentions(in, o.repo, fm.ID, name); err == nil && mentions != "" {
			lines = append(lines, fmt.Sprintf("These files still name %s: %s", fm.ID, mentions))
		}
	}
	return afterSync(cmd, func() error {
		if _, err := os.Lstat(file); err == nil {
			return failure(fmt.Errorf("%s is back: somebody else changed it meanwhile. Read it, then remove it again", name))
		}
		_, err := fmt.Fprintln(cmd.OutOrStdout(), strings.Join(lines, "\n"))
		return err
	})
}

// pageName is the slash path in the plan repo of a file directly in the PRD folder of a product.
func (o openedProducts) pageName(file string) (string, bool) {
	dir, err := os.Stat(filepath.Dir(file))
	if err != nil {
		return "", false
	}
	for _, p := range o.list {
		if of, err := os.Stat(p.PRDPath); err == nil && os.SameFile(dir, of) {
			return path.Join(planrepo.PRDsDir, p.ID, filepath.Base(file)), true
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", false
		}
	}
	return "", false
}
