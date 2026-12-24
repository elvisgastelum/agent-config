package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/version"
)

// ChannelKey is the config.json member holding the wanted channel.
const ChannelKey = "channel"

// ChannelBranch is the Channel name of a build from a git branch. The other names are the
// release channels version.ChannelStable, ChannelDevelopment and ChannelExperimental.
const ChannelBranch = "branch"

// Channel is the release channel the user wants, saved only in the global config: no
// repository file can set it. What is installed is in the receipt beside the binary.
type Channel struct {
	// Name is a release channel or ChannelBranch; empty means the user chose none.
	Name string
	// Line is the release line of a release channel; empty means the installed line.
	Line string
	// Branch is the git branch of a ChannelBranch choice, and Checkout the absolute path of the
	// local checkout to build it from; an empty Checkout means a clone agent-config manages.
	Branch, Checkout string
	// extra is the saved members that are not read.
	extra extras
}

// IsZero reports whether no channel was chosen.
func (c Channel) IsZero() bool { return c.Name == "" }

// String describes the choice for messages, such as "development on the main line".
func (c Channel) String() string {
	switch {
	case c.Name == ChannelBranch && c.Checkout != "":
		return fmt.Sprintf("a build of branch %s from %s", c.Branch, c.Checkout)
	case c.Name == ChannelBranch:
		return "a build of branch " + c.Branch
	case c.Line != "":
		return c.Name + " on the " + c.Line + " line"
	}
	return c.Name
}

func (c Channel) check() error {
	switch c.Name {
	case version.ChannelStable, version.ChannelDevelopment, version.ChannelExperimental:
		if c.Line != "" && !version.IsLine(c.Line) {
			return fmt.Errorf("%s.line: unknown release line %q", ChannelKey, c.Line)
		}
	case ChannelBranch:
		if c.Branch == "" {
			return fmt.Errorf("%s.branch: must name the branch to build", ChannelKey)
		}
		if c.Checkout != "" && !filepath.IsAbs(c.Checkout) {
			return fmt.Errorf("%s.checkout: must be an absolute path", ChannelKey)
		}
	case "":
		return fmt.Errorf("%s.name: must name a channel", ChannelKey)
	default:
		return fmt.Errorf("%s.name: unknown channel %q (want stable, development, experimental or branch)", ChannelKey, c.Name)
	}
	return nil
}

// out is the saved form: the members its kind reads, then the ones that are not read.
func (c Channel) out() out {
	m := []member{{"name", outString(c.Name)}}
	add := func(key, v string) {
		if v != "" {
			m = append(m, member{key, outString(v)})
		}
	}
	if c.Name == ChannelBranch {
		add("branch", c.Branch)
		add("checkout", c.Checkout)
	} else {
		add("line", c.Line)
	}
	return outObject(c.extra.appendTo(m))
}

// parseChannel reads the saved channel. It is all or nothing: a choice this version cannot
// read in full yields the zero Channel and the reason, never a part of it.
func parseChannel(v value) (Channel, error) {
	if v.kind != kindObject {
		return Channel{}, fmt.Errorf("%s: must be an object", ChannelKey)
	}
	var c Channel
	name, _ := v.get("name")
	fields := map[string]*string{"name": &c.Name}
	if name.str == ChannelBranch {
		fields["branch"], fields["checkout"] = &c.Branch, &c.Checkout
	} else {
		fields["line"] = &c.Line
	}
	for _, k := range v.keys {
		if dst, ok := fields[k]; ok {
			if !v.obj[k].isString() {
				return Channel{}, fmt.Errorf("%s.%s: must be a string", ChannelKey, k)
			}
			*dst = v.obj[k].str
		}
	}
	if err := c.check(); err != nil {
		return Channel{}, err
	}
	c.extra = extrasOf(v, func(k string) bool { return fields[k] != nil })
	return c, nil
}

// SaveChannel saves c as the wanted channel in the config at path and leaves every other member
// as it is; a missing file is created with the channel alone, so the defaults stay unsaved. It
// refuses a file it cannot read, and does not write when the choice is already saved.
func SaveChannel(path string, c Channel) error {
	if err := c.check(); err != nil {
		return err
	}
	if err := CheckFile(path); err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		data = []byte("{}")
	} else if err != nil {
		return err
	}
	root, err := decodeDocument(data)
	if err != nil {
		return err
	}
	members, found := []member{}, false
	for _, k := range root.keys {
		if k != ChannelKey {
			members = append(members, member{k, outRaw(root.obj[k].raw)})
			continue
		}
		if saved, err := parseChannel(root.obj[k]); err == nil {
			saved.extra = c.extra
			if saved == c {
				return nil
			}
		}
		members, found = append(members, member{k, c.out()}), true
	}
	if !found {
		members = append(members, member{ChannelKey, c.out()})
	}
	var b strings.Builder
	outObject(members).render(&b, 0)
	b.WriteByte('\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(b.String()), 0o666)
}
