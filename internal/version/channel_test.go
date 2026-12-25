package version

import "testing"

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		v, line, channel string
		ok               bool
	}{
		{"1.2.3", LineMain, ChannelStable, true},
		{"1.2.3-dev.4", LineMain, ChannelDevelopment, true},
		{"1.2.3-exp.4", LineMain, ChannelExperimental, true},
		{"1.2.3-gueyp.4", LineGueyp, ChannelStable, true},
		{"1.2.3-gueyp.dev.4", LineGueyp, ChannelDevelopment, true},
		{"1.2.3-gueyp.exp.4", LineGueyp, ChannelExperimental, true},
		{"0.30.0-dev", "", "", false},
		{"0.30.0-0.snapshot+abc", "", "", false},
		{"1.2.3-rc.1", "", "", false},
		{"1.2.3-dev.x", "", "", false},
		{"1.2.3-gueyp", "", "", false},
		{"1.2.3-gueyp.dev", "", "", false},
		{"1.2.3-gueyp.gueyp.1", "", "", false},
		{"1.2.3-gueyp.1.2", "", "", false},
		{"1.2.3-GUEYP.1", "", "", false},
		{"1.2.3-4", "", "", false},
		{"1.2.3+abc", "", "", false},
		{"v1.2.3", "", "", false},
		{"nope", "", "", false},
	} {
		line, ch, ok := Classify(c.v)
		if line != c.line || ch != c.channel || ok != c.ok {
			t.Errorf("Classify(%q) = %q, %q, %v", c.v, line, ch, ok)
		}
	}
}

func TestCurrentChannel(t *testing.T) {
	old := Version
	t.Cleanup(func() { Version = old })
	for v, want := range map[string]string{
		"1.2.3":                  ChannelStable,
		"1.2.3-dev.1":            ChannelDevelopment,
		"1.2.3-gueyp.exp.1":      ChannelExperimental,
		"0.30.0-dev":             ChannelExperimental,
		"0.30.0-0.snapshot+abcd": ChannelExperimental,
	} {
		Version = v
		if got := CurrentChannel(); got != want {
			t.Errorf("CurrentChannel() at %q = %q, want %q", v, got, want)
		}
	}
}
