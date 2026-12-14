package scoop_test

import (
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/tests/packages/internal/tshandoff"
	"github.com/elvisgastelum/agent-config/tools/releaseserver"
)

// The repository reads no environment outside internal/paths, so the hand-off
// test is opted in and configured with test flags instead.
//
// runHandoff opts in to the hand-off test: it clones the TypeScript CLI, runs
// its real installer under Git Bash and installs a Scoop app, so a plain
// `go test ./...` never runs it.
var runHandoff = flag.Bool("handoff", false, "run finish-upgrade from the installed Scoop app over a real TypeScript agent-config install (Windows only; clones the TypeScript repo)")

var tsRef = flag.String("ts-ref", tshandoff.DefaultRef, "TypeScript agent-config git ref to install")

var tsRepo = flag.String("ts-repo", tshandoff.DefaultRepo, "TypeScript agent-config repository (URL or local path)")

func TestScoopHandoff(t *testing.T) {
	if !*runHandoff {
		t.Skip("pass -handoff to run finish-upgrade from the installed Scoop app over a real TypeScript agent-config install")
	}
	if runtime.GOOS != "windows" {
		t.Skip("scoop install runs on Windows only")
	}
	for _, tool := range []string{"scoop", "git", "node"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not found on PATH", tool)
		}
	}
	// install is the Scoop argument to install: the local manifest file of the
	// snapshot, or the published app of the public bucket.
	var install, version string
	clearPSModulePath(t)
	if *publishedVersion != "" {
		install, version = addPublishedBucket(t)
	} else {
		manifest := readManifest(t)
		version = snapshotVersion(t)
		srv := releaseserver.StartT(t, releaseserver.Options{Dir: distDir()})
		rewritten, err := pointManifestAtServer(manifest, srv.URL, srv.Release.Tag)
		if err != nil {
			t.Fatal(err)
		}
		install = filepath.Join(t.TempDir(), "agent-config.json")
		if err := os.WriteFile(install, rewritten, 0o644); err != nil {
			t.Fatalf("write manifest: %v", err)
		}
	}

	// scoop runs with the real profile (so the real Scoop root) and only
	// XDG_DATA_HOME of the scenario, which is where post_install puts the
	// launcher and agi.target and where the TypeScript checkout lives.
	uninstall := func() { _, _ = ps("scoop uninstall agent-config") }
	// Each install registers its own uninstall right after its t.Setenv, so
	// cleanup (last in, first out) uninstalls while XDG_DATA_HOME still names
	// that install's data dir, before the restore: an uninstall hook must
	// never see the real user's data dir.
	installApp := func(dataHome string) string {
		t.Helper()
		uninstall()
		t.Setenv("XDG_DATA_HOME", dataHome)
		t.Cleanup(uninstall)
		out, err := ps("scoop install '" + install + "'")
		if err != nil {
			t.Fatalf("scoop install: %v\n%s", err, out)
		}
		return out
	}

	// A first install in a throwaway data dir gives the install message and
	// the Scoop root; each scenario then installs again over its own HOME.
	installOut := installApp(t.TempDir())
	prefixOut, err := ps("scoop prefix agent-config")
	if err != nil {
		t.Fatalf("scoop prefix: %v\n%s", err, prefixOut)
	}
	root := scoopRoot(t, lastLine(prefixOut))
	// The shim directory goes on PATH; the post-install message names the
	// app's own current\agi.exe, an absolute path that needs no PATH.
	wantAgi := filepath.Join(root, "shims", "agi.exe")
	if *publishedVersion != "" {
		if out, code := run(wantAgi, "--version"); code != 0 || strings.TrimSpace(out) != version {
			t.Errorf("%s --version = %q (exit %d), want %q", wantAgi, strings.TrimSpace(out), code, version)
		}
	}
	wantMessage := filepath.Join(root, "apps", "agent-config", "current", "agi.exe")
	agi := tshandoff.CheckMessage(t, installOut, wantMessage)

	clone := tshandoff.Clone(t, *tsRepo, *tsRef)
	tshandoff.CheckHandoff(t, agi, version, func() *tshandoff.Scenario {
		s := tshandoff.NewScenario(t, clone, *tsRepo, *tsRef, []string{filepath.Dir(wantAgi)})
		installApp(filepath.Join(s.Home, ".local", "share"))
		return s
	})
}
