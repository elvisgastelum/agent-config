package install_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/tools/releaseserver"
)

const repoStable = "elvisgastelum/agent-config"

// sanitizedSet is a shared directory of symlinks to host executables.
type sanitizedSet struct {
	once    sync.Once
	dir     string
	err     error
	exclude []string
}

var (
	sanitizedAll    = &sanitizedSet{exclude: []string{"cosign", "gh"}}
	sanitizedNoCurl = &sanitizedSet{exclude: []string{"cosign", "gh", "curl"}}
)

// defaultLine is the release line install.sh under test ships as its default.
var defaultLine string

var lineAssignment = regexp.MustCompile(`(?m)^AGI_LINE="([a-z]+)"$`)

// lineScripts holds one copy of install.sh per non-default line.
var lineScripts struct {
	mu    sync.Mutex
	dir   string
	paths map[string]string
}

// TestMain reads the default line from install.sh and removes the shared
// sanitized PATH and line-script directories after the run.
func TestMain(m *testing.M) {
	src, err := os.ReadFile(repoPath("install.sh"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "read install.sh: %v\n", err)
		os.Exit(1)
	}
	match := lineAssignment.FindSubmatch(src)
	if match == nil {
		fmt.Fprintln(os.Stderr, `install.sh has no AGI_LINE="<line>" assignment line`)
		os.Exit(1)
	}
	defaultLine = string(match[1])
	code := m.Run()
	for _, set := range []*sanitizedSet{sanitizedAll, sanitizedNoCurl} {
		if set.dir != "" {
			_ = os.RemoveAll(set.dir)
		}
	}
	if lineScripts.dir != "" {
		_ = os.RemoveAll(lineScripts.dir)
	}
	os.Exit(code)
}

// lineScript returns the install.sh to run for line: the real script for the
// default line, else a copy whose AGI_LINE assignment is line.
func lineScript(t *testing.T, line string) string {
	t.Helper()
	if line == defaultLine {
		return scriptPath(t)
	}
	lineScripts.mu.Lock()
	defer lineScripts.mu.Unlock()
	if p, ok := lineScripts.paths[line]; ok {
		return p
	}
	src, err := os.ReadFile(scriptPath(t))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(lineAssignment.FindAll(src, -1)); n != 1 {
		t.Fatalf("install.sh has %d AGI_LINE assignment lines, want 1", n)
	}
	out := lineAssignment.ReplaceAll(src, []byte(`AGI_LINE="`+line+`"`))
	if lineScripts.dir == "" {
		dir, err := os.MkdirTemp("", "install-line-")
		if err != nil {
			t.Fatal(err)
		}
		lineScripts.dir = dir
		lineScripts.paths = map[string]string{}
	}
	p := filepath.Join(lineScripts.dir, line+"-install.sh")
	writeFile(t, p, out, 0o644)
	lineScripts.paths[line] = p
	return p
}

var (
	mainFormStable = regexp.MustCompile(`^(\d+\.\d+\.\d+)$`)
	mainFormDev    = regexp.MustCompile(`^(\d+\.\d+\.\d+)-dev\.(\d+)$`)
	mainFormExp    = regexp.MustCompile(`^(\d+\.\d+\.\d+)-exp\.(\d+)$`)
)

// lineVersion maps a main-line version form to the tag form of line: for
// gueyp X.Y.Z, X.Y.Z-dev.N and X.Y.Z-exp.N become X.Y.Z-gueyp.1,
// X.Y.Z-gueyp.dev.N and X.Y.Z-gueyp.exp.N; any other version is unchanged.
func lineVersion(line, v string) string {
	if line != "gueyp" {
		return v
	}
	switch {
	case mainFormStable.MatchString(v):
		return v + "-gueyp.1"
	case mainFormDev.MatchString(v):
		return mainFormDev.ReplaceAllString(v, "$1-gueyp.dev.$2")
	case mainFormExp.MatchString(v):
		return mainFormExp.ReplaceAllString(v, "$1-gueyp.exp.$2")
	}
	return v
}

// tv maps a main-line version form to the default line's form.
func tv(v string) string { return lineVersion(defaultLine, v) }

func repoPath(parts ...string) string {
	return filepath.Join(append([]string{"..", ".."}, parts...)...)
}

func scriptPath(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(repoPath("install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// requireTools skips the test where install.sh cannot run.
func requireTools(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("install.sh does not run on windows")
	}
	for _, tool := range []string{"sh", "tar", "curl", "gzip"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not found on PATH", tool)
		}
	}
}

// sanitizedPath returns a directory of symlinks to every host executable except
// cosign and gh, so a host cosign or gh never changes a result.
func sanitizedPath(t *testing.T) string {
	t.Helper()
	return sanitizedAll.path(t)
}

// sanitizedPathNoCurl is sanitizedPath without curl, so install.sh uses wget.
func sanitizedPathNoCurl(t *testing.T) string {
	t.Helper()
	return sanitizedNoCurl.path(t)
}

func (s *sanitizedSet) path(t *testing.T) string {
	t.Helper()
	s.once.Do(func() {
		dir, err := os.MkdirTemp("", "install-path-")
		if err != nil {
			s.err = err
			return
		}
		s.dir = dir
		for _, entry := range filepath.SplitList(paths.FromOS().Var("PATH")) {
			files, err := os.ReadDir(entry)
			if err != nil || !filepath.IsAbs(entry) {
				continue
			}
			for _, f := range files {
				name := f.Name()
				if slices.Contains(s.exclude, name) {
					continue
				}
				src := filepath.Join(entry, name)
				info, err := os.Stat(src)
				if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
					continue
				}
				// The first PATH entry wins: a later duplicate fails to link.
				_ = os.Symlink(src, filepath.Join(dir, name))
			}
		}
	})
	if s.err != nil {
		t.Fatalf("build sanitized PATH: %v", s.err)
	}
	return s.dir
}

// --- fake dist ---

type sumEntry struct{ hash, name string }

type dist struct {
	dir     string
	version string
	sha     map[string]string // archive name -> sha256 hex
}

func archiveName(version, goos, arch string) string {
	return fmt.Sprintf("agent-config_%s_%s_%s.tar.gz", version, goos, arch)
}

func writeFile(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func tarGz(t *testing.T, files map[string]struct {
	data []byte
	mode int64
}, order []string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range order {
		f := files[name]
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: f.mode, Size: int64(len(f.data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(f.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// buildDist writes a GoReleaser-shaped dist for version. Each mutate edits the
// checksums.txt entries before they are written.
func buildDist(t *testing.T, version string, mutate ...func([]sumEntry) []sumEntry) dist {
	t.Helper()
	return buildDistSigned(t, version, "", mutate...)
}

// buildDistSigned is buildDist with the bundles signed for the release
// workflow of signerRef (a branch name); "" takes the signer of the version's
// tag form.
func buildDistSigned(t *testing.T, version, signerRef string, mutate ...func([]sumEntry) []sumEntry) dist {
	t.Helper()
	agi := []byte("#!/bin/sh\nif [ \"${1:-}\" = --version ]; then echo " + version + "; fi\n")
	return buildDistWith(t, version, signerRef, agi, mutate...)
}

// buildDistAgi is buildDist with the agi file in every archive set to agi.
func buildDistAgi(t *testing.T, version string, agi []byte, mutate ...func([]sumEntry) []sumEntry) dist {
	t.Helper()
	return buildDistWith(t, version, "", agi, mutate...)
}

const signerPrefix = "https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/"

// signerRefOf is the branch whose release workflow signs a version's tag form:
// gueyp for the gueyp forms, next for the other pre-releases, main otherwise.
func signerRefOf(version string) string {
	switch {
	case strings.Contains(version, "-gueyp."):
		return "gueyp"
	case strings.Contains(version, "-"):
		return "next"
	}
	return "main"
}

func buildDistWith(t *testing.T, version, signerRef string, agi []byte, mutate ...func([]sumEntry) []sumEntry) dist {
	t.Helper()
	if signerRef == "" {
		signerRef = signerRefOf(version)
	}
	bundle := []byte(`{"identity":"` + signerPrefix + signerRef + `"}` + "\n")
	d := dist{dir: t.TempDir(), version: version, sha: map[string]string{}}
	type file = struct {
		data []byte
		mode int64
	}
	files := map[string]file{
		"agi":       {agi, 0o755},
		"LICENSE":   {[]byte("license\n"), 0o644},
		"README.md": {[]byte("readme\n"), 0o644},
	}
	var sums []sumEntry
	for _, goos := range []string{"linux", "darwin"} {
		for _, arch := range []string{"amd64", "arm64"} {
			name := archiveName(version, goos, arch)
			data := tarGz(t, files, []string{"agi", "LICENSE", "README.md"})
			writeFile(t, filepath.Join(d.dir, name), data, 0o644)
			sum := sha256.Sum256(data)
			d.sha[name] = hex.EncodeToString(sum[:])
			sums = append(sums, sumEntry{d.sha[name], name})
		}
	}
	for _, m := range mutate {
		sums = m(sums)
	}
	var out strings.Builder
	for _, s := range sums {
		fmt.Fprintf(&out, "%s  %s\n", s.hash, s.name)
	}
	writeFile(t, filepath.Join(d.dir, "checksums.txt"), []byte(out.String()), 0o644)
	writeFile(t, filepath.Join(d.dir, "checksums.txt.sigstore.json"), bundle, 0o644)
	writeFile(t, filepath.Join(d.dir, "attestation.sigstore.json"), bundle, 0o644)
	return d
}

// --- servers ---

func serve(t *testing.T, d dist, stable bool) *releaseserver.Server {
	t.Helper()
	return releaseserver.StartT(t, releaseserver.Options{Dir: d.dir, Stable: stable})
}

// repoRelease is one release held by a repo of serveRepos.
type repoRelease struct {
	d      dist
	stable bool
}

// serveRepos serves several releases per repo behind one URL. A repo listing is
// the concatenation of the JSON arrays of its releases (an empty repo lists
// none); every other path goes to the release server holding the tag in it.
// overrides maps an exact path to a JSON body. Listings are paged as on GitHub.
func serveRepos(t *testing.T, repos map[string][]repoRelease, overrides map[string]string) string {
	t.Helper()
	type held struct {
		repo, version string
		h             http.Handler
	}
	var all []held
	for repo, rels := range repos {
		for _, rel := range rels {
			s := releaseserver.StartT(t, releaseserver.Options{Dir: rel.d.dir, Repos: []string{repo}, Stable: rel.stable})
			all = append(all, held{repo, rel.d.version, s.Handler()})
		}
	}
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if body, ok := overrides[p]; ok {
			w.Header().Set("Content-Type", "application/json")
			var list []json.RawMessage
			if isListing(p) && json.Unmarshal([]byte(body), &list) == nil {
				_ = json.NewEncoder(w).Encode(releaseserver.Page(r.URL.Query(), list))
				return
			}
			_, _ = io.WriteString(w, body)
			return
		}
		for repo := range repos {
			if p != "/repos/"+repo+"/releases" {
				continue
			}
			list := []json.RawMessage{}
			for _, h := range all {
				if h.repo != repo {
					continue
				}
				rec := httptest.NewRecorder()
				h.h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
				var one []json.RawMessage
				if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				list = append(list, one...)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(releaseserver.Page(r.URL.Query(), list))
			return
		}
		for _, h := range all {
			tag := "/v" + h.version
			if strings.Contains(p, "/"+h.repo+"/") && (strings.Contains(p, tag+"/") || strings.HasSuffix(p, tag)) {
				h.h.ServeHTTP(w, r)
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(front.Close)
	// httptest listens on 127.0.0.1 with a port, which install.sh accepts.
	return front.URL
}

// listingOf is a release listing body holding one release per tag.
func listingOf(tags ...string) string {
	var items []string
	for _, tag := range tags {
		items = append(items, `{"tag_name":"`+tag+`","prerelease":false}`)
	}
	return "[" + strings.Join(items, ",") + "]"
}

// serveListing serves only a release listing of tags for repoStable; nothing
// can be downloaded, so it suits --dry-run and selection-failure tests.
func serveListing(t *testing.T, tags ...string) string {
	t.Helper()
	return serveRepos(t, map[string][]repoRelease{repoStable: nil},
		map[string]string{"/repos/" + repoStable + "/releases": listingOf(tags...)})
}

// --- runner ---

type rig struct {
	t       *testing.T
	home    string
	tmp     string
	fakeDir string
	url     string
	line    string   // release line the installer runs as
	cosign  string   // cosign log path once addCosign ran
	ghLog   string   // gh log path once addGh ran
	shell   []string // shell argv prefix; default sh
	noCurl  bool     // run with a PATH that has no curl
	noBase  bool     // leave AGI_RELEASE_BASE_URL unset
	xtrace  bool     // run the shell with -x
	curlLog string   // curl proxy log path once addCurlProxy ran
	env     []string
}

type result struct {
	stdout, stderr string
	code           int
}

func newRig(t *testing.T, url string) *rig { return newRigLine(t, url, defaultLine) }

// newRigLine is newRig running install.sh as release line line.
func newRigLine(t *testing.T, url, line string) *rig {
	t.Helper()
	requireTools(t)
	r := &rig{t: t, home: t.TempDir(), tmp: t.TempDir(), fakeDir: t.TempDir(), url: url, line: line}
	real, err := exec.LookPath("uname")
	if err != nil {
		t.Skip("uname not found on PATH")
	}
	script := "#!/bin/sh\n" +
		"case \"${1:-}\" in\n" +
		"-s) if [ -n \"${FAKE_OS:-}\" ]; then echo \"$FAKE_OS\"; exit 0; fi ;;\n" +
		"-m) if [ -n \"${FAKE_ARCH:-}\" ]; then echo \"$FAKE_ARCH\"; exit 0; fi ;;\n" +
		"esac\n" +
		"exec " + real + " \"$@\"\n"
	writeFile(t, filepath.Join(r.fakeDir, "uname"), []byte(script), 0o755)
	return r
}

func (r *rig) binDir() string { return filepath.Join(r.home, ".local", "bin") }

// addCosign puts a fake cosign v3 on PATH; verify-blob exits with exit.
func (r *rig) addCosign(exit int) { r.addCosignVersion("v3.0.2", exit) }

// addCosignVersion is addCosign with a chosen GitVersion.
func (r *rig) addCosignVersion(version string, exit int) {
	r.t.Helper()
	script := "#!/bin/sh\n" +
		"case \"${1:-}\" in\n" +
		"version) echo 'GitVersion:    " + version + "' ;;\n" +
		"verify-blob) shift; echo \"$*\" >> \"$FAKE_COSIGN_LOG\"\n" +
		"if [ \"${FAKE_COSIGN_EXIT:-0}\" != 0 ]; then exit \"$FAKE_COSIGN_EXIT\"; fi\n" +
		"b=; re=\n" +
		"while [ $# -gt 0 ]; do\n" +
		"case \"$1\" in\n" +
		"--bundle) b=${2:-}; shift ;;\n" +
		"--certificate-identity-regexp) re=${2:-}; shift ;;\n" +
		"esac\n" +
		"shift\n" +
		"done\n" +
		"id=$(sed -n 's/.*\"identity\":\"\\([^\"]*\\)\".*/\\1/p' \"$b\")\n" +
		"if [ -n \"$id\" ] && [ -n \"$re\" ] && printf '%s\\n' \"$id\" | grep -Eq \"$re\"; then exit 0; fi\n" +
		"echo \"fake cosign: identity '$id' does not match '$re'\" >&2; exit 1 ;;\n" +
		"esac\n"
	writeFile(r.t, filepath.Join(r.fakeDir, "cosign"), []byte(script), 0o755)
	r.cosign = filepath.Join(r.t.TempDir(), "cosign.log")
	r.env = append(r.env, "FAKE_COSIGN_LOG="+r.cosign, fmt.Sprintf("FAKE_COSIGN_EXIT=%d", exit))
}

func (r *rig) cosignLog() string {
	r.t.Helper()
	data, err := os.ReadFile(r.cosign)
	if err != nil {
		r.t.Fatalf("read cosign log: %v", err)
	}
	return string(data)
}

// addGh puts a fake gh on PATH. gh auth status exits auth; gh attestation
// verify logs its arguments and exits verify.
func (r *rig) addGh(auth, verify int) {
	r.t.Helper()
	script := "#!/bin/sh\n" +
		"case \"${1:-}\" in\n" +
		"auth) exit \"${FAKE_GH_AUTH:-0}\" ;;\n" +
		"attestation) echo \"$*\" >> \"$FAKE_GH_LOG\"\n" +
		"if [ \"${FAKE_GH_EXIT:-0}\" != 0 ]; then exit \"$FAKE_GH_EXIT\"; fi\n" +
		"b=; re=\n" +
		"while [ $# -gt 0 ]; do\n" +
		"case \"$1\" in\n" +
		"--bundle) b=${2:-}; shift ;;\n" +
		"--cert-identity-regex) re=${2:-}; shift ;;\n" +
		"esac\n" +
		"shift\n" +
		"done\n" +
		"id=$(sed -n 's/.*\"identity\":\"\\([^\"]*\\)\".*/\\1/p' \"$b\")\n" +
		"if [ -n \"$id\" ] && [ -n \"$re\" ] && printf '%s\\n' \"$id\" | grep -Eq \"$re\"; then exit 0; fi\n" +
		"echo \"fake gh: identity '$id' does not match '$re'\" >&2; exit 1 ;;\n" +
		"esac\n"
	writeFile(r.t, filepath.Join(r.fakeDir, "gh"), []byte(script), 0o755)
	r.ghLog = filepath.Join(r.t.TempDir(), "gh.log")
	r.env = append(r.env, "FAKE_GH_LOG="+r.ghLog, fmt.Sprintf("FAKE_GH_AUTH=%d", auth), fmt.Sprintf("FAKE_GH_EXIT=%d", verify))
}

// addCurlProxy puts a curl on PATH that logs each call (the URL, and AUTH:
// plus the contents of any -H @FILE header file), points the https://github.com
// and https://api.github.com prefixes at upstream, allows plain http, and runs
// the real curl.
func (r *rig) addCurlProxy(upstream string) {
	r.t.Helper()
	real, err := exec.LookPath("curl")
	if err != nil {
		r.t.Skip("curl not found on PATH")
	}
	script := "#!/bin/sh\n" +
		"prev=\n" +
		"n=$#\n" +
		"while [ \"$n\" -gt 0 ]; do\n" +
		"a=$1\n" +
		"shift\n" +
		"n=$((n - 1))\n" +
		"orig=$a\n" +
		"case \"$prev\" in\n" +
		"--proto|--proto-redir) a='=http,https' ;;\n" +
		"-H) case \"$a\" in @*) echo \"AUTH:$(cat \"${a#@}\")\" >> \"$FAKE_CURL_LOG\" ;; esac ;;\n" +
		"esac\n" +
		"case \"$a\" in\n" +
		"https://api.github.com*|https://github.com*)\n" +
		"echo \"$a\" >> \"$FAKE_CURL_LOG\"\n" +
		"a=\"$FAKE_UPSTREAM${a#https://api.github.com}\"\n" +
		"case \"$orig\" in https://github.com*) a=\"$FAKE_UPSTREAM${orig#https://github.com}\" ;; esac ;;\n" +
		"esac\n" +
		"set -- \"$@\" \"$a\"\n" +
		"prev=$orig\n" +
		"done\n" +
		"exec \"$FAKE_REAL_CURL\" \"$@\"\n"
	writeFile(r.t, filepath.Join(r.fakeDir, "curl"), []byte(script), 0o755)
	r.curlLog = filepath.Join(r.t.TempDir(), "curl.log")
	r.env = append(r.env, "FAKE_CURL_LOG="+r.curlLog, "FAKE_UPSTREAM="+upstream, "FAKE_REAL_CURL="+real)
}

// readLog returns a fake tool's log, or "" when the tool never logged.
func (r *rig) readLog(path string) string {
	r.t.Helper()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		r.t.Fatalf("read log: %v", err)
	}
	return string(data)
}

func (r *rig) run(args ...string) result { return r.runEnv(nil, args...) }

// runEnv runs install.sh with a from-scratch environment plus extra KEY=VALUE
// pairs, and fails the test if the run leaves anything in TMPDIR.
func (r *rig) runEnv(extra []string, args ...string) result {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	shell := r.shell
	if len(shell) == 0 {
		shell = []string{"sh"}
	}
	base := sanitizedPath(r.t)
	if r.noCurl {
		base = sanitizedPathNoCurl(r.t)
	}
	argv := append(append([]string{}, shell[1:]...), lineScript(r.t, r.line))
	if r.xtrace {
		argv = append([]string{"-x"}, argv...)
	}
	cmd := exec.CommandContext(ctx, shell[0], append(argv, args...)...)
	env := []string{
		"HOME=" + r.home,
		"TMPDIR=" + r.tmp,
		"PATH=" + r.fakeDir + string(os.PathListSeparator) + base,
	}
	if !r.noBase {
		env = append(env, "AGI_RELEASE_BASE_URL="+r.url)
	}
	cmd.Env = append(env, append(r.env, extra...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		code = exitErr.ExitCode()
	default:
		r.t.Fatalf("run install.sh: %v", err)
	}
	if entries, err := os.ReadDir(r.tmp); err != nil || len(entries) != 0 {
		r.t.Errorf("TMPDIR not empty after run: %v (err %v)", entries, err)
	}
	return result{stdout.String(), stderr.String(), code}
}

// --- assertions ---

func (r *rig) installed(name string) bool {
	_, err := os.Lstat(filepath.Join(r.binDir(), name))
	return err == nil
}

func (r *rig) assertNothingInstalled() {
	r.t.Helper()
	for _, n := range []string{"agi", "agent-config", "model-ladder", "agi.receipt.json"} {
		if r.installed(n) {
			r.t.Errorf("%s was installed", n)
		}
	}
}

func (r *rig) assertFailed(res result, want string) {
	r.t.Helper()
	if res.code == 0 {
		r.t.Errorf("exit 0, want failure; stderr:\n%s", res.stderr)
	}
	if !strings.Contains(res.stderr, want) {
		r.t.Errorf("stderr lacks %q:\n%s", want, res.stderr)
	}
}

func (r *rig) assertOK(res result) {
	r.t.Helper()
	if res.code != 0 {
		r.t.Fatalf("exit %d; stderr:\n%s", res.code, res.stderr)
	}
}

// agiVersion runs the installed agi --version.
func (r *rig) agiVersion() string {
	r.t.Helper()
	cmd := exec.Command(filepath.Join(r.binDir(), "agi"), "--version")
	cmd.Env = []string{"PATH=" + sanitizedPath(r.t)}
	out, err := cmd.Output()
	if err != nil {
		r.t.Fatalf("agi --version: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func (r *rig) assertAliases() {
	r.t.Helper()
	for _, n := range []string{"agent-config", "model-ladder"} {
		target, err := os.Readlink(filepath.Join(r.binDir(), n))
		if err != nil || target != "agi" {
			r.t.Errorf("%s: link target %q (err %v), want agi", n, target, err)
		}
	}
}
