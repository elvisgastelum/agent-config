package planningguard

import "testing"

func TestAllowListCheck(t *testing.T) {
	l := NewAllowList("git", "ls", "cd", "[")
	for name, tc := range map[string]struct {
		words []string
		want  Verdict
	}{
		"listed":           {[]string{"git", "status"}, Verdict{}},
		"upper case":       {[]string{"GIT.exe", "status"}, Verdict{}},
		"not listed":       {[]string{"Python3", "-c", "x"}, Verdict{KindNotListed, "python3"}},
		"wrapper":          {[]string{"env", "git"}, Verdict{KindNotListed, "env"}},
		"assignment":       {[]string{"FOO=1", "ls"}, Verdict{Kind: KindAssignment}},
		"append":           {[]string{"PATH+=x", "ls"}, Verdict{Kind: KindAssignment}},
		"standalone":       {[]string{"a=b"}, Verdict{Kind: KindAssignment}},
		"unknown":          {[]string{unknownValue, "x"}, Verdict{Kind: KindUnknown}},
		"unknown suffix":   {[]string{"g" + unknownValue}, Verdict{Kind: KindUnknown}},
		"path":             {[]string{"./x.sh"}, Verdict{Kind: KindPath}},
		"absolute path":    {[]string{"/usr/bin/git", "status"}, Verdict{Kind: KindPath}},
		"backslash path":   {[]string{`dir\x`}, Verdict{Kind: KindPath}},
		"reserved skipped": {[]string{"then", "{", "ls"}, Verdict{}},
		"reserved then":    {[]string{"do", "python3"}, Verdict{KindNotListed, "python3"}},
		"loop head":        {[]string{"for", "x", "in", "a"}, Verdict{}},
		"no words":         {nil, Verdict{}},
		"subshell glued":   {[]string{"(python3", "-c", "x"}, Verdict{KindNotListed, "python3"}},
		"subshell lone":    {[]string{"(", "python3"}, Verdict{KindNotListed, "python3"}},
		"subshell listed":  {[]string{"(cd", "x"}, Verdict{}},
		"dot":              {[]string{".", "x.sh"}, Verdict{KindNotListed, "."}},
		"bracket":          {[]string{"[", "-d", "x", "]"}, Verdict{}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := l.Check(tc.words); got != tc.want {
				t.Errorf("Check(%q) = %+v, want %+v", tc.words, got, tc.want)
			}
		})
	}
}
