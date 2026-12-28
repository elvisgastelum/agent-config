package version

import (
	"runtime/debug"
	"testing"
)

func TestCheckMinimum(t *testing.T) {
	for _, v := range []string{"0.36.0", "0.36.0-dev.1", "0.36.0-exp.1", "0.36.0-gueyp.1", "0.36.0-gueyp.exp.2"} {
		if err := CheckMinimum(v); err != nil {
			t.Errorf("CheckMinimum(%q) = %v", v, err)
		}
	}
	for _, v := range []string{"", "0.36", "v0.36.0", "0.36.0-rc.1", "0.36.0+x", "latest"} {
		if err := CheckMinimum(v); err == nil {
			t.Errorf("CheckMinimum(%q) = nil", v)
		}
	}
}

func TestMeetsMinimum(t *testing.T) {
	for _, tc := range []struct {
		running, min string
		met, known   bool
	}{
		{"0.36.0", "0.36.0", true, true},
		{"0.37.0", "0.36.0", true, true},
		{"0.35.0", "0.36.0", false, true},
		{"0.36.0-exp.3", "0.36.0-exp.2", true, true},
		{"0.36.0-exp.1", "0.36.0", false, true},
		{"0.36.0", "0.36.0-exp.1", true, true},
		{"0.36.0-gueyp.1", "0.36.0-gueyp.exp.2", true, true},
		{"0.36.0-gueyp.exp.1", "0.36.0", true, true},
		{"0.36.0", "0.36.0-gueyp.exp.2", true, true},
		{"0.36.0-exp.1", "0.36.0-gueyp.exp.2", false, true},
		{"0.36.0-exp.1", "0.36.0", false, true},
		{"0.36.0-gueyp.exp.1", "0.36.0-exp.2", true, true},
		{"0.35.0-gueyp.exp.9", "0.36.0", false, true},
		{"0.36.0+branch.g0a1b0a1b0a1b", "0.36.0", true, true},
		{"0.36.0+3.g0a1b0a1b0a1b", "0.36.0", true, true},
		{"0.35.0+3.g0a1b0a1b0a1b", "0.36.0", false, true},
		{"0.30.0-dev", "0.29.0", false, false},
		{"0.30.0-0.snapshot+abc", "0.29.0", false, false},
		{"0.36.0", "v0.36.0", false, false},
	} {
		met, known := MeetsMinimum(tc.running, tc.min)
		if met != tc.met || known != tc.known {
			t.Errorf("MeetsMinimum(%q, %q) = %v, %v; want %v, %v", tc.running, tc.min, met, known, tc.met, tc.known)
		}
	}
}

func TestRunning(t *testing.T) {
	info := func(path, v string) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Path: path, Version: v}}
	}
	for _, tc := range []struct {
		v    string
		info *debug.BuildInfo
		want string
	}{
		{"0.36.0", info(modulePath, "v0.37.0"), "0.36.0"},
		{"0.36.0+3.g0a1b", info(modulePath, "v0.37.0"), "0.36.0+3.g0a1b"},
		{"0.30.0-dev", info(modulePath, "v0.37.0"), "0.37.0"},
		{"0.30.0-dev", info(modulePath, "(devel)"), "0.30.0-dev"},
		{"0.30.0-dev", info(modulePath, "v0.37.1-0.20261228000000-0a1b0a1b0a1b"), "0.30.0-dev"},
		{"0.30.0-dev", info("example.com/other", "v0.37.0"), "0.30.0-dev"},
		{"0.30.0-dev", nil, "0.30.0-dev"},
	} {
		if got := running(tc.v, tc.info); got != tc.want {
			t.Errorf("running(%q, %+v) = %q, want %q", tc.v, tc.info, got, tc.want)
		}
	}
}
