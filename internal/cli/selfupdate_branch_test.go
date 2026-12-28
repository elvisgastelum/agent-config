package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/selfupdate"
	"github.com/elvisgastelum/agent-config/internal/selfupdate/selfupdatetest"
	"github.com/elvisgastelum/agent-config/internal/selfupdate/sourcetest"
)

func TestSelfUpdateBranchFlags(t *testing.T) {
	contentEnv(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"self-update", "--checkout", "x"}, "--checkout needs --branch"},
		{[]string{"self-update", "--branch="}, "--branch: must name the branch to build"},
		{[]string{"self-update", "--branch=--upload-pack=x"}, "it starts with -"},
		{[]string{"self-update", "--branch", "x$(y)"}, "is not allowed"},
		{[]string{"self-update", "--branch", "x", "--checkout=-c"}, "--checkout: must be the path of a git checkout"},
		{[]string{"self-update", "--branch", "x", "--checkout="}, "--checkout: must be the path of a git checkout"},
		{[]string{"self-update", "--branch", "x", "--channel", "stable"}, "--branch and --channel cannot be used together"},
		{[]string{"self-update", "--branch", "x", "--line", "main"}, "--branch and --line cannot be used together"},
		{[]string{"self-update", "--branch", "x", "--restore"}, "--restore and --branch cannot be used together"},
		{[]string{"install", "--branch", "x"}, "--branch only applies to self-update"},
		{[]string{"install", "--checkout", "x"}, "--checkout only applies to self-update"},
	} {
		code, _, errs := run(tc.args...)
		if code != ExitUsage || !strings.Contains(errs, tc.want) {
			t.Errorf("%v: code=%d stderr=%q, want %q", tc.args, code, errs, tc.want)
		}
	}

	t.Chdir(t.TempDir())
	cmd := newSelfUpdateCommand()
	if err := cmd.ParseFlags([]string{"--branch", "feat/x", "--checkout", "src"}); err != nil {
		t.Fatal(err)
	}
	branch, checkout, err := selfUpdateBranch(newFlagValues(cmd))
	if want, _ := filepath.Abs("src"); err != nil || branch != "feat/x" || checkout != want {
		t.Errorf("got %q, %q, %v; want %q", branch, checkout, err, want)
	}
}

// --branch asks before it builds and shows the commit; the choice is saved once it is installed.
func TestSelfUpdateToABranch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture install has no .exe name")
	}
	repo := sourcetest.New(t)
	head := repo.Head(t)
	// sandbox hides git and go, which this needs.
	vars, path := sourcetest.Env(t, ""), paths.FromOS().Var("PATH")
	home := sandbox(t)
	t.Setenv("PATH", path)
	vars["HOME"], vars["USERPROFILE"] = home, home
	selfupdatetest.UseLine(t, "main")
	in := selfupdatetest.NewInstall(t, "0.34.0", "stable")
	env := paths.New(vars, paths.Current(), nil)
	o := in.Options("", "0.34.0")
	o.Env, o.Branch, o.Checkout = &env, sourcetest.Branch, repo.Dir
	update := func(input string, tty bool, args ...string) (string, string, error) {
		var out, errb bytes.Buffer
		r := &runner{in: bufio.NewReader(strings.NewReader(input)), out: &out, err: &errb, stdinTTY: tty}
		cmd := newSelfUpdateCommand()
		if err := cmd.Flags().Parse(args); err != nil {
			t.Fatal(err)
		}
		err := r.selfUpdate(context.Background(), newFlagValues(cmd), o)
		return out.String(), errb.String(), err
	}
	cfgPath := env.ConfigPath()

	out, errs, err := update("n\n", true)
	if err == nil || !strings.Contains(out+errs, "at commit "+head[:12]) || !strings.Contains(out+errs, "which is unsigned") {
		t.Errorf("declined: %v\n%s%s", err, out, errs)
	}
	if _, errs, err := update("", false); err == nil || !strings.Contains(errs, "refusing to update without --yes") {
		t.Errorf("no terminal: %v\n%s", err, errs)
	}
	if cfg, err := config.Load(cfgPath); err != nil || !cfg.Channel.IsZero() {
		t.Errorf("saved without an install: %+v, %v", cfg.Channel, err)
	}

	out, errs, err = update("", false, "--yes", "--json")
	if err != nil {
		t.Fatalf("%v\n%s%s", err, out, errs)
	}
	var got struct {
		Check struct {
			Branch struct {
				Name, Checkout, Commit string
				Signed                 *bool
			}
		}
		Updated bool
		Channel string
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	b := got.Check.Branch
	if !got.Updated || got.Channel != "branch" || b.Name != sourcetest.Branch || b.Checkout != repo.Dir || b.Commit != head || b.Signed == nil || *b.Signed {
		t.Errorf("json = %s", out)
	}
	cfg, err := config.Load(cfgPath)
	if want := (config.Channel{Name: "branch", Branch: sourcetest.Branch, Checkout: repo.Dir}); err != nil || cfg.Channel != want {
		t.Errorf("channel = %+v, %v; want %+v", cfg.Channel, err, want)
	}
	if rec, err := selfupdate.ReadReceipt(in.Receipt); err != nil || rec.Commit != head || rec.Signature != selfupdate.SignatureUnsigned {
		t.Errorf("receipt = %+v, %v", rec, err)
	}
}
