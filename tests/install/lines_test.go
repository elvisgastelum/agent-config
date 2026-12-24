package install_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/verify"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// install.sh and install.ps1 hold their own copy of the release lines table
// (internal/version). The tests in this file compare every line name, version
// form and signer of both copies with it.

// lineProbes are versions to classify: the forms of every line in the table,
// and near misses of them.
func lineProbes() []string {
	probes := []string{"1.2.3", "10.20.30", "1.2.3-4", "1.2.3+a", "1.2.3-rc.1", "1.2", ""}
	markers := []string{"other"}
	for _, l := range version.Lines() {
		markers = append(markers, l)
	}
	for _, p := range append([]string{""}, markers...) {
		if p != "" {
			p += "."
			probes = append(probes, "1.2.3-"+p+"1", "1.2.3-"+p+"01", "1.2.3-"+p+"1.2", "1.2.3-"+strings.TrimSuffix(p, "."))
		}
		for _, m := range []string{"dev", "exp"} {
			probes = append(probes, "1.2.3-"+p+m, "1.2.3-"+p+m+".0", "1.2.3-"+p+m+".12", "1.2.3-"+p+m+".01", "1.2.3-"+p+m+".1.2", "1.2.3-"+p+m+".1+a")
		}
	}
	return probes
}

// wantKind is the channel of v on line in the table, or "" for no release of it.
func wantKind(line, v string) string {
	if l, ch, ok := version.Classify(v); ok && l == line {
		return ch
	}
	return ""
}

// signerProbes are identities to match: every signer of every line, and others.
func signerProbes() []string {
	var ids []string
	for _, l := range version.Lines() {
		ids = append(ids, verify.IdentitiesFor(l)...)
	}
	base := strings.TrimSuffix(verify.IdentityStable, version.BranchMain)
	return append(ids, base+"other", base+"main/x", base+"xmain", strings.Replace(verify.IdentityStable, "agent-config/", "agent-config-binary/", 1))
}

// checkLineCopy compares one installer's copy of line with the table: kindOf
// classifies a version, regexpFor gives the signer pattern of a version.
func checkLineCopy(t *testing.T, line string, kindOf, regexpFor func(v string) string) {
	t.Helper()
	seen := map[string]bool{}
	for _, v := range lineProbes() {
		want := wantKind(line, v)
		if got := kindOf(v); got != want {
			t.Errorf("%s: %q is %q, the table says %q", line, v, got, want)
		}
		if want == "" || seen[want] {
			continue
		}
		seen[want] = true
		pattern := regexpFor(v)
		re, err := regexp.Compile(pattern)
		if err != nil || !strings.HasPrefix(pattern, "^") || !strings.HasSuffix(pattern, "$") {
			t.Errorf("%s: signer pattern %q is not an anchored regexp: %v", line, pattern, err)
			continue
		}
		trusted := verify.ChannelIdentities(line, want)
		for _, id := range signerProbes() {
			if got := re.MatchString(id); got != slices.Contains(trusted, id) {
				t.Errorf("%s %s: accepts %s = %v, the table says %v", line, want, id, got, !got)
			}
		}
	}
	if len(seen) != 3 {
		t.Errorf("%s: probes cover the channels %v, want all three", line, seen)
	}
}

func TestInstallShLinesMatchTable(t *testing.T) {
	t.Parallel()
	requireTools(t)
	lib := installLib(t)
	src, err := os.ReadFile(lib)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^case "\$AGI_LINE" in\n([a-z| ]+)\) ;;$`).FindSubmatch(src)
	if m == nil {
		t.Fatal(`install.sh has no case "$AGI_LINE" guard`)
	}
	if got := strings.Split(string(m[1]), " | "); !slices.Equal(got, version.Lines()) {
		t.Errorf("install.sh knows the lines %q, the table has %q", got, version.Lines())
	}
	call := func(fn, line, v string) string {
		out, err := exec.Command("sh", "-c", `. "$1"; "$2" "$3" "$4"`, "sh", lib, fn, line, v).Output()
		if err != nil {
			t.Fatalf("%s %s %q: %v", fn, line, v, err)
		}
		return string(out)
	}
	for _, line := range version.Lines() {
		checkLineCopy(t, line,
			func(v string) string { return call("line_kind", line, v) },
			func(v string) string { return call("line_identity_regex", line, v) })
	}
}

// TestInstallPs1LinesMatchTable reads the functions of install.ps1 instead of
// running them, so it needs no PowerShell; tests/install-windows runs them.
func TestInstallPs1LinesMatchTable(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join(filepath.Dir(scriptPath(t)), "install.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	src := strings.ReplaceAll(string(data), "\r\n", "\n")

	guard := regexp.MustCompile(`(?m)^if \((\$script:AgiLine -cne .*)\) \{$`).FindStringSubmatch(src)
	if guard == nil {
		t.Fatal("install.ps1 has no AgiLine guard")
	}
	var known []string
	for _, m := range regexp.MustCompile(`\$script:AgiLine -cne '([^']*)'`).FindAllStringSubmatch(guard[1], -1) {
		known = append(known, m[1])
	}
	if !slices.Equal(known, version.Lines()) {
		t.Errorf("install.ps1 knows the lines %q, the table has %q", known, version.Lines())
	}

	kinds := ps1LineBlocks(t, src, "Get-AgiTagChannel")
	signers := ps1LineBlocks(t, src, "Get-AgiLineIdentityRegexp")
	const number = `(0|[1-9][0-9]*)`
	for _, def := range []string{
		"\n    $n = '" + number + "'\n",
		"\n    $core = '^' + $n + '\\.' + $n + '\\.' + $n\n",
	} {
		if !strings.Contains(src, def) {
			t.Fatalf("install.ps1 does not define %q, which this test builds the version forms from", strings.TrimSpace(def))
		}
	}
	form := regexp.MustCompile(`if \(\$Version -cmatch \(\$core(?: \+ '([^']*)' \+ \$n)? \+ '\\z'\)\) \{ return '(\w+)' \}`)
	literal := regexp.MustCompile(`return '(\^[^']*\$)'`)
	kindTest := regexp.MustCompile(`\$kind -ceq '(\w+)'`)
	for _, line := range version.Lines() {
		forms := form.FindAllStringSubmatch(kinds[line], -1)
		if n := strings.Count(kinds[line], "-cmatch"); len(forms) != 3 || n != 3 {
			t.Fatalf("Get-AgiTagChannel %s: read %d of %d version forms, want 3", line, len(forms), n)
		}
		kindOf := func(v string) string {
			for _, f := range forms {
				pattern := `^` + number + `\.` + number + `\.` + number
				if f[1] != "" {
					pattern += f[1] + number
				}
				if regexp.MustCompile(pattern + `\z`).MatchString(v) {
					return f[2]
				}
			}
			return ""
		}
		// A block returns one pattern, or one for the kinds its if names and
		// then one for every other version.
		patterns := literal.FindAllStringSubmatch(signers[line], -1)
		var special []string
		for _, m := range kindTest.FindAllStringSubmatch(signers[line], -1) {
			special = append(special, m[1])
		}
		if want := 1 + min(len(special), 1); len(patterns) != want || strings.Count(signers[line], "return") != want {
			t.Fatalf("Get-AgiLineIdentityRegexp %s: read %d patterns, want %d", line, len(patterns), want)
		}
		checkLineCopy(t, line, kindOf, func(v string) string {
			if slices.Contains(special, kindOf(v)) {
				return patterns[0][1]
			}
			return patterns[len(patterns)-1][1]
		})
	}
}

// ps1LineBlocks returns the body of each "if ($Line -ceq '<line>')" of the
// PowerShell function name, by line, and fails unless they are the table's lines.
func ps1LineBlocks(t *testing.T, src, name string) map[string]string {
	t.Helper()
	_, body, ok := strings.Cut(src, "\nfunction "+name+" {\n")
	if !ok {
		t.Fatalf("install.ps1 has no function %s", name)
	}
	body, _, ok = strings.Cut(body, "\n}\n")
	if !ok {
		t.Fatalf("function %s has no end", name)
	}
	blocks := map[string]string{}
	for _, m := range regexp.MustCompile(`(?s)\n    if \(\$Line -ceq '([^']*)'\) \{\n(.*?)\n    \}`).FindAllStringSubmatch(body, -1) {
		blocks[m[1]] = m[2]
	}
	if n := strings.Count(body, "$Line -ceq"); len(blocks) != len(version.Lines()) || n != len(blocks) {
		t.Fatalf("%s handles %d lines in %d tests, the table has %q", name, len(blocks), n, version.Lines())
	}
	for _, line := range version.Lines() {
		if blocks[line] == "" {
			t.Fatalf("%s does not handle line %s", name, line)
		}
	}
	return blocks
}
