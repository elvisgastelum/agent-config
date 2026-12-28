package products

import (
	"strings"
	"testing"
)

func TestValidateFolderID(t *testing.T) {
	for _, v := range []string{"yoomi", "a", "con-1", "com10", "console"} {
		if err := ValidateFolderID("id", v); err != nil {
			t.Errorf("%q: %v", v, err)
		}
	}
	for _, v := range []string{"", ".", "..", "../x", "a/b", `a\b`, "Yoomi", "a.", "-a", "con", "nul", "aux", "prn", "com1", "lpt9"} {
		if err := ValidateFolderID("id", v); err == nil {
			t.Errorf("%q was accepted", v)
		}
	}
}

func TestValidateHost(t *testing.T) {
	for _, v := range []string{"github.com", "gitlab.example.com", "10.0.0.2", "homelab", "x-1.io"} {
		if err := ValidateHost(v); err != nil {
			t.Errorf("%q: %v", v, err)
		}
	}
	for _, v := range []string{
		"", "c", "GitHub.com", "github.com:443", "https://github.com", "git@github.com", "a..b", ".a", "a.",
		"-a", "a-", "a b", "a/b", "*.example.com", "a\n", "exämple.com", strings.Repeat("a", 64), strings.Repeat("a.", 130) + "a",
	} {
		if err := ValidateHost(v); err == nil {
			t.Errorf("%q was accepted", v)
		}
	}
}

func TestValidatePlanRemote(t *testing.T) {
	for _, v := range []string{
		"https://github.com/team/plans", "https://git.example.com:8443/team/plans.git", "git@github.com:team/plans.git",
		"ssh://git@git.example.com:2222/team/plans.git", "homelab:plans", "https://GitHub.com/team/plans",
	} {
		if err := ValidatePlanRemote(v); err != nil {
			t.Errorf("%q: %v", v, err)
		}
	}
	for _, v := range []string{
		"", "file:///srv/plans", "/srv/plans", "../plans", "C:/plans", "http://github.com/a/b", "git://github.com/a/b",
		"ext::sh -c x", "ext::sh", "https://github.com", "https://github.com/a/../b", "-oProxyCommand=x:a/b",
		"ssh://-oProxyCommand=x/a/b", "-oProxyCommand=x@github.com:a/b", "ssh://-ox@github.com/a/b",
		"https://github.com/a/\u202eb", "https://github.com/a/\u009b31mb", "https://github.com/a/\u200bb",
		"https://github.com/" + strings.Repeat("a", 1024),
	} {
		if err := ValidatePlanRemote(v); err == nil {
			t.Errorf("%q was accepted", v)
		}
	}
	for _, v := range []string{
		"https://s3cret@github.com/a/b", "https://u:s3cret@github.com/a/b", "ssh://git:s3cret@github.com/a/b",
		"oauth2:s3cret@github.com:a/b", "http://s3cret@github.com/a/b",
	} {
		if err := ValidatePlanRemote(v); err == nil || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("%q: %v", v, err)
		}
	}
}
