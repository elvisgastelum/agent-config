// Package prd reads the frontmatter of PRD files, numbers new PRDs and finds a PRD file by its
// id or its public URL. The contract is in docs/prd.md.
package prd

import (
	"bytes"
	"errors"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Frontmatter is the YAML block at the top of a PRD. Unknown keys are ignored here; later
// checks validate them.
type Frontmatter struct {
	ID          string   `yaml:"id"`
	Title       string   `yaml:"title"`
	Product     string   `yaml:"product"`
	Status      string   `yaml:"status"`
	Owner       string   `yaml:"owner"`
	RequestedBy string   `yaml:"requested_by"`
	SaaSScope   string   `yaml:"saas_scope"`
	Tenants     []string `yaml:"tenants"`
	Created     string   `yaml:"created"`
	Updated     string   `yaml:"updated"`
	Designs     []string `yaml:"designs"`
	Tracker     []string `yaml:"tracker"`
	Sprints     []string `yaml:"sprints"`
}

// Draft reports whether the PRD is still a draft.
func (f Frontmatter) Draft() bool { return f.Status == "draft" }

// ParseFrontmatter reads the block between a first line of exactly "---" and the next such line.
// ok is false, with no error, when the file has no such block start.
func ParseFrontmatter(data []byte) (fm Frontmatter, ok bool, err error) {
	lines := strings.Split(strings.TrimPrefix(string(data), "\xEF\xBB\xBF"), "\n")
	line := func(i int) string { return strings.TrimSuffix(lines[i], "\r") }
	if line(0) != "---" {
		return fm, false, nil
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if line(i) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return fm, true, errors.New("frontmatter is not closed by a --- line")
	}
	var block bytes.Buffer
	for i := 1; i < end; i++ {
		block.WriteString(line(i))
		block.WriteByte('\n')
	}
	if err := yaml.Unmarshal(block.Bytes(), &fm); err != nil {
		return Frontmatter{}, true, err
	}
	return fm, true, nil
}
