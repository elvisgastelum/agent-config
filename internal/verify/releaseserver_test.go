package verify

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/sigstore/sigstore-go/pkg/root"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/version"
	"github.com/elvisgastelum/agent-config/tools/releaseserver"
	"github.com/elvisgastelum/agent-config/tools/releaseserver/testcosign"
)

const serverRepo = "elvisgastelum/agent-config"

type dist struct {
	dir       string
	version   string
	assets    []string // archive names
	checksums []byte
	bundle    []byte
}

// newDist writes a dist dir the way GoReleaser leaves it: two archives, a
// sorted checksums.txt and a signed bundle.
func newDist(t *testing.T) (dist, Options) {
	t.Helper()
	d := dist{dir: t.TempDir(), version: "0.30.0-alpha.1"}
	for _, platform := range []string{"darwin_arm64", "linux_amd64"} {
		name := fmt.Sprintf("agent-config_%s_%s.tar.gz", d.version, platform)
		data := make([]byte, 2048)
		if _, err := rand.Read(data); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d.dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
		d.assets = append(d.assets, name)
		d.checksums = append(d.checksums, []byte(sum(data)+"  "+name+"\n")...)
	}
	sort.Strings(d.assets)
	vs := newSigstore(t)
	d.bundle = signBundle(t, vs, IdentityStable, Issuer, d.checksums)
	d.write(t, ChecksumsAsset, d.checksums)
	d.write(t, BundleAsset, d.bundle)
	return d, opts(vs)
}

func (d dist) write(t *testing.T, name string, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(d.dir, name), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// download serves d.dir and downloads every asset into a fresh dir.
func download(t *testing.T, d dist) string {
	t.Helper()
	s := releaseserver.StartT(t, releaseserver.Options{Dir: d.dir, Repos: []string{serverRepo}})
	out := t.TempDir()
	for _, name := range append([]string{ChecksumsAsset, BundleAsset}, d.assets...) {
		resp, err := http.Get(s.DownloadURL(serverRepo, name))
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d", name, resp.StatusCode)
		}
		if err := os.WriteFile(filepath.Join(out, name), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func verifyDownloaded(t *testing.T, d dist, dir string, o Options) error {
	t.Helper()
	checksums, err := os.ReadFile(filepath.Join(dir, ChecksumsAsset))
	if err != nil {
		t.Fatal(err)
	}
	bundleJSON, err := os.ReadFile(filepath.Join(dir, BundleAsset))
	if err != nil {
		t.Fatal(err)
	}
	c, err := VerifyChecksums(version.LineMain, checksums, bundleJSON, o)
	if err != nil {
		return err
	}
	for _, name := range d.assets {
		if err := c.VerifyFile(name, filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

func TestFakeReleaseServer(t *testing.T) {
	t.Run("real files pass", func(t *testing.T) {
		d, o := newDist(t)
		dir := download(t, d)
		if err := verifyDownloaded(t, d, dir, o); err != nil {
			t.Fatal(err)
		}
		for _, name := range d.assets {
			if err := VerifyRelease(version.LineMain, filepath.Join(dir, name), name, d.checksums, d.bundle, o); err != nil {
				t.Fatalf("VerifyRelease %s: %v", name, err)
			}
		}
	})

	t.Run("tampered archive", func(t *testing.T) {
		d, o := newDist(t)
		p := filepath.Join(d.dir, d.assets[0])
		data, _ := os.ReadFile(p)
		d.write(t, d.assets[0], flipByte(data))
		if err := verifyDownloaded(t, d, download(t, d), o); !errors.Is(err, ErrChecksumMismatch) {
			t.Fatalf("err = %v, want ErrChecksumMismatch", err)
		}
	})

	t.Run("tampered checksums", func(t *testing.T) {
		d, o := newDist(t)
		d.write(t, ChecksumsAsset, flipByte(d.checksums))
		if err := verifyDownloaded(t, d, download(t, d), o); !errors.Is(err, ErrSignature) {
			t.Fatalf("err = %v, want ErrSignature", err)
		}
	})

	t.Run("tampered bundle", func(t *testing.T) {
		d, o := newDist(t)
		d.write(t, BundleAsset, tamperSignature(t, d.bundle))
		if err := verifyDownloaded(t, d, download(t, d), o); !errors.Is(err, ErrSignature) {
			t.Fatalf("err = %v, want ErrSignature", err)
		}
	})

	t.Run("wrong identity option", func(t *testing.T) {
		d, o := newDist(t)
		o.Identities = []string{IdentityNext}
		if err := verifyDownloaded(t, d, download(t, d), o); !errors.Is(err, ErrSignature) {
			t.Fatalf("err = %v, want ErrSignature", err)
		}
	})
}

// stageSpec is one release to stage: its version and the release line whose
// workflow identity signs it ("main", "next" or "gueyp").
type stageSpec struct{ version, identity string }

var stageArchiveRE = regexp.MustCompile(`^agent-config_(.+)_(linux|darwin|windows)_(amd64|arm64)\.(tar\.gz|zip)$`)

var stageIdentities = map[string]string{"main": IdentityStable, "next": IdentityNext, "gueyp": IdentityGueyp}

// stageReleases turns the archives in from (one source version) into one
// signed release directory <to>/<version> per spec, all signed in one virtual
// Sigstore, and writes that Sigstore's public trust material to
// <to>/trusted_root.json, whose path it returns. No key material is written.
func stageReleases(t *testing.T, from, to string, specs []stageSpec) string {
	t.Helper()
	entries, err := os.ReadDir(from)
	if err != nil {
		t.Fatal(err)
	}
	srcVersion, hostArchive := "", ""
	found := 0
	for _, e := range entries {
		m := stageArchiveRE.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		if srcVersion != "" && srcVersion != m[1] {
			t.Fatalf("archives in %s disagree on the version: %q and %q", from, srcVersion, m[1])
		}
		srcVersion = m[1]
		found++
		if m[2] == runtime.GOOS && m[3] == runtime.GOARCH {
			hostArchive = e.Name()
		}
	}
	if found == 0 {
		t.Fatalf("no agent-config_<version>_<os>_<arch> archives in %s", from)
	}
	if hostArchive == "" {
		t.Fatalf("no agent-config_%s_%s_%s archive in %s", srcVersion, runtime.GOOS, runtime.GOARCH, from)
	}

	vs := newSigstore(t)
	tr, err := root.NewTrustedRoot(root.TrustedRootMediaType01, vs.FulcioCertificateAuthorities(), rawLogIDs(t, vs.CTLogs()), vs.TimestampingAuthorities(), rawLogIDs(t, vs.RekorLogs()))
	if err != nil {
		t.Fatalf("trusted root: %v", err)
	}
	rootJSON, err := json.MarshalIndent(tr, "", "  ")
	if err != nil {
		t.Fatalf("marshal trusted root: %v", err)
	}
	if err := os.MkdirAll(to, 0o755); err != nil {
		t.Fatal(err)
	}
	rootPath := filepath.Join(to, "trusted_root.json")
	if err := os.WriteFile(rootPath, rootJSON, 0o644); err != nil {
		t.Fatal(err)
	}

	for _, spec := range specs {
		identity, ok := stageIdentities[spec.identity]
		if !ok {
			t.Fatalf("unknown identity %q for %s, want main, next or gueyp", spec.identity, spec.version)
		}
		dir := filepath.Join(to, spec.version)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		name := strings.Replace(hostArchive, "agent-config_"+srcVersion+"_", "agent-config_"+spec.version+"_", 1)
		rewriteArchive(t, filepath.Join(from, hostArchive), filepath.Join(dir, name), buildAgi(t, spec.version))
		names := []string{name}
		var checksums []byte
		for _, name := range names {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			h := sha256.Sum256(data)
			checksums = append(checksums, []byte(hex.EncodeToString(h[:])+"  "+name+"\n")...)
		}
		for name, data := range map[string][]byte{
			releaseserver.ChecksumsAsset: checksums,
			releaseserver.SignatureAsset: signBundle(t, vs, identity, Issuer, checksums),
		} {
			if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return rootPath
}

// rawLogIDs rewrites each log's ID from the ASCII hex of the key ID, as the
// virtual Sigstore sets it, to the raw key ID bytes a trusted_root.json
// carries, so the root reloaded from JSON finds each log under the same key ID.
func rawLogIDs(t *testing.T, logs map[string]*root.TransparencyLog) map[string]*root.TransparencyLog {
	t.Helper()
	out := make(map[string]*root.TransparencyLog, len(logs))
	for id, l := range logs {
		raw, err := hex.DecodeString(id)
		if err != nil {
			t.Fatalf("log id %q: %v", id, err)
		}
		c := *l
		c.ID = raw
		out[id] = &c
	}
	return out
}

// stageBuildTag makes a staged agi verify its own updates against the root named by
// AGI_TEST_TRUSTED_ROOT (internal/selfupdate/trustroot_e2e.go) instead of the public one, which
// signed none of the staged releases.
const stageBuildTag = "agi_test_trust_root"

// buildAgi builds cmd/agi for the host with version v and its release line
// stamped in, so the staged binary reports the version of the release it ships
// in (install.sh checks that) and updates like a release of that line. The ldflags mirror the agi build in .goreleaser.yaml; only stageBuildTag differs. It returns the
// binary path, in a t.TempDir().
func buildAgi(t *testing.T, v string) string {
	t.Helper()
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		goBin = "go"
	}
	modOut, err := exec.Command(goBin, "env", "GOMOD").Output()
	if err != nil || len(bytes.TrimSpace(modOut)) == 0 {
		t.Fatalf("go env GOMOD: %v", err)
	}
	moduleRoot := filepath.Dir(strings.TrimSpace(string(modOut)))
	out := filepath.Join(t.TempDir(), "agi")
	if runtime.GOOS == "windows" {
		out += ".exe"
	}
	line, _, ok := version.Classify(v)
	if !ok {
		t.Fatalf("%s is not a release version of a known line", v)
	}
	const pkg = "github.com/elvisgastelum/agent-config/internal/version"
	cmd := exec.Command(goBin, "build", "-trimpath", "-tags", stageBuildTag,
		"-ldflags", "-s -w -X "+pkg+".Version="+v+" -X "+pkg+".Line="+line,
		"-o", out, "./cmd/agi")
	cmd.Dir = moduleRoot
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/agi: %v\n%s", err, b)
	}
	return out
}

// isAgiEntry reports whether an archive entry is the agi binary.
func isAgiEntry(name string) bool {
	b := path.Base(name)
	return b == "agi" || b == "agi.exe"
}

// rewriteArchive copies the tar.gz or zip src to dst entry by entry, replacing
// the agi (or agi.exe) entry with the file at binary, keeping its header name
// and mode. It fails the test when src has no such entry.
func rewriteArchive(t *testing.T, src, dst, binary string) {
	t.Helper()
	bin, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	replaced := false
	if strings.HasSuffix(src, ".zip") {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatalf("read %s: %v", src, err)
		}
		zw := zip.NewWriter(&out)
		for _, f := range zr.File {
			h := f.FileHeader
			body := func() []byte {
				rc, err := f.Open()
				if err != nil {
					t.Fatal(err)
				}
				defer rc.Close()
				b, err := io.ReadAll(rc)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			var content []byte
			if !f.FileInfo().IsDir() && isAgiEntry(f.Name) {
				content, replaced = bin, true
			} else {
				content = body()
			}
			h.CompressedSize64, h.UncompressedSize64, h.CRC32 = 0, 0, 0
			w, err := zw.CreateHeader(&h)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write(content); err != nil {
				t.Fatal(err)
			}
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
	} else {
		gr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("read %s: %v", src, err)
		}
		tr := tar.NewReader(gr)
		gw := gzip.NewWriter(&out)
		tw := tar.NewWriter(gw)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("read %s: %v", src, err)
			}
			content, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			if h.Typeflag == tar.TypeReg && isAgiEntry(h.Name) {
				content, replaced = bin, true
			}
			h.Size = int64(len(content))
			if err := tw.WriteHeader(h); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write(content); err != nil {
				t.Fatal(err)
			}
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gw.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if !replaced {
		t.Fatalf("no agi entry in %s", src)
	}
	if err := os.WriteFile(dst, out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestStageSignedReleases stages signed releases from a snapshot dist/ for the
// install workflow. For each release it takes the host platform archive of
// dist/, rebuilds cmd/agi for the host with the release version stamped in
// (so the installed binary reports the version the installer expects), and
// swaps it into the archive in place of the agi entry. CI runs it with
//
//	go test -count=1 -run '^TestStageSignedReleases$' ./internal/verify/
//
// and AGI_STAGE_FROM (the dist/ directory), AGI_STAGE_TO (the output
// directory) and AGI_STAGE_RELEASES (whitespace- or comma-separated
// version=identity pairs, identity being main, next or gueyp). It is a test so
// it reuses the virtual Sigstore helpers above. No key material is written,
// only public trust material (trusted_root.json). It skips unless
// AGI_STAGE_FROM is set.
func TestStageSignedReleases(t *testing.T) {
	env := paths.FromOS()
	from := env.Var("AGI_STAGE_FROM")
	if from == "" {
		t.Skip("AGI_STAGE_FROM is not set")
	}
	to := env.Var("AGI_STAGE_TO")
	if to == "" {
		t.Fatal("AGI_STAGE_TO is not set")
	}
	var specs []stageSpec
	for _, pair := range strings.FieldsFunc(env.Var("AGI_STAGE_RELEASES"), func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' }) {
		v, id, ok := strings.Cut(pair, "=")
		if !ok || v == "" || id == "" {
			t.Fatalf("bad AGI_STAGE_RELEASES entry %q, want version=identity", pair)
		}
		specs = append(specs, stageSpec{v, id})
	}
	if len(specs) == 0 {
		t.Fatal("AGI_STAGE_RELEASES names no release")
	}
	t.Logf("trusted root: %s", stageReleases(t, from, to, specs))
}

// installerRegexp is the identity regexp install.sh and install.ps1 pass to
// cosign verify-blob on the main line.
const installerRegexp = `^https://github\.com/elvisgastelum/agent-config/\.github/workflows/release\.yml@refs/heads/(main|next)$`

// writeSyntheticArchive writes a host-platform archive holding a placeholder
// agiName entry and a docs file, for stageReleases to rewrite.
func writeSyntheticArchive(t *testing.T, dst, agiName string) {
	t.Helper()
	var out bytes.Buffer
	if strings.HasSuffix(dst, ".zip") {
		zw := zip.NewWriter(&out)
		for name, body := range map[string]string{agiName: "placeholder", "README.md": "docs"} {
			w, err := zw.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte(body))
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
	} else {
		gw := gzip.NewWriter(&out)
		tw := tar.NewWriter(gw)
		for _, f := range []struct{ name, body string }{{agiName, "placeholder"}, {"README.md", "docs"}} {
			if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o755, Size: int64(len(f.body)), Typeflag: tar.TypeReg}); err != nil {
				t.Fatal(err)
			}
			_, _ = tw.Write([]byte(f.body))
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gw.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(dst, out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runCosign(env map[string]string, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := testcosign.Run(args, func(k string) string { return env[k] }, &out, &errb)
	return code, out.String(), errb.String()
}

func verifyBlobArgs(dir string) []string {
	return []string{"verify-blob",
		"--bundle", filepath.Join(dir, releaseserver.SignatureAsset),
		"--certificate-identity-regexp", installerRegexp,
		"--certificate-oidc-issuer", Issuer,
		filepath.Join(dir, releaseserver.ChecksumsAsset)}
}

func TestStagedReleasesWithTestCosign(t *testing.T) {
	from := t.TempDir()
	ext, agiName := "tar.gz", "agi"
	if runtime.GOOS == "windows" {
		ext, agiName = "zip", "agi.exe"
	}
	srcArchive := filepath.Join(from, fmt.Sprintf("agent-config_0.30.0-0.snapshot_%s_%s.%s", runtime.GOOS, runtime.GOARCH, ext))
	writeSyntheticArchive(t, srcArchive, agiName)
	to := t.TempDir()
	rootPath := stageReleases(t, from, to, []stageSpec{
		{"0.30.1", "main"}, {"0.31.0-dev.1", "next"}, {"0.31.0-exp.1", "next"}, {"0.30.0", "main"}, {"0.31.0-dev.2", "gueyp"},
	})
	env := map[string]string{testcosign.EnvTrustedRoot: rootPath}

	for _, tc := range []struct {
		version string
		want    int
	}{{"0.30.1", 0}, {"0.31.0-dev.1", 0}, {"0.31.0-exp.1", 0}, {"0.30.0", 0}, {"0.31.0-dev.2", 1}} {
		dir := filepath.Join(to, tc.version)
		staged := fmt.Sprintf("agent-config_%s_%s_%s.%s", tc.version, runtime.GOOS, runtime.GOARCH, ext)
		if _, err := os.Stat(filepath.Join(dir, staged)); err != nil {
			t.Fatalf("%s: %v", tc.version, err)
		}
		code, _, stderr := runCosign(env, verifyBlobArgs(dir)...)
		if code != tc.want {
			t.Errorf("%s: exit %d, want %d (%s)", tc.version, code, tc.want, stderr)
		}
		if tc.want == 0 && !strings.Contains(stderr, "Verified OK") {
			t.Errorf("%s: stderr %q has no Verified OK", tc.version, stderr)
		}
		if tc.want == 1 && !strings.HasPrefix(stderr, "Error: ") {
			t.Errorf("%s: stderr %q has no Error: prefix", tc.version, stderr)
		}
	}

	t.Run("--flag=value form", func(t *testing.T) {
		dir := filepath.Join(to, "0.30.1")
		code, _, stderr := runCosign(env, "verify-blob",
			"--bundle="+filepath.Join(dir, releaseserver.SignatureAsset),
			"--certificate-identity-regexp="+installerRegexp,
			"--certificate-oidc-issuer="+Issuer,
			filepath.Join(dir, releaseserver.ChecksumsAsset))
		if code != 0 {
			t.Fatalf("exit %d: %s", code, stderr)
		}
	})

	t.Run("tampered checksums", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(to, "0.30.1")
		for _, name := range []string{releaseserver.ChecksumsAsset, releaseserver.SignatureAsset} {
			data, err := os.ReadFile(filepath.Join(src, name))
			if err != nil {
				t.Fatal(err)
			}
			if name == releaseserver.ChecksumsAsset {
				data = flipByte(data)
			}
			if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if code, _, stderr := runCosign(env, verifyBlobArgs(dir)...); code != 1 {
			t.Fatalf("exit %d, want 1 (%s)", code, stderr)
		}
	})

	t.Run("missing trusted root env", func(t *testing.T) {
		if code, _, _ := runCosign(nil, "version"); code != 2 {
			t.Fatalf("version: exit %d, want 2", code)
		}
		if code, _, _ := runCosign(nil, verifyBlobArgs(filepath.Join(to, "0.30.1"))...); code != 2 {
			t.Fatalf("verify-blob: exit %d, want 2", code)
		}
	})

	t.Run("usage errors", func(t *testing.T) {
		args := verifyBlobArgs(filepath.Join(to, "0.30.1"))
		for name, a := range map[string][]string{
			"no subcommand": nil,
			"unknown":       {"sign-blob"},
			"no artifact":   args[:len(args)-1],
			"extra flag":    append([]string{"verify-blob", "--yes"}, args[1:]...),
		} {
			if code, _, _ := runCosign(env, a...); code != 2 {
				t.Errorf("%s: exit %d, want 2", name, code)
			}
		}
	})

	t.Run("version", func(t *testing.T) {
		code, stdout, _ := runCosign(env, "version")
		if code != 0 || !regexp.MustCompile(`(?m)^GitVersion:\s+v3\.`).MatchString(stdout) {
			t.Fatalf("exit %d, stdout %q", code, stdout)
		}
	})

	t.Run("served in order", func(t *testing.T) {
		order := []string{"0.30.1", "0.31.0-dev.1", "0.31.0-exp.1", "0.30.0"}
		var dirs []string
		for _, v := range order[1:] {
			dirs = append(dirs, filepath.Join(to, v))
		}
		s := releaseserver.StartT(t, releaseserver.Options{Dir: filepath.Join(to, order[0]), Dirs: dirs, Repos: []string{serverRepo}})
		resp, err := http.Get(s.URL + "/repos/" + serverRepo + "/releases")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var list []struct {
			TagName string `json:"tag_name"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range list {
			got = append(got, r.TagName)
		}
		want := []string{"v0.30.1", "v0.31.0-dev.1", "v0.31.0-exp.1", "v0.30.0"}
		if !slices.Equal(got, want) {
			t.Fatalf("tags = %v, want %v", got, want)
		}
	})
}
