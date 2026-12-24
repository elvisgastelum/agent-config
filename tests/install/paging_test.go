package install_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/elvisgastelum/agent-config/tools/releaseserver"
)

// pagedServer lists releases page by page and serves the downloads of one real
// release. pages records each listing request: its page parameter, with "+token"
// when it carried a token.
type pagedServer struct {
	url string

	mu    sync.Mutex
	pages []string
}

type pagedOptions struct {
	tags       []string // the listing, newest first
	dist       *dist    // the release that can be downloaded, if any
	ignorePage bool     // answer every request with the first page
	failPage   string   // answer 403 for this page
	junkPage   string   // answer 200 with a JSON object for this page
	rejectAuth bool     // answer 401 to a token
}

func servePaged(t *testing.T, o pagedOptions) *pagedServer {
	t.Helper()
	var downloads http.Handler = http.NotFoundHandler()
	if o.dist != nil {
		downloads = releaseserver.StartT(t, releaseserver.Options{Dir: o.dist.dir}).Handler()
	}
	s := &pagedServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isListing(r.URL.Path) {
			downloads.ServeHTTP(w, r)
			return
		}
		query := r.URL.Query()
		page, call := query.Get("page"), query.Get("page")
		auth := r.Header.Get("Authorization") != ""
		if auth {
			call += "+token"
		}
		s.mu.Lock()
		s.pages = append(s.pages, call)
		s.mu.Unlock()
		switch {
		case auth && o.rejectAuth:
			http.Error(w, "{}", http.StatusUnauthorized)
			return
		case o.failPage != "" && page == o.failPage:
			http.Error(w, "{}", http.StatusForbidden)
			return
		case o.junkPage != "" && page == o.junkPage:
			_, _ = w.Write([]byte(`{"message":"x"}`))
			return
		case o.ignorePage:
			query.Del("page")
		}
		_, _ = w.Write([]byte(listingOf(releaseserver.Page(query, o.tags)...)))
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	return s
}

func (s *pagedServer) assertPages(t *testing.T, want ...string) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Equal(s.pages, want) {
		t.Errorf("listing pages requested = %q, want %q", s.pages, want)
	}
}

// manyTags returns n tags of format, whose one verb is a counter from 1.
func manyTags(n int, format string) []string {
	tags := make([]string, n)
	for i := range tags {
		tags[i] = fmt.Sprintf(format, n-i)
	}
	return tags
}

// otherLineTags is n releases of the line that is not line, newer than any other
// tag of these tests.
func otherLineTags(line string, n int) []string {
	if line == "main" {
		return manyTags(n, "v0.90.0-gueyp.%d")
	}
	return manyTags(n, "v0.90.%d")
}

// TestInstallBehindOtherLine installs the release of a line that is behind more
// than 100 newer releases of the other line.
func TestInstallBehindOtherLine(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"main", "gueyp"} {
		for _, tc := range []struct {
			version string
			args    []string
		}{
			{"0.30.1", nil},
			{"0.31.0-dev.1", []string{"--channel", "development"}},
			{"0.31.0-exp.1", []string{"--channel", "experimental"}},
		} {
			version := lineVersion(line, tc.version)
			t.Run(line+" "+version, func(t *testing.T) {
				t.Parallel()
				d := buildDist(t, version)
				s := servePaged(t, pagedOptions{dist: &d, tags: append(otherLineTags(line, 130), "v"+version)})
				r := newRigLine(t, s.url, line)
				r.assertOK(r.run(tc.args...))
				if got := r.receipt().Version; got != version {
					t.Errorf("installed %q, want %q", got, version)
				}
				s.assertPages(t, "1", "2")
			})
		}
	}
}

func TestListingPages(t *testing.T) {
	t.Parallel()
	pre := []string{"--channel", "development"}
	for _, line := range []string{"main", "gueyp"} {
		tag := func(v string) string { return "v" + lineVersion(line, v) }
		other := func(n int) []string { return otherLineTags(line, n) }
		cases := []struct {
			name  string
			o     pagedOptions
			args  []string
			want  string // main-line form of the picked version, or ""
			fails string // text of the error when want is ""
			pages []string
		}{
			{"release on a full first page", pagedOptions{tags: slices.Concat([]string{tag("0.31.0")}, other(150))},
				nil, "0.31.0", "", []string{"1"}},
			{"release last on the first page", pagedOptions{tags: slices.Concat(other(99), []string{tag("0.31.0")}, other(50))},
				nil, "0.31.0", "", []string{"1"}},
			{"listing shorter than a page", pagedOptions{tags: slices.Concat(other(20), []string{tag("0.31.0")})},
				pre, "0.31.0", "", []string{"1"}},
			{"listing of exactly one page", pagedOptions{tags: other(100)},
				nil, "", "release", []string{"1", "2"}},
			{"first page holds only a stable", pagedOptions{tags: slices.Concat([]string{tag("0.31.0")}, other(120), []string{tag("0.32.0-dev.1")})},
				pre, "0.32.0-dev.1", "", []string{"1", "2"}},
			{"picks among every page read", pagedOptions{tags: slices.Concat([]string{tag("0.33.0")}, other(120), []string{tag("0.32.0-dev.1")})},
				pre, "0.33.0", "", []string{"1", "2"}},
			{"other pre-release channel does not end the search", pagedOptions{tags: slices.Concat([]string{tag("0.34.0-exp.1")}, other(120), []string{tag("0.32.0-dev.1")})},
				pre, "0.32.0-dev.1", "", []string{"1", "2"}},
			{"TypeScript releases do not end the search", pagedOptions{tags: slices.Concat(manyTags(110, "v0.26.%d"), []string{tag("0.30.0")})},
				nil, "0.30.0", "", []string{"1", "2"}},
			{"unusable tags count towards a page", pagedOptions{tags: slices.Concat(manyTags(110, "nightly-%d"), []string{tag("0.30.0")})},
				nil, "0.30.0", "", []string{"1", "2"}},
			{"server that ignores page stops at ten", pagedOptions{tags: other(100), ignorePage: true},
				nil, "", "release", []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10"}},
			{"failed later page", pagedOptions{tags: slices.Concat([]string{tag("0.31.0")}, other(120)), failPage: "2"},
				pre, "", "could not list the releases of " + repoStable, []string{"1", "2"}},
			{"later page that is not a list", pagedOptions{tags: slices.Concat([]string{tag("0.31.0")}, other(120)), junkPage: "2"},
				pre, "", "could not list the releases of " + repoStable, []string{"1", "2"}},
		}
		for _, tc := range cases {
			t.Run(line+" "+tc.name, func(t *testing.T) {
				t.Parallel()
				s := servePaged(t, tc.o)
				r := newRigLine(t, s.url, line)
				res := r.run(append([]string{"--dry-run", "--json"}, tc.args...)...)
				if tc.want == "" {
					r.assertFailed(res, tc.fails)
				} else {
					r.assertOK(res)
					if got, want := parseJSON(t, res.stdout)["version"], lineVersion(line, tc.want); got != want {
						t.Errorf("picked %v, want %s", got, want)
					}
				}
				s.assertPages(t, tc.pages...)
			})
		}
	}
}

// TestTokenOnEveryPage sends the token with each page until GitHub rejects it.
func TestTokenOnEveryPage(t *testing.T) {
	t.Parallel()
	tags := append(otherLineTags(defaultLine, 130), "v"+tv("0.30.0"))
	for _, tc := range []struct {
		name   string
		reject bool
		pages  []string
	}{
		{"accepted", false, []string{"1+token", "2+token"}},
		{"rejected", true, []string{"1+token", "1", "2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := servePaged(t, pagedOptions{tags: tags, rejectAuth: tc.reject})
			r := newRig(t, s.url)
			r.noBase = true
			r.addCurlProxy(s.url)
			res := r.runEnv([]string{"GH_TOKEN=ghp_testtoken123"}, "--dry-run")
			r.assertOK(res)
			assertNoToken(t, res, "ghp_testtoken123")
			if n := strings.Count(res.stderr, "GitHub rejected"); n != len(tc.pages)-2 {
				t.Errorf("%d rejected-token warnings:\n%s", n, res.stderr)
			}
			s.assertPages(t, tc.pages...)
		})
	}
}

// TestWgetPages reads two pages with wget, and fails on a failed second one.
func TestWgetPages(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("wget"); err != nil {
		t.Skip("wget not found on PATH")
	}
	tags := append(otherLineTags(defaultLine, 130), "v"+tv("0.30.0"))
	for _, failPage := range []string{"", "2"} {
		s := servePaged(t, pagedOptions{tags: tags, failPage: failPage})
		r := newRig(t, s.url)
		r.noCurl = true
		if res := r.run("--dry-run"); failPage == "" {
			r.assertOK(res)
		} else {
			r.assertFailed(res, "could not list the releases of "+repoStable)
		}
		s.assertPages(t, "1", "2")
	}
}
