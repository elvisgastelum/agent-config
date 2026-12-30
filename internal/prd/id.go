package prd

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Prefix is the start of every PRD id of a product: PRD-<PRODUCT>-.
func Prefix(productID string) string { return "PRD-" + strings.ToUpper(productID) + "-" }

// Doc is one PRD file with its parsed frontmatter.
type Doc struct {
	Path        string
	Frontmatter Frontmatter
}

// mdFiles lists the *.md regular files directly in dir, sorted by name.
func mdFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("cannot read PRD folder %s: %w", dir, err)
	}
	var out []string
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, e.Name()))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out, nil
}

// Scan parses the frontmatter of every *.md file directly in dir (not recursive). Files without
// frontmatter or without an id are skipped; a repeated id is an error.
func Scan(dir string) ([]Doc, error) {
	names, err := mdFiles(dir)
	if err != nil {
		return nil, err
	}
	var docs []Doc
	seen := map[string]string{}
	for _, name := range names {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		fm, ok, err := ParseFrontmatter(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if !ok || fm.ID == "" {
			continue
		}
		if prev, dup := seen[fm.ID]; dup {
			return nil, fmt.Errorf("duplicate PRD id %q in %s and %s", fm.ID, prev, path)
		}
		seen[fm.ID] = path
		docs = append(docs, Doc{Path: path, Frontmatter: fm})
	}
	return docs, nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isASCIILetter(c byte) bool { return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }

// SameIDs returns a failure for every other PRD in the folder of the file path, whose text is data, that has its id.
func SameIDs(path string, data []byte) ([]Failure, error) {
	id := idOf(data)
	if id == "" {
		return nil, nil
	}
	line := 1
	for i, l := range splitLines(data) {
		if idLineRE.MatchString(l) {
			line = i + 1
			break
		}
	}
	dir := filepath.Dir(path)
	names, err := mdFiles(dir)
	if err != nil {
		return nil, err
	}
	var fails []Failure
	for _, name := range names {
		if strings.EqualFold(name, filepath.Base(path)) || strings.HasPrefix(name, ".") {
			continue
		}
		other, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		if idOf(other) == id {
			fails = append(fails, Failure{Line: line, Msg: fmt.Sprintf("the id %s is also the one of %s; the later PRD takes the next number", id, name)})
		}
	}
	return fails, nil
}

// NextID is the id after the highest number of the product's PRDs in dir. Gaps are not filled.
func NextID(dir, productID string) (string, error) {
	docs, err := Scan(dir)
	if err != nil {
		return "", err
	}
	prefix := Prefix(productID)
	highest := 0
	for _, d := range docs {
		rest, ok := strings.CutPrefix(d.Frontmatter.ID, prefix)
		if !ok {
			continue
		}
		if rest != "" && isASCIILetter(rest[0]) {
			continue // another product whose longer prefix starts with this one
		}
		n, convErr := strconv.Atoi(rest)
		if !allDigits(rest) || convErr != nil {
			return "", fmt.Errorf("%s: id %q does not end in a number after %s", d.Path, d.Frontmatter.ID, prefix)
		}
		highest = max(highest, n)
	}
	return fmt.Sprintf("%s%03d", prefix, highest+1), nil
}
