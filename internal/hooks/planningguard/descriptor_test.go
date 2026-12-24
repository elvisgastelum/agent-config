package planningguard

import (
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/shellsplit"
)

func TestDescriptorMisread(t *testing.T) {
	for text, want := range map[string]bool{
		"echo x 2>&1":               false,
		"echo x >&2":                false,
		"echo x 1>&2 | cat":         false,
		"(echo x >&2)":              false,
		"echo x >&2; ls":            false,
		"echo x 2>&1 >f":            false,
		"echo x 2>&1|cat":           false,
		"echo x >&-":                false,
		"cat <&0":                   false,
		"cat <&-":                   false,
		"echo `ls x 2>&1`":          false,
		"echo x >& f":               false,
		"echo x >& 2/f":             false,
		"echo x >&f":                false,
		"echo x >&./2/f":            false,
		"echo x >&f; ls":            false,
		"echo `ls x >&f`":           false,
		`echo x >&"2/f"`:            true,
		`echo x >&'$(ls)'`:          true,
		`echo x >&"\$(ls)"`:         true,
		`echo x >&\$\(ls\)`:         true,
		"echo x >& '`ls`'":          true,
		`echo x >&f'$(ls)'`:         true,
		`echo x >& f\\g`:            true,
		"echo x >&$f":               true,
		"echo x >&$(echo f)":        true,
		"echo x >&f<(ls)":           true,
		"echo x >&f*":               true,
		"echo x >>&$f":              true,
		"echo x &>f":                false,
		"echo '>&2/f'":              false,
		`echo ">&2/f"`:              false,
		`echo \>&2/f`:               false,
		"cat <<'EOF'\n>&2/f\nEOF":   false,
		"echo x >&2/f":              true,
		"echo x 1>&2/f":             true,
		"echo x >&2f":               true,
		"echo x >&2<(ls)/f":         true,
		"echo x >&2>(cat)/f":        true,
		"echo x >&-<(ls)/f":         true,
		"echo x 2>&1>f":             true,
		"echo x >&2.f":              true,
		"echo x >&-/f":              true,
		"echo x >&-f":               true,
		"echo x >&2-":               true,
		"echo x >&1-2":              true,
		"echo x >&--":               true,
		"echo x >&123":              true,
		`echo x >&2"/f"`:            true,
		`echo x >&2''/f`:            true,
		`echo x >&2\/f`:             true,
		"echo x >&2$f":              true,
		"echo x >&2${f}":            true,
		"echo x >&2$(echo /f)":      true,
		"echo x >&2`echo /f`":       true,
		"echo x >&2~":               true,
		"echo x >>&2":               true,
		"echo x >>&-":               true,
		"echo x >&|ls":              true,
		"echo x >&!f":               true,
		"echo x >&~/f":              true,
		"echo x >&":                 true,
		"cat <&2/f":                 true,
		"cat <&f":                   true,
		"cat <& f":                  true,
		"echo x 2>&1 >&2/f":         true,
		"echo \"a\" >&2/f":          true,
		"cat <<'EOF' >&2/f\nx\nEOF": true,
	} {
		if got := descriptorMisread(text, quoteKinds(text)); got != want {
			t.Errorf("descriptorMisread(%q) = %v, want %v", text, got, want)
		}
	}
}

// descriptorPieces build the random redirects of TestDescriptorTargetsMatchShell. The shell
// really runs them, so none can leave the working folder.
var descriptorPieces = []string{"2", "1", "-", "/f", "f", ".", " ", "\t", "&", "|", "!", ">", "<", ">&", "<&", ">>&", "&>", "'2'", `"2"`, `""`, `\`, "\\\n", "=", ":", ",", "@", "%", "+", "_", "<(:)", ">(:)", "'$(:>z)'"}

// TestDescriptorTargetsMatchShell: a random >& redirect that passes the raw checks writes no file
// in the shells on this machine other than those the guard judges as output targets.
func TestDescriptorTargetsMatchShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the redirect targets are not Windows file names, and bash may be the WSL launcher")
	}
	const want = 1500
	rootPath := regexp.MustCompile(`(^|[^\w.-])/`)
	clobber := regexp.MustCompile(`>[|!]`)
	rnd := rand.New(rand.NewSource(79))
	g := bareGuard(testHost(t.TempDir(), nil))
	seen := map[string]bool{}
	var commands []string
	for tries := 0; len(commands) < want && tries < 1_000_000; tries++ {
		c := "echo x >&"
		for range 1 + rnd.Intn(5) {
			c += descriptorPieces[rnd.Intn(len(descriptorPieces))]
		}
		// >| and >! are not >& redirects, and zsh drops a backslash at the end of the command: this
		// check reads neither.
		if seen[c] || strings.HasSuffix(c, `\`) || rootPath.MatchString(joinContinuations(c)) || clobber.MatchString(joinContinuations(c)) || SharedPre(g, c) != "" {
			continue
		}
		seen[c] = true
		commands = append(commands, c)
	}
	if len(commands) < want {
		t.Fatalf("only %d commands pass, want %d", len(commands), want)
	}
	ran := false
	for _, args := range [][]string{{"bash", "--norc", "--noprofile"}, {"zsh", "-f"}} {
		shell := args[0]
		path, err := exec.LookPath(shell)
		if err != nil {
			continue
		}
		ran = true
		root := t.TempDir()
		list := filepath.Join(root, "list")
		if err := os.WriteFile(list, []byte(strings.Join(commands, "\x00")+"\x00"), 0o644); err != nil {
			t.Fatal(err)
		}
		script := `n=0; while IFS= read -r -d '' c; do mkdir -p w/"$n"/{1,2,-}/{dev/fd,proc/self/fd}; ( cd "w/$n" && { eval "$c"; wait; } ) </dev/null >/dev/null 2>&1; n=$((n+1)); done <list`
		cmd := exec.Command(path, append(slices.Clone(args[1:]), "-c", script)...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", shell, err, out)
		}
		wrote := 0
		for n, c := range commands {
			var judged []string
			text := shellText(c)
			kinds := quoteKinds(text)
			for _, pipeline := range shellsplit.Parse(maskUnknowns(text, kinds, substitutions(text, kinds)), nil) {
				for _, words := range pipeline {
					for _, w := range words {
						if w.Output {
							judged = append(judged, filepath.Clean(w.Text))
						}
					}
				}
			}
			if slices.ContainsFunc(judged, Unknown) {
				continue // denied: the guard cannot know the path
			}
			dir := filepath.Join(root, "w", fmt.Sprint(n))
			err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				wrote++
				if rel, _ := filepath.Rel(dir, p); !slices.Contains(judged, rel) {
					t.Errorf("%s: %q writes %q, the guard judges %q", shell, c, rel, judged)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		if wrote == 0 {
			t.Errorf("%s: no command wrote a file", shell)
		}
	}
	if !ran {
		t.Skip("no bash or zsh")
	}
}
