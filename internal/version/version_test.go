package version

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func mustParse(t *testing.T, s string) Semver {
	t.Helper()
	v, err := Parse(s)
	if err != nil {
		t.Fatalf("Parse(%q): %v", s, err)
	}
	return v
}

func checkChain(t *testing.T, chain []string) {
	t.Helper()
	for i := 0; i+1 < len(chain); i++ {
		lo, hi := chain[i], chain[i+1]
		t.Run(lo+"<"+hi, func(t *testing.T) {
			a, b := mustParse(t, lo), mustParse(t, hi)
			if got := Compare(a, b); got != -1 {
				t.Errorf("Compare(%s,%s) = %d, want -1", lo, hi, got)
			}
			if got := Compare(b, a); got != 1 {
				t.Errorf("Compare(%s,%s) = %d, want 1", hi, lo, got)
			}
		})
	}
}

func TestCompareChain(t *testing.T) {
	checkChain(t, []string{"0.26.3", "0.30.0-0", "0.30.0-alpha.1", "0.30.0-beta.1", "0.30.0"})
}

func TestCompareSpecChain(t *testing.T) {
	checkChain(t, []string{
		"1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta",
		"1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1", "1.0.0",
	})
}

func TestCompareEqual(t *testing.T) {
	tests := []struct{ a, b string }{
		{"1.2.3", "1.2.3"},
		{"1.2.3+a", "1.2.3+b"},
		{"1.2.3-rc.1+x", "1.2.3-rc.1"},
		{"v1.2.3", "1.2.3"},
	}
	for _, tt := range tests {
		t.Run(tt.a+"="+tt.b, func(t *testing.T) {
			if got := Compare(mustParse(t, tt.a), mustParse(t, tt.b)); got != 0 {
				t.Errorf("got %d, want 0", got)
			}
		})
	}
}

func TestParseValid(t *testing.T) {
	tests := []struct{ in, want string }{
		{"1.2.3", "1.2.3"},
		{"v1.2.3", "1.2.3"},
		{"1.2.3-alpha.1+build.5", "1.2.3-alpha.1+build.5"},
		{"0.30.0-0", "0.30.0-0"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := mustParse(t, tt.in).String(); got != tt.want {
				t.Errorf("String() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseInvalid(t *testing.T) {
	for _, in := range []string{"", "1", "1.2", "01.2.3", "1.2.3-", "1.2.3-01", "1.2.3-a..b", "x.y.z"} {
		t.Run(in, func(t *testing.T) {
			if _, err := Parse(in); err == nil {
				t.Errorf("Parse(%q) succeeded, want error", in)
			}
		})
	}
}

func TestIsTSEra(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"0.26.3", true},
		{"0.30.0-0", false},
		{"0.30.0-alpha.1", false},
		{"0.30.0", false},
		{"1.0.0", false},
		{"garbage", false},
		{"", false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := IsTSEra(tt.in); got != tt.want {
				t.Errorf("IsTSEra(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestIsNewer(t *testing.T) {
	tests := []struct {
		v, than string
		want    bool
	}{
		{"0.30.0", "0.26.3", true},
		{"0.26.3", "0.30.0", false},
		{"1.0.0", "1.0.0", false},
		{"1.0.0", "1.0.0-rc.1", true},
		{"1.0.0-rc.1", "1.0.0", false},
		{"v1.2.4", "1.2.3", true},
		{"bad", "1.0.0", false},
		{"1.0.0", "bad", false},
	}
	for _, tt := range tests {
		t.Run(tt.v+">"+tt.than, func(t *testing.T) {
			if got := IsNewer(tt.v, tt.than); got != tt.want {
				t.Errorf("IsNewer(%q,%q) = %v, want %v", tt.v, tt.than, got, tt.want)
			}
		})
	}
}

func TestDefaultVersionParses(t *testing.T) {
	if _, err := Parse(Version); err != nil {
		t.Fatalf("default Version %q does not parse: %v", Version, err)
	}
	if String() != Version {
		t.Errorf("String() = %q, want %q", String(), Version)
	}
}

func TestDefaultLineIsMain(t *testing.T) {
	if Line != LineMain {
		t.Fatalf("Line = %q, want %q", Line, LineMain)
	}
	if got := ReleaseLine(); got != LineMain {
		t.Fatalf("ReleaseLine() = %q, want %q", got, LineMain)
	}
}

// TestBuildReportsStampedLine builds a program as go build, make and
// goreleaser do and checks the release line it reports: main unless the build
// stamps gueyp, so no code of the main branch forces another line.
func TestBuildReportsStampedLine(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a binary")
	}
	bin := filepath.Join(t.TempDir(), "printline")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	for _, tc := range []struct{ stamp, want string }{
		{"", LineMain},
		{LineMain, LineMain},
		{"next", LineMain},
		{LineGueyp, LineGueyp},
	} {
		args := []string{"build", "-o", bin}
		if tc.stamp != "" {
			args = append(args, "-ldflags", "-X github.com/elvisgastelum/agent-config/internal/version.Line="+tc.stamp)
		}
		args = append(args, "./testdata/printline")
		if out, err := exec.Command("go", args...).CombinedOutput(); err != nil {
			t.Fatalf("go build (Line=%q): %v\n%s", tc.stamp, err, out)
		}
		out, err := exec.Command(bin).Output()
		if err != nil {
			t.Fatalf("printline (Line=%q): %v", tc.stamp, err)
		}
		if got := strings.TrimSpace(string(out)); got != tc.want {
			t.Errorf("stamped Line=%q: release line = %q, want %q", tc.stamp, got, tc.want)
		}
	}
}

func TestReleaseLine(t *testing.T) {
	saved := Line
	t.Cleanup(func() { Line = saved })
	for _, tc := range []struct{ in, want string }{
		{"main", "main"},
		{"gueyp", "gueyp"},
		{"", "main"},
		{"next", "main"},
		{"Main", "main"},
	} {
		Line = tc.in
		if got := ReleaseLine(); got != tc.want {
			t.Errorf("ReleaseLine() with Line=%q = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestIsLine(t *testing.T) {
	for s, want := range map[string]bool{"main": true, "gueyp": true, "": false, "next": false, "GUEYP": false} {
		if got := IsLine(s); got != want {
			t.Errorf("IsLine(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestStringUnaffectedByLine(t *testing.T) {
	saved := Line
	t.Cleanup(func() { Line = saved })
	Line = LineGueyp
	if got := String(); got != Version {
		t.Fatalf("String() = %q, want %q: the line must not change the version text", got, Version)
	}
}
