package releaseserver_test

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/tools/releaseserver"
)

const (
	version  = "0.30.0-0.snapshot+abc1234"
	tag      = "v" + version
	repoMain = "elvisgastelum/agent-config"
	// repoArchived is the archived pre-cutover repository; the default no
	// longer serves it.
	repoArchived = "elvisgastelum/agent-config-binary"
)

var secret = []byte("TOP-SECRET-DO-NOT-SERVE")

// fakeBytes returns deterministic, distinct content for a file name.
func fakeBytes(name string, size int) []byte {
	out := make([]byte, 0, size+sha256.Size)
	seed := sha256.Sum256([]byte(name))
	for len(out) < size {
		out = append(out, seed[:]...)
		seed = sha256.Sum256(seed[:])
	}
	return out[:size]
}

func archiveNames() []string {
	var names []string
	for _, goos := range []string{"linux", "darwin"} {
		for _, arch := range []string{"amd64", "arm64"} {
			names = append(names, fmt.Sprintf("agent-config_%s_%s_%s.tar.gz", version, goos, arch))
		}
	}
	for _, arch := range []string{"amd64", "arm64"} {
		names = append(names, fmt.Sprintf("agent-config_%s_windows_%s.zip", version, arch))
	}
	return names
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// writeArchives writes the six archives for a version and returns their names.
func writeArchives(t *testing.T, dir, ver string) []string {
	t.Helper()
	var names []string
	for _, n := range archiveNames() {
		n = strings.ReplaceAll(n, version, ver)
		writeFile(t, filepath.Join(dir, n), fakeBytes(n, 3000+len(n)))
		names = append(names, n)
	}
	return names
}

type fakeDist struct {
	dir    string
	assets map[string][]byte // the 8 real assets
}

func newDist(t *testing.T) fakeDist {
	t.Helper()
	dir := t.TempDir()
	d := fakeDist{dir: dir, assets: map[string][]byte{}}
	var sums strings.Builder
	for _, n := range archiveNames() {
		data := fakeBytes(n, 2048+len(n)*7)
		writeFile(t, filepath.Join(dir, n), data)
		d.assets[n] = data
		sum := sha256.Sum256(data)
		fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(sum[:]), n)
	}
	d.assets["checksums.txt"] = []byte(sums.String())
	d.assets["checksums.txt.sigstore.json"] = fakeBytes("sig", 1500)
	for n, data := range d.assets {
		writeFile(t, filepath.Join(dir, n), data)
	}

	writeFile(t, filepath.Join(dir, "secret.txt"), secret)
	if err := os.MkdirAll(filepath.Join(dir, "agi_linux_amd64"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "agi_linux_amd64", "agi"), []byte("binary-decoy"))
	if err := os.Symlink("secret.txt", filepath.Join(dir, "link.tar.gz")); err != nil {
		t.Logf("symlink unsupported, skipping symlink decoy: %v", err)
	}
	return d
}

func assetNames(d fakeDist) []string {
	names := make([]string, 0, len(d.assets))
	for n := range d.assets {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

func get(t *testing.T, url string) (*http.Response, []byte) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", url, err)
	}
	return resp, body
}

func downloadPath(repo, tg, asset string) string {
	return "/" + repo + "/releases/download/" + tg + "/" + asset
}

func TestDefaultReposIsAgentConfigOnly(t *testing.T) {
	if want := []string{repoMain}; !slices.Equal(releaseserver.DefaultRepos, want) {
		t.Fatalf("DefaultRepos = %v, want %v", releaseserver.DefaultRepos, want)
	}
	d := newDist(t)
	s := releaseserver.StartT(t, releaseserver.Options{Dir: d.dir})
	for _, p := range []string{
		downloadPath(repoArchived, tag, "checksums.txt"),
		"/repos/" + repoArchived + "/releases",
	} {
		if resp, _ := get(t, s.URL+p); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d, want 404 by default", p, resp.StatusCode)
		}
	}
}

func TestServesAssetsFromDefaultRepo(t *testing.T) {
	d := newDist(t)
	s := releaseserver.StartT(t, releaseserver.Options{Dir: d.dir})

	repo := repoMain
	for _, name := range []string{archiveNames()[0], "checksums.txt"} {
		resp, body := get(t, s.URL+downloadPath(repo, tag, name))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s %s: status %d", repo, name, resp.StatusCode)
		}
		if !bytes.Equal(body, d.assets[name]) {
			t.Errorf("%s %s: body differs from file", repo, name)
		}
		if ct := resp.Header.Get("Content-Type"); ct != "application/octet-stream" {
			t.Errorf("%s %s: Content-Type %q", repo, name, ct)
		}
		if cl := resp.Header.Get("Content-Length"); cl != strconv.Itoa(len(d.assets[name])) {
			t.Errorf("%s %s: Content-Length %q, want %d", repo, name, cl, len(d.assets[name]))
		}
	}

	// The archive hash matches its checksums.txt line.
	name := archiveNames()[0]
	_, sums := get(t, s.URL+downloadPath(repoMain, tag, "checksums.txt"))
	_, archive := get(t, s.URL+downloadPath(repoMain, tag, name))
	sum := sha256.Sum256(archive)
	want := hex.EncodeToString(sum[:]) + "  " + name
	if !slices.Contains(strings.Split(string(sums), "\n"), want) {
		t.Errorf("checksums.txt has no line %q", want)
	}
}

type apiRelease struct {
	TagName    string `json:"tag_name"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name               string `json:"name"`
		Size               int64  `json:"size"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

func checkRelease(t *testing.T, d fakeDist, r apiRelease, wantTag string, wantPre bool) {
	t.Helper()
	if r.TagName != wantTag {
		t.Errorf("tag_name %q, want %q", r.TagName, wantTag)
	}
	if r.Prerelease != wantPre {
		t.Errorf("prerelease %v, want %v", r.Prerelease, wantPre)
	}
	var got []string
	for _, a := range r.Assets {
		got = append(got, a.Name)
		data, ok := d.assets[a.Name]
		if !ok {
			continue
		}
		if a.Size != int64(len(data)) {
			t.Errorf("%s size %d, want %d", a.Name, a.Size, len(data))
		}
		resp, body := get(t, a.BrowserDownloadURL)
		if resp.StatusCode != http.StatusOK || !bytes.Equal(body, data) {
			t.Errorf("%s: browser_download_url %s gave %d / wrong bytes", a.Name, a.BrowserDownloadURL, resp.StatusCode)
		}
	}
	slices.Sort(got)
	if want := assetNames(d); !slices.Equal(got, want) {
		t.Errorf("assets %v, want %v", got, want)
	}
	if len(got) != 8 {
		t.Errorf("got %d assets, want 8", len(got))
	}
}

func TestAPI(t *testing.T) {
	d := newDist(t)
	s := releaseserver.StartT(t, releaseserver.Options{Dir: d.dir})

	repo := repoMain
	resp, body := get(t, s.URL+"/repos/"+repo+"/releases")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list %s: %d", repo, resp.StatusCode)
	}
	var list []apiRelease
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatalf("list %s: %v", repo, err)
	}
	if len(list) != 1 {
		t.Fatalf("list %s: %d releases, want 1", repo, len(list))
	}
	checkRelease(t, d, list[0], tag, true)

	resp, body = get(t, s.URL+"/repos/"+repo+"/releases/tags/"+tag)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tags %s: %d", repo, resp.StatusCode)
	}
	var one apiRelease
	if err := json.Unmarshal(body, &one); err != nil {
		t.Fatal(err)
	}
	checkRelease(t, d, one, tag, true)

	if resp, _ := get(t, s.URL+"/repos/"+repo+"/releases/latest"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("latest %s: %d, want 404 for a pre-release", repo, resp.StatusCode)
	}
	if resp, _ := get(t, s.URL+"/"+repo+"/releases/latest/download/checksums.txt"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("latest/download %s: %d, want 404 for a pre-release", repo, resp.StatusCode)
	}
}

func TestStableServesLatest(t *testing.T) {
	d := newDist(t)
	s := releaseserver.StartT(t, releaseserver.Options{Dir: d.dir, Stable: true})

	resp, body := get(t, s.URL+"/repos/"+repoMain+"/releases/latest")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("latest: %d", resp.StatusCode)
	}
	var r apiRelease
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatal(err)
	}
	checkRelease(t, d, r, tag, false)

	name := archiveNames()[2]
	resp, body = get(t, s.URL+"/"+repoMain+"/releases/latest/download/"+name)
	if resp.StatusCode != http.StatusOK || !bytes.Equal(body, d.assets[name]) {
		t.Errorf("latest/download: %d, bytes equal %v", resp.StatusCode, bytes.Equal(body, d.assets[name]))
	}
}

func TestTagOverride(t *testing.T) {
	d := newDist(t)
	s := releaseserver.StartT(t, releaseserver.Options{Dir: d.dir, Tag: "v9.9.9"})

	_, body := get(t, s.URL+"/repos/"+repoMain+"/releases")
	var list []apiRelease
	if err := json.Unmarshal(body, &list); err != nil || len(list) != 1 {
		t.Fatalf("list: %v (%d)", err, len(list))
	}
	checkRelease(t, d, list[0], "v9.9.9", true)

	if resp, body := get(t, s.URL+downloadPath(repoMain, "v9.9.9", "checksums.txt")); resp.StatusCode != http.StatusOK || !bytes.Equal(body, d.assets["checksums.txt"]) {
		t.Errorf("override tag download: %d", resp.StatusCode)
	}
	if resp, _ := get(t, s.URL+downloadPath(repoMain, tag, "checksums.txt")); resp.StatusCode != http.StatusNotFound {
		t.Errorf("old tag download: %d, want 404", resp.StatusCode)
	}
}

func TestNotFound(t *testing.T) {
	d := newDist(t)
	s := releaseserver.StartT(t, releaseserver.Options{Dir: d.dir})

	paths := []string{
		downloadPath(repoMain, tag, "nope.tar.gz"),
		downloadPath(repoMain, tag, "secret.txt"),
		downloadPath(repoMain, tag, "link.tar.gz"),
		downloadPath(repoMain, tag, "agi_linux_amd64/agi"),
		downloadPath(repoMain, tag, "agi_linux_amd64"),
		downloadPath(repoMain, "v0.0.1", "checksums.txt"),
		downloadPath("other/repo", tag, "checksums.txt"),
		"/repos/other/repo/releases",
		"/repos/" + repoMain + "/releases/tags/v0.0.1",
		"/",
	}
	for _, p := range paths {
		resp, body := get(t, s.URL+p)
		if resp.StatusCode == http.StatusOK {
			t.Errorf("GET %s: 200, want not found", p)
		}
		if bytes.Contains(body, secret) {
			t.Errorf("GET %s leaked the secret", p)
		}
	}

	resp, err := http.Post(s.URL+downloadPath(repoMain, tag, "checksums.txt"), "text/plain", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Errorf("POST download: 200, want not 200")
	}
}

// rawGet sends a request line verbatim and returns the response status,
// Location header and body.
func rawGet(t *testing.T, addr, target string) (int, string, []byte) {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", target, addr)
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("read response for %s: %v", target, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("Location"), body
}

func TestPathTraversal(t *testing.T) {
	d := newDist(t)
	s := releaseserver.StartT(t, releaseserver.Options{Dir: d.dir})
	addr := s.Addr().String()
	base := "/" + repoMain + "/releases/download/" + tag + "/"

	targets := []string{
		base + "..%2f..%2fsecret.txt",
		base + "..%2F..%2Fsecret.txt",
		base + "../../../secret.txt",
		base + "%2e%2e%2f%2e%2e%2fsecret.txt",
		base + "%2e%2e/%2e%2e/secret.txt",
		base + "..%5c..%5csecret.txt",
		base + "....//secret.txt",
		base + "..%2fsecret.txt",
		base + "%2e%2e%2fsecret.txt",
		base + "../secret.txt",
	}
	for _, target := range targets {
		status, loc, body := rawGet(t, addr, target)
		if status == http.StatusOK {
			t.Errorf("%s: 200", target)
		}
		if bytes.Contains(body, secret) {
			t.Errorf("%s leaked the secret", target)
		}
		if status >= 300 && status < 400 && loc != "" {
			// A redirect to a cleaned path is fine if following it serves nothing secret.
			fstatus, _, fbody := rawGet(t, addr, loc)
			if fstatus == http.StatusOK || bytes.Contains(fbody, secret) {
				t.Errorf("%s: redirect to %s served %d", target, loc, fstatus)
			}
		}
	}
}

func TestEncodedSlashClient(t *testing.T) {
	d := newDist(t)
	s := releaseserver.StartT(t, releaseserver.Options{Dir: d.dir})

	for _, p := range []string{
		base(tag) + "agi_linux_amd64%2Fagi",
		base(tag) + "..%2F..%2Fsecret.txt",
		base(tag) + "%2E%2E%2Fsecret.txt",
	} {
		resp, body := get(t, s.URL+p)
		if resp.StatusCode == http.StatusOK || bytes.Contains(body, []byte("decoy")) || bytes.Contains(body, secret) {
			t.Errorf("GET %s: %d", p, resp.StatusCode)
		}
	}
}

func base(tg string) string { return "/" + repoMain + "/releases/download/" + tg + "/" }

func TestLoopbackOnly(t *testing.T) {
	d := newDist(t)

	s := releaseserver.StartT(t, releaseserver.Options{Dir: d.dir})
	tcp, ok := s.Addr().(*net.TCPAddr)
	if !ok || !tcp.IP.IsLoopback() {
		t.Errorf("addr %v is not loopback", s.Addr())
	}
	if !strings.HasPrefix(s.URL, "http://127.0.0.1:") {
		t.Errorf("URL %q", s.URL)
	}

	for _, addr := range []string{"0.0.0.0:0", ":0", "localhost:0", "192.168.1.1:0", "[::]:0", "noport"} {
		if srv, err := releaseserver.Start(releaseserver.Options{Dir: d.dir, Addr: addr}); err == nil {
			_ = srv.Close()
			t.Errorf("Start with Addr %q succeeded, want error", addr)
		}
	}

	srv, err := releaseserver.Start(releaseserver.Options{Dir: d.dir, Addr: "[::1]:0"})
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	defer srv.Close()
	if resp, _ := get(t, srv.URL+downloadPath(repoMain, tag, "checksums.txt")); resp.StatusCode != http.StatusOK {
		t.Errorf("IPv6 download: %d", resp.StatusCode)
	}
}

func TestLoadErrors(t *testing.T) {
	t.Run("missing dir", func(t *testing.T) {
		if _, err := releaseserver.Start(releaseserver.Options{Dir: filepath.Join(t.TempDir(), "nope")}); err == nil {
			t.Error("want error")
		}
	})
	t.Run("empty Dir option", func(t *testing.T) {
		if _, err := releaseserver.Start(releaseserver.Options{}); err == nil {
			t.Error("want error")
		}
	})
	t.Run("no archives", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "checksums.txt"), []byte("x"))
		writeFile(t, filepath.Join(dir, "notes.txt"), []byte("x"))
		if _, err := releaseserver.Start(releaseserver.Options{Dir: dir}); err == nil {
			t.Error("want error")
		}
	})
	t.Run("no checksums", func(t *testing.T) {
		dir := t.TempDir()
		writeArchives(t, dir, version)
		if _, err := releaseserver.Start(releaseserver.Options{Dir: dir}); err == nil {
			t.Error("want error")
		}
	})
	t.Run("two versions", func(t *testing.T) {
		dir := t.TempDir()
		writeArchives(t, dir, version)
		writeArchives(t, dir, "0.31.0")
		writeFile(t, filepath.Join(dir, "checksums.txt"), []byte("x"))
		if _, err := releaseserver.Start(releaseserver.Options{Dir: dir}); err == nil {
			t.Error("want error")
		}
	})
	t.Run("tag with slash", func(t *testing.T) {
		d := newDist(t)
		if _, err := releaseserver.Start(releaseserver.Options{Dir: d.dir, Tag: "a/b"}); err == nil {
			t.Error("want error")
		}
	})
}

func TestRepos(t *testing.T) {
	d := newDist(t)

	if srv, err := releaseserver.Start(releaseserver.Options{Dir: d.dir, Repos: []string{"noslash"}}); err == nil {
		_ = srv.Close()
		t.Error("invalid repo accepted")
	}

	if srv, err := releaseserver.Start(releaseserver.Options{Dir: d.dir, Repos: []string{"me/x", "me/x"}}); err == nil {
		_ = srv.Close()
		t.Error("duplicate repo accepted")
	}

	s := releaseserver.StartT(t, releaseserver.Options{Dir: d.dir, Repos: []string{"me/x"}})
	if resp, body := get(t, s.URL+downloadPath("me/x", tag, "checksums.txt")); resp.StatusCode != http.StatusOK || !bytes.Equal(body, d.assets["checksums.txt"]) {
		t.Errorf("me/x download: %d", resp.StatusCode)
	}
	for _, repo := range []string{repoMain, repoArchived} {
		if resp, _ := get(t, s.URL+downloadPath(repo, tag, "checksums.txt")); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s served with custom Repos: %d", repo, resp.StatusCode)
		}
	}
}

func TestClose(t *testing.T) {
	d := newDist(t)
	s, err := releaseserver.Start(releaseserver.Options{Dir: d.dir})
	if err != nil {
		t.Fatal(err)
	}
	url := s.URL + downloadPath(repoMain, tag, "checksums.txt")
	if resp, _ := get(t, url); resp.StatusCode != http.StatusOK {
		t.Fatalf("before Close: %d", resp.StatusCode)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	if resp, err := client.Get(url); err == nil {
		resp.Body.Close()
		t.Errorf("request after Close succeeded: %d", resp.StatusCode)
	}
}

func TestAssetSwappedForSymlink(t *testing.T) {
	d := newDist(t)
	s := releaseserver.StartT(t, releaseserver.Options{Dir: d.dir})
	p := filepath.Join(d.dir, "checksums.txt")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("secret.txt", p); err != nil {
		t.Skipf("symlink: %v", err)
	}
	resp, body := get(t, s.URL+downloadPath(repoMain, tag, "checksums.txt"))
	if resp.StatusCode == http.StatusOK || bytes.Contains(body, secret) {
		t.Errorf("symlinked asset served: %d", resp.StatusCode)
	}
}

func TestRecordsRequests(t *testing.T) {
	d := newDist(t)
	srv := releaseserver.StartT(t, releaseserver.Options{Dir: d.dir})
	get := func(path, auth string) int {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if got := get("/repos/"+repoMain+"/releases", "Bearer abc"); got != http.StatusOK {
		t.Errorf("listing with auth = %d, want 200", got)
	}
	if got := get("/nowhere", ""); got != http.StatusNotFound {
		t.Errorf("unknown path = %d, want 404", got)
	}
	want := []releaseserver.Request{
		{Path: "/repos/" + repoMain + "/releases", Authorization: "Bearer abc"},
		{Path: "/nowhere"},
	}
	got := srv.Requests()
	if !slices.Equal(got, want) {
		t.Errorf("Requests() = %+v, want %+v", got, want)
	}
	got[0].Path = "changed"
	if srv.Requests()[0].Path == "changed" {
		t.Error("Requests() returned the internal slice")
	}
}

func TestRejectAuth(t *testing.T) {
	d := newDist(t)
	srv := releaseserver.StartT(t, releaseserver.Options{Dir: d.dir, RejectAuth: true})
	status := func(auth string) int {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, srv.URL+"/repos/"+repoMain+"/releases", nil)
		if err != nil {
			t.Fatal(err)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if got := status("Bearer abc"); got != http.StatusUnauthorized {
		t.Errorf("with Authorization = %d, want 401", got)
	}
	if got := status(""); got != http.StatusOK {
		t.Errorf("without Authorization = %d, want 200", got)
	}
	if n := len(srv.Requests()); n != 2 {
		t.Errorf("recorded %d requests, want 2", n)
	}
}

// multiDist writes a dist dir for one version: six archives and checksums.txt.
func multiDist(t *testing.T, ver string) string {
	t.Helper()
	dir := t.TempDir()
	names := writeArchives(t, dir, ver)
	writeFile(t, filepath.Join(dir, "checksums.txt"), []byte("sums for "+ver+" ("+names[0]+")\n"))
	return dir
}

func TestMultipleReleases(t *testing.T) {
	stable := multiDist(t, "0.30.0")
	dev := multiDist(t, "0.30.0-dev.1")
	older := multiDist(t, "0.29.0")
	s := releaseserver.StartT(t, releaseserver.Options{
		Dir: dev, Dirs: []string{stable, older}, Repos: []string{repoMain},
	})
	if got := len(s.Releases); got != 3 || s.Release.Tag != "v0.30.0-dev.1" {
		t.Fatalf("releases = %d, Release.Tag = %q", got, s.Release.Tag)
	}

	_, body := get(t, s.URL+"/repos/"+repoMain+"/releases")
	var list []apiRelease
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	var tags []string
	for _, r := range list {
		tags = append(tags, r.TagName)
	}
	if want := []string{"v0.30.0-dev.1", "v0.30.0", "v0.29.0"}; !slices.Equal(tags, want) {
		t.Fatalf("listed tags = %v, want %v", tags, want)
	}

	// Each tag serves its own bytes, through download and tags routes.
	for _, tg := range []string{"v0.30.0-dev.1", "v0.30.0", "v0.29.0"} {
		resp, body := get(t, s.URL+downloadPath(repoMain, tg, "checksums.txt"))
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "sums for "+strings.TrimPrefix(tg, "v")+" ") {
			t.Errorf("%s checksums: %d %q", tg, resp.StatusCode, body)
		}
		resp, body = get(t, s.URL+"/repos/"+repoMain+"/releases/tags/"+tg)
		var r apiRelease
		if resp.StatusCode != http.StatusOK || json.Unmarshal(body, &r) != nil || r.TagName != tg {
			t.Errorf("tags/%s: %d %s", tg, resp.StatusCode, body)
		}
	}
	if resp, _ := get(t, s.URL+downloadPath(repoMain, "v0.28.0", "checksums.txt")); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown tag download: %d, want 404", resp.StatusCode)
	}
	if resp, _ := get(t, s.URL+"/repos/"+repoMain+"/releases/tags/v0.28.0"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown tag: %d, want 404", resp.StatusCode)
	}

	// latest is the first non-pre-release in order: v0.30.0, not the dev one before it.
	_, body = get(t, s.URL+"/repos/"+repoMain+"/releases/latest")
	var latest apiRelease
	if err := json.Unmarshal(body, &latest); err != nil || latest.TagName != "v0.30.0" {
		t.Fatalf("latest = %q (%v)", latest.TagName, err)
	}
	resp, body := get(t, s.URL+"/"+repoMain+"/releases/latest/download/checksums.txt")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "sums for 0.30.0 ") {
		t.Errorf("latest/download: %d %q", resp.StatusCode, body)
	}
}

func TestMultipleReleasesNoStableLatest(t *testing.T) {
	s := releaseserver.StartT(t, releaseserver.Options{
		Dir: multiDist(t, "0.30.0-dev.2"), Dirs: []string{multiDist(t, "0.30.0-dev.1")}, Repos: []string{repoMain},
	})
	if resp, _ := get(t, s.URL+"/repos/"+repoMain+"/releases/latest"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("latest: %d, want 404", resp.StatusCode)
	}
	if resp, _ := get(t, s.URL+"/"+repoMain+"/releases/latest/download/checksums.txt"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("latest/download: %d, want 404", resp.StatusCode)
	}
}

func TestMultipleReleasesStableApplies(t *testing.T) {
	s := releaseserver.StartT(t, releaseserver.Options{
		Dir: multiDist(t, "0.30.0-dev.2"), Dirs: []string{multiDist(t, "0.30.0-dev.1")}, Repos: []string{repoMain}, Stable: true,
	})
	for _, r := range s.Releases {
		if r.Prerelease {
			t.Errorf("%s is a pre-release with Stable", r.Tag)
		}
	}
	_, body := get(t, s.URL+"/repos/"+repoMain+"/releases/latest")
	var latest apiRelease
	if err := json.Unmarshal(body, &latest); err != nil || latest.TagName != "v0.30.0-dev.2" {
		t.Fatalf("latest = %q (%v)", latest.TagName, err)
	}
}

func TestMultipleReleasesErrors(t *testing.T) {
	a, b := multiDist(t, "0.30.0"), multiDist(t, "0.29.0")
	if _, err := releaseserver.Start(releaseserver.Options{Dir: a, Dirs: []string{b}, Tag: "v1"}); err == nil || !strings.Contains(err.Error(), "Tag") {
		t.Errorf("Tag with Dirs: %v", err)
	}
	if _, err := releaseserver.Start(releaseserver.Options{Dir: a, Dirs: []string{multiDist(t, "0.30.0")}}); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Errorf("duplicate tag: %v", err)
	}
	if _, err := releaseserver.Start(releaseserver.Options{Dir: a, Dirs: []string{t.TempDir()}}); err == nil {
		t.Error("empty extra dir: want an error")
	}
}

func TestPage(t *testing.T) {
	list := make([]int, 250)
	for i := range list {
		list[i] = i
	}
	for _, tc := range []struct {
		query    string
		first, n int
	}{
		{"", 0, 30},
		{"page=2", 30, 30},
		{"per_page=100", 0, 100},
		{"per_page=100&page=3", 200, 50},
		{"per_page=100&page=4", 0, 0},
		{"per_page=125&page=2", 100, 100},
		{"per_page=x&page=0", 0, 30},
		{"page=9223372036854775807", 0, 0},
	} {
		query, err := url.ParseQuery(tc.query)
		if err != nil {
			t.Fatal(err)
		}
		got := releaseserver.Page(query, list)
		if len(got) != tc.n || (tc.n > 0 && got[0] != tc.first) {
			t.Errorf("Page(%q) = %v, want %d from %d", tc.query, got, tc.n, tc.first)
		}
	}
	if got := releaseserver.Page(url.Values{}, []int(nil)); got == nil {
		t.Error("Page of nothing is nil, which encodes as null")
	}
}
