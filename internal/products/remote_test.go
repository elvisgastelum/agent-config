package products

import "testing"

func TestRemoteKey(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://gitlab.com/gueyp/yoomi/prds", "gitlab.com/gueyp/yoomi/prds"},
		{"https://gitlab.com/gueyp/yoomi/prds.git", "gitlab.com/gueyp/yoomi/prds"},
		{"https://gitlab.com/gueyp/yoomi/prds/", "gitlab.com/gueyp/yoomi/prds"},
		{"https://GitLab.com/gueyp/yoomi/prds", "gitlab.com/gueyp/yoomi/prds"},
		{"https://oauth2:tok@gitlab.com/gueyp/yoomi/prds.git", "gitlab.com/gueyp/yoomi/prds"},
		{"https://gitlab.com:443/gueyp/yoomi/prds", "gitlab.com/gueyp/yoomi/prds"},
		{"git@gitlab.com:gueyp/yoomi/prds.git", "gitlab.com/gueyp/yoomi/prds"},
		{"gitlab.com:gueyp/yoomi/prds", "gitlab.com/gueyp/yoomi/prds"},
		{"ssh://git@gitlab.com/gueyp/yoomi/prds.git", "gitlab.com/gueyp/yoomi/prds"},
		{"ssh://git@gitlab.com:2222/gueyp/yoomi/prds", "gitlab.com/gueyp/yoomi/prds"},
		// Path case is kept: a different case is a different path.
		{"https://gitlab.com/Gueyp/yoomi/prds", "gitlab.com/Gueyp/yoomi/prds"},
		// Not a remote URL this guard compares.
		{"http://gitlab.com/gueyp/yoomi/prds", ""},
		{"git://gitlab.com/gueyp/yoomi/prds", ""},
		{"file:///srv/prds.git", ""},
		{"/srv/prds.git", ""},
		{"../prds", ""},
		{"", ""},
		{"https://gitlab.com", ""},
		{"https://gitlab.com/", ""},
		{"https://gitlab.com/.git", ""},
		{"https://gitlab.com/a//b", ""},
		{"https://gitlab.com/a/../b", ""},
		{"https://gitlab.com/a/./b", ""},
		{"https:///a/b", ""},
		{"git@gitlab.com:", ""},
		{" https://gitlab.com/a/b", ""},
		{"https://gitlab.com/a/b?x=1", ""},
		{"https://gitlab.com/a/b#x", ""},
		{"https://gitlab.com/a b", ""},
	}
	for _, c := range cases {
		got, ok := RemoteKey(c.in)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("RemoteKey(%q) = %q, %v; want %q", c.in, got, ok, c.want)
		}
	}
}

func TestSameRemote(t *testing.T) {
	if !SameRemote("https://gitlab.com/gueyp/yoomi/prds", "git@gitlab.com:gueyp/yoomi/prds.git") {
		t.Error("https and scp forms of one path must match")
	}
	if SameRemote("https://gitlab.com/gueyp/yoomi/prds", "git@gitlab.com:gueyp/yoomi/other.git") {
		t.Error("different paths must not match")
	}
	if SameRemote("https://gitlab.com/gueyp/yoomi/prds", "git@github.com:gueyp/yoomi/prds.git") {
		t.Error("different hosts must not match")
	}
	if SameRemote("/srv/prds", "/srv/prds") {
		t.Error("values RemoteKey refuses never match, not even themselves")
	}
}

func TestValidatePRDRemote(t *testing.T) {
	const hint = "; use https://host/path, ssh://user@host/path or user@host:path"
	cases := []struct{ in, want string }{
		{"https://gitlab.com/gueyp/yoomi/prds", ""},
		{"git@gitlab.com:gueyp/yoomi/prds.git", ""},
		{"ssh://git@gitlab.com/gueyp/yoomi/prds", ""},
		{"", `--prd-remote "" is not a git remote URL` + hint},
		{"http://gitlab.com/a/b", `--prd-remote "http://gitlab.com/a/b" is not a git remote URL` + hint},
		{"/srv/prds.git", `--prd-remote "/srv/prds.git" is not a git remote URL` + hint},
		{"https://user:pw@gitlab.com/a/b", `--prd-remote "https://user:pw@gitlab.com/a/b" must not carry credentials`},
		{"https://user@gitlab.com/a/b", `--prd-remote "https://user@gitlab.com/a/b" must not carry credentials`},
		{"ssh://user:pw@gitlab.com/a/b", `--prd-remote "ssh://user:pw@gitlab.com/a/b" must not carry credentials`},
		{"oauth2:tok@gitlab.com:a/b", `--prd-remote "oauth2:tok@gitlab.com:a/b" must not carry credentials`},
		{"ssh://git@gitlab.com:22/a/b", ""},
	}
	for _, c := range cases {
		err := ValidatePRDRemote("--prd-remote", c.in)
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("ValidatePRDRemote(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestLoadPRDRemote(t *testing.T) {
	p := writeDoc(t, `{"version":1,"products":[{"id":"yoomi","prd_path":"ABS","prd_remote":"https://gitlab.com/gueyp/yoomi/prds"},{"id":"old","prd_path":"ABS"}]}`)
	f, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if f.Products[0].PRDRemote != "https://gitlab.com/gueyp/yoomi/prds" || f.Products[1].PRDRemote != "" {
		t.Fatalf("unexpected %+v", f.Products)
	}

	for name, c := range map[string]struct{ doc, want string }{
		"invalid": {`{"version":1,"products":[{"id":"a","prd_path":"ABS","prd_remote":"/srv/x"}]}`,
			`products[0].prd_remote "/srv/x" is not a git remote URL; use https://host/path, ssh://user@host/path or user@host:path`},
		"empty": {`{"version":1,"products":[{"id":"a","prd_path":"ABS","prd_remote":""}]}`,
			`products[0].prd_remote "" is not a git remote URL; use https://host/path, ssh://user@host/path or user@host:path`},
		"type": {`{"version":1,"products":[{"id":"a","prd_path":"ABS","prd_remote":5}]}`,
			`products[0].prd_remote must be a string`},
	} {
		t.Run(name, func(t *testing.T) {
			p := writeDoc(t, c.doc)
			_, err := Load(p)
			if err == nil || err.Error() != p+": "+c.want {
				t.Fatalf("got %v\nwant %q", err, p+": "+c.want)
			}
		})
	}
}

func TestSavePRDRemoteKeyOrder(t *testing.T) {
	d, _ := absDir(t)
	b, err := Product{ID: "yoomi", PRDPath: d, PRDRemote: "git@gitlab.com:gueyp/yoomi/prds.git", URLTemplate: "https://d/{slug}"}.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"yoomi","prd_path":` + quote(d) + `,"prd_remote":"git@gitlab.com:gueyp/yoomi/prds.git","url_template":"https://d/{slug}"}`
	if string(b) != want {
		t.Fatalf("got  %s\nwant %s", b, want)
	}
}

func quote(s string) string {
	b, _ := marshalNoEscape(s)
	return string(b)
}

func TestRemoteKeyWindowsDrive(t *testing.T) {
	if k, ok := RemoteKey("C:/srv/prds"); ok {
		t.Fatalf("a drive path must have no key, got %q", k)
	}
}
