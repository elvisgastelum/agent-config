package version

import "testing"

func TestInstallCommandPerLine(t *testing.T) {
	cases := map[string]string{
		LineMain:  "curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh",
		LineGueyp: "curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/gueyp/install.sh | sh -s -- --channel experimental",
		"":        "curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh",
		"next":    "curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh",
	}
	for line, want := range cases {
		if got := InstallCommandFor(line); got != want {
			t.Errorf("InstallCommandFor(%q) = %q, want %q", line, got, want)
		}
	}
	if MainInstallCommand != cases[LineMain] {
		t.Errorf("MainInstallCommand = %q", MainInstallCommand)
	}
	old := Line
	t.Cleanup(func() { Line = old })
	for _, line := range []string{LineMain, LineGueyp} {
		Line = line
		if got := InstallCommand(); got != cases[line] {
			t.Errorf("Line %q: InstallCommand() = %q, want %q", line, got, cases[line])
		}
	}
}
