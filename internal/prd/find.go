package prd

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/products"
)

// Find resolves arg, a PRD id or a public PRD URL, to the local file. It never uses the network.
func Find(list []products.Product, arg string) (string, error) {
	lower := strings.ToLower(arg)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return FindByURL(list, arg)
	}
	return FindByID(list, arg)
}

// FindByID returns the file of the PRD with this id, in the folder of the product whose id
// prefix it carries (the longest prefix wins).
func FindByID(list []products.Product, id string) (string, error) {
	id = strings.ToUpper(id)
	var best *products.Product
	bestLen := -1
	for i := range list {
		prefix := Prefix(list[i].ID)
		rest, ok := strings.CutPrefix(id, prefix)
		if !ok || !allDigits(rest) {
			continue
		}
		if len(prefix) > bestLen {
			best, bestLen = &list[i], len(prefix)
		}
	}
	if best == nil {
		return "", fmt.Errorf("no product has the id prefix of %q; see agent-config run products list", id)
	}
	names, err := mdFiles(best.PRDPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	found := ""
	var bad error // a mistake in one PRD hides no other
	for _, name := range names {
		path := filepath.Join(best.PRDPath, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("%s: %w", path, err)
		}
		fm, _, err := ParseFrontmatter(data)
		if err != nil {
			bad = cmp.Or(bad, fmt.Errorf("%s: %w", path, err))
		}
		if fm.ID != id && idOf(data) != id {
			continue
		}
		if found != "" {
			return "", fmt.Errorf("duplicate PRD id %q in %s and %s", id, found, path)
		}
		found = path
	}
	if found != "" {
		return found, nil
	}
	if bad != nil {
		return "", fmt.Errorf("no PRD with id %q in %s that agi can read; %w", id, best.PRDPath, bad)
	}
	return "", fmt.Errorf("no PRD with id %q in %s", id, best.PRDPath)
}

// templateRegexp builds the anchored expression of a url_template with {product} substituted.
func templateRegexp(tpl, productID string) *regexp.Regexp {
	tpl = strings.TrimSuffix(strings.ReplaceAll(tpl, "{product}", productID), "/")
	parts := strings.Split(tpl, "{slug}")
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	return regexp.MustCompile("^" + strings.Join(parts, `([^/?#]+)`) + "$")
}

// FindByURL inverts the url_template of each product: the slug of the URL names the PRD file.
// A trailing slash on the URL or the template is ignored.
func FindByURL(list []products.Product, rawURL string) (string, error) {
	u := rawURL
	if i := strings.IndexAny(u, "#?"); i >= 0 {
		u = u[:i]
	}
	u = strings.TrimSuffix(u, "/")
	var matched []products.Product
	var slugs []string
	for _, p := range list {
		if p.URLTemplate == "" {
			continue
		}
		m := templateRegexp(p.URLTemplate, p.ID).FindStringSubmatch(u)
		if m == nil {
			continue
		}
		same := true
		for _, s := range m[2:] {
			if s != m[1] {
				same = false
			}
		}
		if !same {
			continue
		}
		matched = append(matched, p)
		slugs = append(slugs, m[1])
	}
	switch len(matched) {
	case 0:
		return "", fmt.Errorf("no product url_template matches %q", rawURL)
	case 1:
	default:
		ids := make([]string, len(matched))
		for i, p := range matched {
			ids[i] = p.ID
		}
		return "", fmt.Errorf("url %q matches the url_template of more than one product: %s", rawURL, strings.Join(ids, ", "))
	}
	p, slug := matched[0], slugs[0]
	names, err := mdFiles(p.PRDPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	var found []string
	for _, n := range names {
		if strings.ToLower(strings.TrimSuffix(n, ".md")) == strings.ToLower(slug) {
			found = append(found, filepath.Join(p.PRDPath, n))
		}
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("no PRD file for slug %q in %s", slug, p.PRDPath)
	case 1:
		return found[0], nil
	}
	return "", fmt.Errorf("several PRD files for slug %q in %s: %s", slug, p.PRDPath, strings.Join(found, ", "))
}
