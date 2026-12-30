package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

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

// CheckBranch reports why name cannot be the branch of a ChannelBranch choice, or nil. It takes less
// than git does: the name ends up in the arguments of git and in commands shown to the user, so
// besides letters and digits only -_./+#@=, are allowed, and no leading "-", which would be a flag.
func CheckBranch(name string) error {
	bad := func(why string) error { return fmt.Errorf("cannot build from the branch name %q: %s", name, why) }
	switch {
	case name == "":
		return errors.New("must name the branch to build")
	case strings.HasPrefix(name, "-"):
		return bad("it starts with -")
	case !utf8.ValidString(name):
		return bad("it is not valid UTF-8")
	}
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-_./+#@=,", r) {
			return bad(fmt.Sprintf("%q is not allowed", r))
		}
	}
	// The rules of git check-ref-format that the characters above can break.
	if name == "@" || strings.Contains(name, "..") || strings.HasSuffix(name, ".") {
		return bad("git does not accept it")
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return bad("git does not accept it")
		}
	}
	return nil
}

// checkCheckout reports why path cannot be the Checkout of a ChannelBranch choice, or nil.
func checkCheckout(path string) error {
	if path == "" {
		return nil
	}
	if !filepath.IsAbs(path) {
		return errors.New("must be an absolute path")
	}
	if !utf8.ValidString(path) || strings.ContainsFunc(path, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return errors.New("has a character that cannot be shown")
	}
	return nil
}

// Check reports why c cannot be saved or followed, or nil.
func (c Channel) Check() error {
	switch c.Name {
	case version.ChannelStable, version.ChannelDevelopment, version.ChannelExperimental:
		if c.Line != "" && !version.IsLine(c.Line) {
			return fmt.Errorf("%s.line: unknown release line %q", ChannelKey, c.Line)
		}
	case ChannelBranch:
		if err := CheckBranch(c.Branch); err != nil {
			return fmt.Errorf("%s.branch: %w", ChannelKey, err)
		}
		if err := checkCheckout(c.Checkout); err != nil {
			return fmt.Errorf("%s.checkout: %w", ChannelKey, err)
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
	if err := c.Check(); err != nil {
		return Channel{}, err
	}
	c.extra = extrasOf(v, func(k string) bool { return fields[k] != nil })
	return c, nil
}

// SaveChannel saves c as the wanted channel in the config at path and leaves every other member
// as it is; a missing file is created with the channel alone, so the defaults stay unsaved. It
// refuses a file it cannot read, and does not write when the choice is already saved.
func SaveChannel(path string, c Channel) error {
	if err := c.Check(); err != nil {
		return err
	}
	return saveMember(path, ChannelKey, c.out(), func(v value) bool {
		saved, err := parseChannel(v)
		if err != nil {
			return false
		}
		saved.extra = c.extra
		return saved == c
	})
}

// saveMember saves o as the member key of the config at path and leaves every other member as it is. It writes
// nothing when same says that the saved one is already what the user wants.
func saveMember(path, key string, o out, same func(value) bool) error {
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
		if k != key {
			members = append(members, member{k, outRaw(root.obj[k].raw)})
			continue
		}
		if same(root.obj[k]) {
			return nil
		}
		members, found = append(members, member{k, o}), true
	}
	if !found {
		members = append(members, member{key, o})
	}
	var b strings.Builder
	outObject(members).render(&b, 0)
	b.WriteByte('\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(b.String()), 0o666)
}
