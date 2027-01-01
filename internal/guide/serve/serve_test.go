package serve

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

const png = "\x89PNG\r\n\x1a\n0000"

var site = fstest.MapFS{
	"index.html":      {Data: []byte("<p>home</p>")},
	"sub/index.html":  {Data: []byte("<p>sub</p>")},
	"bare/hidden.txt": {Data: []byte("hidden")},
	"a.css":           {Data: []byte("p{}")},
	"a.js":            {Data: []byte("let a")},
	"a.svg":           {Data: []byte("<svg/>")},
	"a.epub":          {Data: []byte("book")},
	"a.json":          {Data: []byte("{}")},
	"a.xhtml":         {Data: []byte("<html/>")},
	"a.woff2":         {Data: []byte("font")},
	"upper.CSS":       {Data: []byte("p{}")},
	"picture.unknown": {Data: []byte(png)},
}

// output collects what Run writes, and lets a test wait for a part of it.
type output struct {
	mu      sync.Mutex
	text    bytes.Buffer
	written chan struct{}
}

func newOutput() *output { return &output{written: make(chan struct{}, 1)} }

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	n, err := o.text.Write(p)
	select {
	case o.written <- struct{}{}:
	default:
	}
	return n, err
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.String()
}

func (o *output) wait(t *testing.T, pattern string) string {
	t.Helper()
	expression := regexp.MustCompile(pattern)
	timeout := time.After(10 * time.Second)
	for {
		if found := expression.FindString(o.String()); found != "" {
			return found
		}
		select {
		case <-o.written:
		case <-timeout:
			t.Fatalf("no %q in the output %q", pattern, o.String())
		}
	}
}

type running struct {
	out     *output
	address string // http://127.0.0.1:<port>/
	host    string // 127.0.0.1:<port>
	stop    func()
}

// start runs a server with o and stops it at the end of the test.
func start(t *testing.T, o Options) running {
	t.Helper()
	out := newOutput()
	o.Out = out
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, o) }()
	stop := sync.OnceFunc(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Run = %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("Run did not return after cancel")
		}
	})
	t.Cleanup(stop)
	address := out.wait(t, `http://127\.0\.0\.1:\d+/`)
	host := strings.TrimSuffix(strings.TrimPrefix(address, "http://"), "/")
	return running{out: out, address: address, host: host, stop: stop}
}

// raw sends request as it is and gives the answer with its body.
func raw(t *testing.T, host, request string) (*http.Response, string) {
	t.Helper()
	connection, err := net.Dial("tcp4", host)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = connection.Close() }()
	if err := connection.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(connection, request); err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(connection), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response, string(body)
}

func ask(files fs.FS, method, target string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, nil)
	request.Host = "127.0.0.1:1234"
	recorder := httptest.NewRecorder()
	newHandler(files, 1234).ServeHTTP(recorder, request)
	return recorder
}

func TestContentTypes(t *testing.T) {
	tests := []struct{ path, want string }{
		{"/index.html", "text/html; charset=utf-8"},
		{"/a.css", "text/css; charset=utf-8"},
		{"/a.js", "text/javascript; charset=utf-8"},
		{"/a.svg", "image/svg+xml"},
		{"/a.epub", "application/epub+zip"},
		{"/a.json", "application/json"},
		{"/a.xhtml", "application/xhtml+xml"},
		{"/a.woff2", "font/woff2"},
		{"/upper.CSS", "text/css; charset=utf-8"},
		{"/picture.unknown", "image/png"},
	}
	check := func() {
		t.Helper()
		for _, test := range tests {
			get := ask(site, http.MethodGet, test.path)
			head := ask(site, http.MethodHead, test.path)
			for _, answer := range []*httptest.ResponseRecorder{get, head} {
				if got := answer.Header().Get("Content-Type"); answer.Code != http.StatusOK || got != test.want {
					t.Errorf("%s: %d %q, want 200 %q", test.path, answer.Code, got, test.want)
				}
			}
			if head.Body.Len() != 0 || head.Header().Get("Content-Length") != strconv.Itoa(get.Body.Len()) {
				t.Errorf("HEAD %s: body %q, headers %v", test.path, head.Body, head.Header())
			}
		}
	}
	check()
	if err := mime.AddExtensionType(".js", "text/plain"); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestFolders(t *testing.T) {
	tests := []struct {
		target   string
		code     int
		body     string
		location string
	}{
		{"/", http.StatusOK, "<p>home</p>", ""},
		{"/sub/", http.StatusOK, "<p>sub</p>", ""},
		{"/sub", http.StatusFound, "", "sub/"},
		{"/sub?a=1&b=2", http.StatusFound, "", "sub/?a=1&b=2"},
		{"/bare", http.StatusNotFound, "", ""},
		{"/bare/", http.StatusNotFound, "", ""},
		{"/missing", http.StatusNotFound, "", ""},
	}
	for _, test := range tests {
		answer := ask(site, http.MethodGet, test.target)
		header := answer.Header()
		if answer.Code != test.code || header.Get("Location") != test.location {
			t.Errorf("%s: %d to %q, want %d to %q", test.target, answer.Code, header.Get("Location"),
				test.code, test.location)
		}
		if test.body != "" && answer.Body.String() != test.body {
			t.Errorf("%s: body %q", test.target, answer.Body)
		}
		if strings.Contains(answer.Body.String(), "hidden") {
			t.Errorf("%s: the answer lists the folder: %q", test.target, answer.Body)
		}
		if header.Get("X-Content-Type-Options") != "nosniff" ||
			header.Get("Cross-Origin-Resource-Policy") != "same-origin" {
			t.Errorf("%s: headers %v", test.target, header)
		}
		if test.code == http.StatusOK && header.Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: Cache-Control %q", test.target, header.Get("Cache-Control"))
		}
	}
}

func TestMethods(t *testing.T) {
	server := start(t, Options{Files: site})
	methods := []string{"POST", "PUT", "DELETE", "OPTIONS", "TRACE"}
	requests := []string{"OPTIONS *"}
	for _, method := range methods {
		requests = append(requests, method+" /")
	}
	for _, request := range requests {
		response, _ := raw(t, server.host, request+" HTTP/1.1\r\nHost: "+server.host+"\r\nConnection: close\r\n\r\n")
		if response.StatusCode != http.StatusMethodNotAllowed || response.Header.Get("Allow") != "GET, HEAD" {
			t.Errorf("%s: %d, Allow %q", request, response.StatusCode, response.Header.Get("Allow"))
		}
	}
}

func TestHosts(t *testing.T) {
	server := start(t, Options{Files: site})
	_, port, err := net.SplitHostPort(server.host)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		host string
		code int
	}{
		{"127.0.0.1:" + port, http.StatusOK},
		{"localhost:" + port, http.StatusOK},
		{"[::1]:" + port, http.StatusOK},
		{"LOCALHOST:" + port, http.StatusOK},
		{"evil.example:" + port, http.StatusForbidden},
		{"127.0.0.1", http.StatusForbidden},
		{"127.0.0.1:1", http.StatusForbidden},
		{"localhost.:" + port, http.StatusForbidden},
		{"127.0.0.1.evil.example:" + port, http.StatusForbidden},
		{"0.0.0.0:" + port, http.StatusForbidden},
	}
	for _, test := range tests {
		response, _ := raw(t, server.host, "GET / HTTP/1.1\r\nHost: "+test.host+"\r\nConnection: close\r\n\r\n")
		if response.StatusCode != test.code {
			t.Errorf("Host %q: %d, want %d", test.host, response.StatusCode, test.code)
		}
	}
	if response, _ := raw(t, server.host, "GET / HTTP/1.0\r\n\r\n"); response.StatusCode != http.StatusForbidden {
		t.Errorf("no Host: %d, want 403", response.StatusCode)
	}
}

func TestHostOnPort80(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "localhost", "[::1]", "127.0.0.1:80"} {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.Host = host
		recorder := httptest.NewRecorder()
		newHandler(site, 80).ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Errorf("Host %q: %d, want 200", host, recorder.Code)
		}
	}
}

func TestPathsStayInside(t *testing.T) {
	root := t.TempDir()
	public := filepath.Join(root, "public")
	secret := filepath.Join(root, "secret.txt")
	if err := os.MkdirAll(filepath.Join(public, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secret, []byte("the secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	server := start(t, Options{Files: os.DirFS(public)})
	targets := []string{
		"/../secret.txt",
		"/%2e%2e/secret.txt",
		"/..%2fsecret.txt",
		"/..%5csecret.txt",
		"//secret.txt",
		"/sub/../../secret.txt",
		"/" + strings.ReplaceAll(filepath.ToSlash(secret), " ", "%20"),
	}
	for _, target := range targets {
		response, body := raw(t, server.host, "GET "+target+" HTTP/1.1\r\nHost: "+server.host+
			"\r\nConnection: close\r\n\r\n")
		if response.StatusCode < 400 || strings.Contains(body, "the secret") {
			t.Errorf("%s: %d %q", target, response.StatusCode, body)
		}
	}
}

// looseFS has a file for every name, also for one that is not valid.
type looseFS struct{}

func (looseFS) Open(string) (fs.File, error) {
	return fstest.MapFS{"file": {Data: []byte("the secret")}}.Open("file")
}

// os.DirFS checks names itself, so only a file system that does not shows that the server checks them too.
func TestInvalidNamesNeverReachTheFiles(t *testing.T) {
	if answer := ask(looseFS{}, http.MethodGet, "/file"); answer.Code != http.StatusOK {
		t.Fatalf("/file: %d, want 200", answer.Code)
	}
	for _, target := range []string{"/../secret.txt", "/%2e%2e/secret.txt", "//secret.txt", "/sub/../secret.txt"} {
		if answer := ask(looseFS{}, http.MethodGet, target); answer.Code != http.StatusNotFound {
			t.Errorf("%s: %d %q, want 404", target, answer.Code, answer.Body)
		}
	}
}

type brokenFS struct{}

func (brokenFS) Open(string) (fs.File, error) { return nil, errors.New("private detail") }

func TestReadErrorStaysPrivate(t *testing.T) {
	answer := ask(brokenFS{}, http.MethodGet, "/")
	if answer.Code != http.StatusInternalServerError || strings.Contains(answer.Body.String(), "private detail") {
		t.Errorf("%d %q, want 500 without the error", answer.Code, answer.Body)
	}
}

// occupy holds a free port until the test ends.
func occupy(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listener.Addr().(*net.TCPAddr).Port
}

func TestPortsThatFail(t *testing.T) {
	for _, port := range []int{occupy(t), -1, 70000} {
		var out bytes.Buffer
		err := Run(context.Background(), Options{Files: site, Port: port, Out: &out, Terminal: true,
			Open: func(string) error { t.Error("the browser opened"); return nil }})
		if err == nil || !strings.Contains(err.Error(), "port "+strconv.Itoa(port)) {
			t.Errorf("port %d: Run = %v, want an error that names it", port, err)
		}
		if out.Len() != 0 {
			t.Errorf("port %d: output %q", port, out.String())
		}
	}
}

func TestListen(t *testing.T) {
	taken := occupy(t)
	listener, err := listen(0, taken)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	address := listener.Addr().(*net.TCPAddr)
	if address.Port == taken || !address.IP.IsLoopback() {
		t.Errorf("listening on %v, want another port of 127.0.0.1", address)
	}
	// Another process can take a port that was just freed, so a try may fail: one good try is enough.
	for range 5 {
		free := freePort(t)
		if boundPort(0, free) == free && boundPort(free, 0) == free {
			return
		}
	}
	t.Error("no try used the free port")
}

// freePort returns a port that was free a moment ago.
func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	return port
}

// boundPort is the port that listen gives for port and wanted, or 0 when it fails.
func boundPort(port, wanted int) int {
	listener, err := listen(port, wanted)
	if err != nil {
		return 0
	}
	defer func() { _ = listener.Close() }()
	return listener.Addr().(*net.TCPAddr).Port
}

func TestGreeting(t *testing.T) {
	tests := []struct {
		asked, port int
		path, want  string
	}{
		{0, DefaultPort, "", "Serving on http://127.0.0.1:4747/\nPress Ctrl+C to stop.\n"},
		{0, 5000, "", "note: port 4747 is not free, using 5000\n" +
			"Serving on http://127.0.0.1:5000/\nPress Ctrl+C to stop.\n"},
		{5000, 5000, "", "Serving on http://127.0.0.1:5000/\nPress Ctrl+C to stop.\n"},
		{5000, 5000, "es-MX/", "Serving on http://127.0.0.1:5000/es-MX/\nPress Ctrl+C to stop.\n"},
	}
	for _, test := range tests {
		if got := greeting(test.asked, test.port, test.path); got != test.want {
			t.Errorf("greeting(%d, %d, %q) = %q, want %q", test.asked, test.port, test.path, got, test.want)
		}
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestOutputThatFails(t *testing.T) {
	failed := errors.New("closed")
	err := Run(context.Background(), Options{Files: site, Out: failingWriter{failed}})
	if !errors.Is(err, failed) {
		t.Errorf("Run = %v, want the write error", err)
	}
}

func TestCancelledBefore(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out bytes.Buffer
	err := Run(ctx, Options{Files: site, Out: &out, Terminal: true,
		Open: func(string) error { t.Error("the browser opened"); return nil }})
	if err != nil || out.Len() != 0 {
		t.Errorf("Run = %v with output %q, want neither", err, out.String())
	}
}

func TestNoTerminalNoBrowser(t *testing.T) {
	server := start(t, Options{Files: site, Open: func(string) error {
		t.Error("the browser opened")
		return nil
	}})
	server.stop()
}

func TestBrowserGetsTheAddressOnce(t *testing.T) {
	asked := make(chan string, 2)
	server := start(t, Options{Files: site, Path: "es-MX/", Terminal: true, Open: func(url string) error {
		asked <- url
		return nil
	}})
	select {
	case got := <-asked:
		if got != server.address+"es-MX/" {
			t.Errorf("Open(%q), want %q", got, server.address+"es-MX/")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Open was not called")
	}
	server.stop()
	if len(asked) != 0 {
		t.Error("Open was called twice")
	}
}

func TestBrowserThatFails(t *testing.T) {
	server := start(t, Options{Files: site, Terminal: true, Open: func(string) error {
		return errors.New("no browser")
	}})
	server.out.wait(t, `note: the browser did not open \(no browser\); open the address yourself\n`)
	response, _ := raw(t, server.host, "GET / HTTP/1.1\r\nHost: "+server.host+"\r\nConnection: close\r\n\r\n")
	if response.StatusCode != http.StatusOK {
		t.Errorf("GET / = %d, want 200", response.StatusCode)
	}
}

func TestBrowserThatBlocks(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	server := start(t, Options{Files: site, Terminal: true, Open: func(string) error {
		<-release
		return nil
	}})
	server.stop()
}

func TestCancelWithIdleConnection(t *testing.T) {
	server := start(t, Options{Files: site})
	idle, err := net.Dial("tcp4", server.host)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = idle.Close() }()
	// Connections are accepted in order: after this answer the idle one is accepted too.
	raw(t, server.host, "GET / HTTP/1.1\r\nHost: "+server.host+"\r\nConnection: close\r\n\r\n")
	server.stop()
	// This proves the Close after the Shutdown limit: the server ends the idle connection, not the deadline.
	if err := idle.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := idle.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("read on the idle connection = %v, want the server to have closed it", err)
	}
}
