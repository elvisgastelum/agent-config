package publiccheck

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/elvisgastelum/agent-config/internal/paths"
)

// Planted values are built by concatenation so this file stays clean when the
// tree scan reads it.
var (
	plantedHost = "pve-1.tail" + "net-x." + "ts" + ".net"
	plantedHome = "/Users/" + "alice" + "/src"
)

func TestScanPlantedTailnetHost(t *testing.T) {
	fsys := fstest.MapFS{
		"docs/a.md": {Data: []byte("ok\nsee https://" + plantedHost + "/x\n")},
	}
	got, err := Scan(fsys, []string{"docs/a.md", "gone.md"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []Finding{{File: "docs/a.md", Line: 2, Kind: "tailnet host", Match: plantedHost}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if s := got[0].String(); s != "docs/a.md:2: tailnet host: "+plantedHost {
		t.Fatalf("String() = %q", s)
	}
}

func TestScanTailnetHostForms(t *testing.T) {
	upper := strings.ToUpper(plantedHost)
	for _, line := range []string{upper, "end " + plantedHost, plantedHost + ":8443/x"} {
		got := ScanFile("f", []byte(line+"\n"), nil)
		if len(got) != 1 || got[0].Kind != "tailnet host" || !strings.EqualFold(got[0].Match, plantedHost) {
			t.Errorf("%q: got %v", line, got)
		}
	}
}

func TestScanCleanTree(t *testing.T) {
	fsys := fstest.MapFS{
		"a.md":  {Data: []byte("docs.example.ts.net\n/home/u/x\n/Users/me\nC:\\Users\\Jane\n/home/.local\n")},
		"dir/b": {Data: []byte("example.ts.net\n")},
	}
	got, err := Scan(fsys, []string{"a.md", "dir", "dir/b"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("unexpected findings: %v", got)
	}
}

func TestScanHomePaths(t *testing.T) {
	cases := []struct{ name, line, match string }{
		{"mac", plantedHome, "/Users/" + "alice"},
		{"linux", "/home/" + "alice" + "/x", "/home/" + "alice"},
		{"windows", "C:\\Users\\" + "alice", "C:\\Users\\" + "alice"},
		{"windows escaped", "C:\\\\Users\\\\" + "alice", "C:\\\\Users\\\\" + "alice"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ScanFile("f.txt", []byte("x\n"+c.line+"\n"), nil)
			want := []Finding{{File: "f.txt", Line: 2, Kind: "home path", Match: c.match}}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %v, want %v", got, want)
			}
		})
	}
}

func TestScanExtraHosts(t *testing.T) {
	host := "intra." + "corp-x." + "test"
	cases := []struct {
		name  string
		line  string
		hosts []string
		want  int
	}{
		{"listed host", "clone https://" + host + "/r", []string{host}, 1},
		{"case-insensitive", "HTTPS://" + "INTRA." + "corp-x." + "test", []string{host}, 1},
		{"prefix lookalike", "data" + host, []string{host}, 0},
		{"suffix lookalike", host + ".evil", []string{host}, 0},
		{"hyphen lookalike", host + "-2", []string{host}, 0},
		{"public host dropped", "https://github.com/o/r", []string{"github.com"}, 0},
		{"placeholder dropped", "git.example.org", []string{"git.example.org"}, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ScanFile("f.txt", []byte(c.line), c.hosts)
			if len(got) != c.want {
				t.Fatalf("got %v, want %d findings", got, c.want)
			}
			if c.want == 1 && (got[0].Kind != "products.json host" || got[0].Match != host || got[0].Line != 1) {
				t.Fatalf("bad finding %v", got[0])
			}
		})
	}
}

func TestURLHosts(t *testing.T) {
	doc := `{
  "products": [{
    "url_template": "https://a.example.ts.net/{slug}",
    "remote": "https://user@git.example.org/x.git",
    "ssh": "ssh://git@h.example.net:22/r",
    "scp": "git@scp.example.net:org/r.git",
    "plain": "just text", "path": "/srv/data/x", "n": 3
  }]
}`
	got, err := URLHosts([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a.example.ts.net", "git.example.org", "h.example.net", "scp.example.net"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if _, err := URLHosts([]byte("{")); err == nil {
		t.Fatal("expected JSON error")
	}
}

func TestScanSkipsBinary(t *testing.T) {
	data := append([]byte{0}, []byte(plantedHost+" "+plantedHome)...)
	if got := ScanFile("img.bin", data, nil); len(got) != 0 {
		t.Fatalf("binary scanned: %v", got)
	}
}

// TestTrackedTreeIsPublic fails when any tracked file leaks a tailnet host, a
// host from the local products.json, or an absolute home path.
func TestTrackedTreeIsPublic(t *testing.T) {
	root, names, err := TrackedFiles(".")
	if err != nil {
		if paths.FromOS().Var("CI") != "" {
			t.Fatalf("tracked files: %v", err)
		}
		t.Skipf("not a git checkout: %v", err)
	}
	hosts, err := LocalProductsHosts()
	if err != nil {
		t.Fatalf("local products hosts: %v", err)
	}
	findings, err := Scan(os.DirFS(root), names, hosts)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		t.Errorf("%s", f)
	}
	if len(findings) > 0 {
		t.Errorf("use example.ts.net for hosts and placeholder names (u, me, user, jane) for home paths")
	}
}
