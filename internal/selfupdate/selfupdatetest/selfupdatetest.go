// Package selfupdatetest builds fake releases and installs so tests in other
// packages can drive selfupdate against tools/releaseserver. Tests only.
package selfupdatetest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/selfupdate"
	"github.com/elvisgastelum/agent-config/internal/verify"
	"github.com/elvisgastelum/agent-config/internal/version"
	"github.com/elvisgastelum/agent-config/tools/releaseserver"
)

// OldBinary is the content of an installed executable before an update.
const OldBinary = "old-binary\n"

func skipWindows(t testing.TB) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("executes a shell-script binary")
	}
}

func assetName(version string) string {
	return "agent-config_" + version + "_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
}

// WriteRelease writes a GoReleaser-like dist dir for version, signed (fake)
// as selfupdate.Repo's release workflow; pre marks it a pre-release, which
// changes nothing in the files written. An empty script means a shell script
// printing version. It returns the dir.
func WriteRelease(t testing.TB, version, script string, pre bool) string {
	t.Helper()
	skipWindows(t)
	dir := t.TempDir()
	if script == "" {
		script = "#!/bin/sh\necho " + version + "\n"
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte(script)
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
	sum := sha256.Sum256(archive)
	name := assetName(version)
	checksums := []byte(hex.EncodeToString(sum[:]) + "  " + name + "\n")
	files := map[string][]byte{
		name:                  archive,
		verify.ChecksumsAsset: checksums,
		verify.BundleAsset:    FakeBundle(signer(version), checksums),
	}
	for n, data := range files {
		if err := os.WriteFile(filepath.Join(dir, n), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// signer is the identity that signs a release of v: its own line's first signer.
func signer(v string) string {
	if line, _, ok := version.Classify(v); ok {
		return verify.IdentitiesFor(line)[0]
	}
	return verify.IdentityStable
}

// Serve serves the stable release dir and the pre release dir, both on
// selfupdate.Repo, behind one URL; "" means no such release. The listing holds
// both releases, and an asset comes from whichever dir has it. It returns the
// base URL.
func Serve(t testing.TB, stableDir, preDir string) string {
	t.Helper()
	var handlers []http.Handler
	if stableDir != "" {
		handlers = append(handlers, releaseserver.StartT(t, releaseserver.Options{Dir: stableDir, Repos: []string{selfupdate.Repo}, Stable: true}).Handler())
	}
	if preDir != "" {
		handlers = append(handlers, releaseserver.StartT(t, releaseserver.Options{Dir: preDir, Repos: []string{selfupdate.Repo}}).Handler())
	}
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/"+selfupdate.Repo+"/releases" {
			all := []json.RawMessage{}
			for _, h := range handlers {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, r)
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
		for _, h := range handlers {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			if rec.Code != http.StatusNotFound {
				for k, v := range rec.Header() {
					w.Header()[k] = v
				}
				w.WriteHeader(rec.Code)
				_, _ = w.Write(rec.Body.Bytes())
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(front.Close)
	return front.URL
}

// Install is an install.sh-style install in a temp dir.
type Install struct{ Dir, Exe, Receipt string }

// UseLine makes this process a build of line for the test. An install without a
// line in its receipt is on the main line, so its test names that line: the code
// of the gueyp branch builds the gueyp line.
func UseLine(t testing.TB, line string) {
	t.Helper()
	old := version.Line
	t.Cleanup(func() { version.Line = old })
	version.Line = line
}

// NewInstall writes an old executable and a receipt for version on channel.
func NewInstall(t testing.TB, version, channel string) Install {
	t.Helper()
	// Detect resolves symlinks in the executable path, so the install lives in
	// the resolved temp dir (on macOS /var/folders is a symlink to
	// /private/var/folders) and Exe matches what selfupdate reports.
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	in := Install{Dir: dir, Exe: filepath.Join(dir, "agi"), Receipt: filepath.Join(dir, selfupdate.ReceiptName)}
	rec := selfupdate.Receipt{
		Schema: 1, Method: "install.sh", Channel: channel, Version: version, Repo: selfupdate.StableRepo,
		Asset: assetName(version), SHA256: strings.Repeat("ab", 32),
		Signature: "cosign", InstalledAt: "2026-01-01T00:00:00Z",
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(in.Exe, []byte(OldBinary), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(in.Receipt, append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	return in
}

// Options are selfupdate options for this install against baseURL, with the
// test verifier.
func (i Install) Options(baseURL, current string) selfupdate.Options {
	env := paths.New(map[string]string{
		"HOME": filepath.Join(i.Dir, "home"),
		// The go command counts its runs in the home folder, and one that still runs when the test ends
		// stops the test from deleting it. Nothing can create a folder below a file, so go counts nothing.
		"TEST_TELEMETRY_DIR": filepath.Join(os.Args[0], "none"),
	}, paths.Posix(), nil)
	return WithTestVerifier(selfupdate.Options{Executable: i.Exe, Current: current, BaseURL: baseURL, Env: &env})
}

// FakeBundle is the stand-in Sigstore bundle WithTestVerifier accepts for
// identity and checksums.
func FakeBundle(identity string, checksums []byte) []byte {
	sum := sha256.Sum256(checksums)
	return []byte("fake-bundle " + identity + " " + hex.EncodeToString(sum[:]))
}

// WithTestVerifier returns o with Sigstore replaced by a check of FakeBundle.
// agi itself never uses it.
func WithTestVerifier(o selfupdate.Options) selfupdate.Options {
	return selfupdate.WithChecksumVerifier(o, fakeVerify)
}

// fakeVerify stands in for Sigstore: it accepts only the fake bundle made for
// one of these identities and these checksums.
func fakeVerify(checksums, bundle []byte, identities []string) (selfupdate.FileVerifier, error) {
	ok := false
	for _, identity := range identities {
		ok = ok || bytes.Equal(bundle, FakeBundle(identity, checksums))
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
