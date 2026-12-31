package app_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

func init() {
	// fake-hook-other is a second item whose hook runs the shim.
	catalog.Register(catalog.Item{
		ID:       "fake-hook-other",
		Runtimes: []tiers.Runtime{tiers.Claude},
		Ops: func(ctx catalog.Context, _ config.Entry, rt tiers.Runtime) []manifest.Op {
			return []manifest.Op{hookcmd.Hook{
				Runtime:   rt,
				Component: "catalog",
				Settings:  filepath.Join(ctx.Paths.RuntimeDir(rt), "settings.json"),
				Event:     "PreToolUse",
				Matcher:   "Write",
				Name:      "fake-other",
				Scope:     hookcmd.ScopeUser,
			}.Op(ctx.Paths)}
		},
	})
}

// blockedShimEnv is a newEnv whose default item is fake-hook and whose shim cannot be written.
func blockedShimEnv(t *testing.T) (e *env, shim, settings string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the Windows shim is not written by an op")
	}
	setDefault(t, "fake-hook")
	e = newEnv(t)
	shim = hookcmd.ShimPath(e.a.Paths())
	put(t, filepath.Join(shim, "keep"), "x")
	return e, shim, filepath.Join(e.a.Paths().RuntimeDir(tiers.Claude), "settings.json")
}

func TestShimFailureOfAutomaticDefaultIsANote(t *testing.T) {
	e, shim, settings := blockedShimEnv(t)
	_, res := applyInstall(t, e, "fake-other", on("claude"))
	if len(res.Errors) != 0 || failedNotes(res.Notes) != 1 || !strings.Contains(strings.Join(res.Notes, "\n"), e.a.Tildify(shim)) {
		t.Fatalf("errors = %v, notes = %v", res.Errors, res.Notes)
	}
	if exists(settings) || !exists(otherPath(e)) || opsOf(res.Plan, "fake-hook@user") != 0 || hasPath(res.Changes(), shim) {
		t.Errorf("settings = %v, other = %v, plan = %+v", exists(settings), exists(otherPath(e)), res.Plan.Ops)
	}
	if err := os.RemoveAll(shim); err != nil {
		t.Fatal(err)
	}
	planInstall(t, e, "", app.InstallOptions{})
	if !exists(shim) || !strings.Contains(read(t, settings), shim) {
		t.Error("shim or hook not written")
	}
}

func TestShimFailureNeededByAnotherItemIsAnError(t *testing.T) {
	e, shim, _ := blockedShimEnv(t)
	_, res := applyInstall(t, e, "fake-hook-other", on("claude"))
	if len(res.Errors) != 1 || res.Errors[0].Op.Path != shim {
		t.Errorf("errors = %v, notes = %v", res.Errors, res.Notes)
	}
}

func TestShimOfAutomaticDefaultIsWritten(t *testing.T) {
	e, shim, settings := blockedShimEnv(t)
	if err := os.RemoveAll(shim); err != nil {
		t.Fatal(err)
	}
	_, res := planInstall(t, e, "fake-other", on("claude"))
	if failedNotes(res.Notes) != 0 || !hasPath(res.Changes(), shim) || !strings.Contains(read(t, settings), shim) {
		t.Errorf("notes = %v, plan = %+v", res.Notes, res.Plan.Ops)
	}
}
