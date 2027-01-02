package serve

import (
	"bytes"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
)

// contentTypes is fixed so that the answers are the same on every computer.
var contentTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".svg":   "image/svg+xml",
	".epub":  "application/epub+zip",
	".json":  "application/json",
	".xhtml": "application/xhtml+xml",
	".woff2": "font/woff2",
}

// newHandler answers GET and HEAD requests for files, when they name this computer and port.
func newHandler(files fs.FS, port int) http.Handler {
	names := []string{"127.0.0.1", "localhost", "[::1]"}
	var hosts []string
	for _, name := range names {
		hosts = append(hosts, name+":"+strconv.Itoa(port))
	}
	if port == 80 {
		hosts = append(hosts, names...) // browsers leave out :80
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Cache-Control", "no-cache") // a newer agi serves other files at the same address
		header.Set("Cross-Origin-Resource-Policy", "same-origin")
		// A website whose name points to 127.0.0.1 (DNS rebinding) must not read the files.
		if !slices.ContainsFunc(hosts, func(host string) bool { return strings.EqualFold(host, r.Host) }) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			header.Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		serveFile(w, r, files)
	})
}

// serveFile answers with the file that the path of r names. A folder is never listed.
func serveFile(w http.ResponseWriter, r *http.Request, files fs.FS) {
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" || strings.HasSuffix(name, "/") {
		name += "index.html"
	}
	// A path that is not valid is refused, never cleaned or repaired.
	if !fs.ValidPath(name) {
		http.NotFound(w, r)
		return
	}
	info, err := fs.Stat(files, name)
	if err != nil {
		fail(w, r, err)
		return
	}
	if info.IsDir() && !strings.HasSuffix(r.URL.Path, "/") {
		if index, err := fs.Stat(files, name+"/index.html"); err == nil && index.Mode().IsRegular() {
			to := url.URL{Path: path.Base(name) + "/", RawQuery: r.URL.RawQuery}
			w.Header().Set("Location", to.String())
			w.WriteHeader(http.StatusFound)
			return
		}
	}
	if !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(files, name)
	if err != nil {
		fail(w, r, err)
		return
	}
	// With the type set, ServeContent never asks the mime package, which reads the registry on Windows.
	kind, ok := contentTypes[strings.ToLower(path.Ext(name))]
	if !ok {
		kind = http.DetectContentType(data)
	}
	w.Header().Set("Content-Type", kind)
	http.ServeContent(w, r, "", info.ModTime(), bytes.NewReader(data))
}

// fail answers for a file that cannot be read, without the error: it can name paths of this computer.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrInvalid) {
		http.NotFound(w, r)
		return
	}
	http.Error(w, "cannot read the file", http.StatusInternalServerError)
}
