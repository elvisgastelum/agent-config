package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/verify"
	"github.com/elvisgastelum/agent-config/tools/releaseserver"
)

// tamper says what to change in a release after its checksums and bundle were made.
type tamper int

const (
	tamperNone tamper = iota
	tamperArchive
	tamperChecksums
	tamperBundle
	tamperIdentity
)

// relSpec describes one release in a fixture repo.
type relSpec struct {
	version string
	// signer is the identity that signs the release; empty means
	// verify.IdentityStable.
	signer string
	// script is the whole agi script; empty means one printing version.
	script string
	tamper tamper
}

func (s relSpec) scriptBody() string {
	if s.script != "" {
		return s.script
	}
	return "#!/bin/sh\necho " + s.version + "\n"
}

func skipWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("executes a shell-script binary")
	}
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// fakeBundle is the stand-in Sigstore bundle fakeVerify accepts for identity
// and checksums.
func fakeBundle(identity string, checksums []byte) []byte {
	sum := sha256.Sum256(checksums)
	return []byte("fake-bundle " + identity + " " + hex.EncodeToString(sum[:]))
}

// fakeVerify stands in for Sigstore: it accepts only the fake bundle made for
// one of these identities and these checksums.
func fakeVerify(checksums, bundle []byte, identities []string) (FileVerifier, error) {
	ok := false
	for _, identity := range identities {
		ok = ok || bytes.Equal(bundle, fakeBundle(identity, checksums))
	}
	if !ok {
		return nil, fmt.Errorf("fake bundle does not match checksums for %v", identities)
	}
	sums := map[string]string{}
	for _, line := range strings.Split(string(checksums), "\n") {
		if sum, name, ok := strings.Cut(line, "  "); ok {
			sums[name] = sum
		}
	}
	return fakeFiles(sums), nil
}

type fakeFiles map[string]string

func (f fakeFiles) VerifyFile(asset, path string) error {
	want, ok := f[asset]
	if !ok {
		return fmt.Errorf("no checksum for %s", asset)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != want {
		return fmt.Errorf("checksum mismatch for %s", asset)
	}
	return nil
}

// release is a written dist dir.
type release struct {
	dir        string
	archive    string
	archiveSHA string
	version    string
}

// writeRelease writes a GoReleaser-like dist dir for spec, signed (fake) by
// Repo's release workflow whatever repo serves it.
func writeRelease(t *testing.T, spec relSpec, repo string) release {
	t.Helper()
	dir := t.TempDir()
	name := assetName(spec.version, runtime.GOOS, runtime.GOARCH)

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte(spec.scriptBody())
	if err := tw.WriteHeader(&tar.Header{Name: "agi", Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	archive := buf.Bytes()
	archiveSHA := sha256Hex(archive)
	checksums := []byte(archiveSHA + "  " + name + "\n")
	identity := verify.IdentityStable
	if spec.signer != "" {
		identity = spec.signer
	}
	bundle := fakeBundle(identity, checksums)

	switch spec.tamper {
	case tamperArchive:
		archive = append(bytes.Clone(archive), 'x')
	case tamperChecksums:
		checksums = append(bytes.Clone(checksums), '\n')
	case tamperBundle:
		bundle = append(bytes.Clone(bundle), 'x')
	case tamperIdentity:
		// Signed by another release line's workflow.
		bundle = fakeBundle(verify.IdentityGueyp, checksums)
	}
	for n, data := range map[string][]byte{name: archive, verify.ChecksumsAsset: checksums, verify.BundleAsset: bundle} {
		if err := os.WriteFile(filepath.Join(dir, n), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return release{dir: dir, archive: name, archiveSHA: archiveSHA, version: spec.version}
}

// newWorld serves a stable release and a pre release, both on Repo, behind
// one URL; a nil spec means no such release.
func newWorld(t *testing.T, stable, pre *relSpec) string {
	t.Helper()
	var s, p *release
	if stable != nil {
		r := writeRelease(t, *stable, Repo)
		s = &r
	}
	if pre != nil {
		r := writeRelease(t, *pre, Repo)
		p = &r
	}
	return serveReleases(t, s, p)
}

// serveReleases serves written releases, both on Repo; nil means no such
// release.
func serveReleases(t *testing.T, stable, pre *release) string {
	t.Helper()
	var pairs []served
	if stable != nil {
		pairs = append(pairs, served{Repo, *stable})
	}
	if pre != nil {
		pairs = append(pairs, served{Repo, *pre})
	}
	return serveWorld(t, pairs...)
}

// served is one release held by one repo.
type served struct {
	repo string
	rel  release
}

// world writes specs as releases of repo, for serveWorld.
func world(t *testing.T, repo string, specs ...string) []served {
	t.Helper()
	var out []served
	for _, v := range specs {
		out = append(out, served{repo, writeRelease(t, relSpec{version: v}, repo)})
	}
	return out
}

// serveWorld serves any number of releases per repo behind one URL. A repo's
// listing is the concatenation of its releases' listings ([] when none); a
// per-tag path goes to the server holding that version on that repo.
func serveWorld(t *testing.T, pairs ...served) string {
	t.Helper()
	type entry struct {
		served
		h http.Handler
	}
	var entries []entry
	for _, p := range pairs {
		h := releaseserver.StartT(t, releaseserver.Options{
			Dir: p.rel.dir, Repos: []string{p.repo}, Stable: !strings.Contains(p.rel.version, "-"),
		}).Handler()
		entries = append(entries, entry{p, h})
	}
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		for _, repo := range []string{Repo, archivedRepo} {
			if path != "/repos/"+repo+"/releases" {
				continue
			}
			all := []json.RawMessage{}
			for _, e := range entries {
				if e.repo != repo {
					continue
				}
				rec := httptest.NewRecorder()
				e.h.ServeHTTP(rec, r)
				var one []json.RawMessage
				if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				all = append(all, one...)
			}
			_ = json.NewEncoder(w).Encode(all)
			return
		}
		for _, e := range entries {
			if strings.HasPrefix(path, "/"+e.repo+"/") || strings.HasPrefix(path, "/repos/"+e.repo+"/") {
				if strings.Contains(path, "/v"+e.rel.version+"/") || strings.HasSuffix(path, "/tags/v"+e.rel.version) {
					e.h.ServeHTTP(w, r)
					return
				}
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(front.Close)
	return front.URL
}

const oldBinary = "old-binary\n"

// installed is an install.sh-style install in a temp dir.
type installed struct {
	dir, exe, receipt string
	rec               Receipt
}

func newInstall(t *testing.T, ver, channel string) installed {
	t.Helper()
	dir := t.TempDir()
	in := installed{dir: dir, exe: filepath.Join(dir, "agi"), receipt: filepath.Join(dir, ReceiptName)}
	in.rec = Receipt{
		Schema: 1, Method: "install.sh", Channel: channel, Version: ver, Repo: StableRepo,
		Asset: assetName(ver, runtime.GOOS, runtime.GOARCH), SHA256: strings.Repeat("ab", 32),
		Signature: "cosign", InstalledAt: "2026-01-01T00:00:00Z",
	}
	if err := os.WriteFile(in.exe, []byte(oldBinary), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(in.receipt, in.rec.marshal(), 0o644); err != nil {
		t.Fatal(err)
	}
	return in
}

func (i installed) options(url string) Options {
	env := paths.New(map[string]string{"HOME": filepath.Join(i.dir, "home")}, paths.Posix(), nil)
	return WithChecksumVerifier(Options{Executable: i.exe, Current: i.rec.Version, BaseURL: url, Env: &env}, fakeVerify)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// snapshot maps every file under dir to its mode and content. It leaves out the folders of the home
// in dir and the lock of the restore point, which stay after an update that changed nothing.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	lock := filepath.Join("home", ".local", "state", "agent-config", "restore", "lock")
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if first, _, _ := strings.Cut(filepath.ToSlash(rel), "/"); first == "home" && (d.IsDir() || rel == lock) {
			return nil
		}
		if d.IsDir() {
			out[rel+"/"] = ""
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[rel] = info.Mode().String() + " " + string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameSnapshot(t *testing.T, before, after map[string]string) {
	t.Helper()
	if len(before) != len(after) {
		t.Fatalf("directory changed:\nbefore %v\nafter  %v", before, after)
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("%s changed:\nbefore %q\nafter  %q", k, v, after[k])
		}
	}
}
