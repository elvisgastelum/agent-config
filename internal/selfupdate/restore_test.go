package selfupdate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	_ "github.com/elvisgastelum/agent-config/internal/items/all"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/startup"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	"github.com/elvisgastelum/agent-config/internal/verify"
	"github.com/elvisgastelum/agent-config/internal/version"
)

const (
	secret          = "s3cret-value"
	savedConfigText = `{"catalog":[{"item":"some-item","runtimes":["claude"]}],"private":"` + secret + `"}`
)

// restoreWorld is an install of v0.35.0-dev.3 with a private config, switched to v0.34.0.
type restoreWorld struct {
	in  installed
	env paths.Paths
	// before and after are the options of the version that ran before and after the switch.
	before, after Options
	// saved and switched are the files of both states.
	saved, switched map[string]string
}

// stateFiles is what a restore must bring back.
func stateFiles(t *testing.T, in installed, env paths.Paths) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, p := range []string{in.exe, in.receipt, env.ConfigPath(), env.MigrationsPath()} {
		data, err := os.ReadFile(p)
		if os.IsNotExist(err) {
			out[p] = "absent"
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		out[p] = st.Mode().String() + " " + string(data)
	}
	return out
}

func sameState(t *testing.T, got, want map[string]string) {
	t.Helper()
	for p := range want {
		if got[p] != want[p] {
			t.Errorf("%s = %q, want %q", p, got[p], want[p])
		}
	}
}

// switched makes the switch. oldScript is the agi that is saved; empty means one that records its
// runs like reapplyScript.
func switched(t *testing.T, oldScript string) restoreWorld {
	t.Helper()
	return switchedWith(t, oldScript, savedConfigText)
}

// switchedWith is switched with config as the saved config.json; empty means there is none.
func switchedWith(t *testing.T, oldScript, config string) restoreWorld {
	t.Helper()
	skipWindows(t)
	const old, target = "0.35.0-dev.3", "0.34.0"
	if oldScript == "" {
		oldScript = reapplyScript(old, 0)
	}
	in := newInstall(t, old, ChannelPre)
	if err := os.WriteFile(in.exe, []byte(oldScript), 0o755); err != nil {
		t.Fatal(err)
	}
	o := in.options(newWorld(t, &relSpec{version: target, script: reapplyScript(target, 0)}, nil))
	o.line, o.Channel, o.Force = version.LineMain, ChannelStable, true
	w := restoreWorld{in: in, env: *o.Env, before: o}
	seedInstalled(t, w.env, old)
	if config == "" {
		if err := os.Remove(w.env.ConfigPath()); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := os.WriteFile(w.env.ConfigPath(), []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(w.env.ConfigPath(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := startup.WriteMarker(w.env, old); err != nil {
		t.Fatal(err)
	}
	w.saved = stateFiles(t, in, w.env)
	res := Run(context.Background(), CheckForUpdate(context.Background(), o), o)
	if res.Err != nil || !res.Updated {
		t.Fatalf("run = %+v", res)
	}
	// What the new version and the user write afterwards.
	if err := os.WriteFile(w.env.ConfigPath(), []byte(`{"catalog":[{"item":"other","runtimes":["pi"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.env.MigrationsPath(), []byte("{\"later\":true}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.switched = stateFiles(t, in, w.env)
	// Restoring needs no release server and knows no minimum version.
	w.after = Options{Executable: in.exe, Current: target, BaseURL: "http://127.0.0.1:1", Env: o.Env, line: version.LineMain}
	return w
}

func (w restoreWorld) restore(t *testing.T, o Options) Result {
	t.Helper()
	c := CheckRestore(o)
	if !c.Restorable {
		t.Fatalf("check = %+v", c)
	}
	res := Restore(context.Background(), c, o)
	if text := c.Summary() + res.Message + res.Warning + strings.Join(res.Notes, ""); strings.Contains(text, secret) {
		t.Errorf("the saved config is shown: %s", text)
	}
	return res
}

func ownerOnly(t *testing.T, dir string) {
	t.Helper()
	n := 0
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		n++
		want := fs.FileMode(0o600)
		if d.IsDir() {
			want = 0o700
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s has mode %v, want %v", p, info.Mode().Perm(), want)
		}
		return nil
	})
	if err != nil || n < 7 {
		t.Errorf("%d entries, %v", n, err)
	}
}

func TestRestoreBringsBackTheStateBeforeASwitch(t *testing.T) {
	w := switched(t, "")
	ownerOnly(t, RestoreDir(w.env))

	res := w.restore(t, w.after)
	if res.Err != nil || !res.Updated || !res.Reapplied || res.Warning != "" || res.Version != "0.35.0-dev.3" || res.Channel != ChannelDevelopment {
		t.Fatalf("restore = %+v", res)
	}
	sameState(t, stateFiles(t, w.in, w.env), w.saved)
	// The restored binary re-applied, from a marker that a crash would have retried.
	want := "install --yes\n" + w.env.Home() + "\n" + `{"format":1,"version":"` + version.FirstGoVersion + `","tried":true}` + "\n"
	if got := readFile(t, filepath.Join(w.env.Home(), "ran")); got != want {
		t.Errorf("re-apply saw %q, want %q", got, want)
	}
	if got := marker(t, w.env); got != "0.35.0-dev.3" {
		t.Errorf("marker = %q", got)
	}
	assertNoTempDir(t, w.in.dir)
	if _, err := os.Lstat(w.in.exe + ".old"); !os.IsNotExist(err) {
		t.Errorf("agi.old: %v", err)
	}
	ownerOnly(t, RestoreDir(w.env))

	// A second restore undoes the first.
	if res := w.restore(t, w.before); res.Err != nil || res.Version != "0.34.0" {
		t.Fatalf("second restore = %+v", res)
	}
	sameState(t, stateFiles(t, w.in, w.env), w.switched)
	entries, err := os.ReadDir(RestoreDir(w.env))
	if err != nil || len(entries) != 2 {
		t.Errorf("restore folder has %v, %v; want one restore point and the lock", entries, err)
	}
}

// The restored binary must be able to retry, so a marker it could not use is pinned over.
func TestRestorePinsOverAnUnusableMarker(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spoil func(t *testing.T, path string)
	}{
		{"newer format", func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte(`{"format":2,"version":"0.34.0"}`+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"unreadable", func(t *testing.T, path string) {
			if runtime.GOOS == "windows" || os.Geteuid() == 0 {
				t.Skip("a mode 000 file can be read")
			}
			if err := os.Chmod(path, 0); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := switched(t, "")
			tc.spoil(t, startup.MarkerPath(w.env))

			res := w.restore(t, w.after)
			if res.Err != nil || !res.Updated || !res.Reapplied || res.Warning != "" {
				t.Fatalf("restore = %+v", res)
			}
			want := "install --yes\n" + w.env.Home() + "\n" + `{"format":1,"version":"` + version.FirstGoVersion + `","tried":true}` + "\n"
			if got := readFile(t, filepath.Join(w.env.Home(), "ran")); got != want {
				t.Errorf("re-apply saw %q, want %q", got, want)
			}
		})
	}
}

// A removal of the guide made after the switch stays in the restored config, also when the restore
// was interrupted.
func TestRestoreKeepsAGuideRemoval(t *testing.T) {
	const saved = `{"catalog":[{"item":"guide","runtimes":["claude","codex"]},{"item":"some-item","runtimes":["claude"]}],"private":"` + secret + `"}`
	const carried = `{"catalog":[{"item":"guide","runtimes":["claude"]},{"item":"some-item","runtimes":["claude"]}],"private":"` + secret + `","guideRemovedFrom":["codex"]}`
	for _, tc := range []struct {
		name, saved, want string
		interrupted       bool
		// mode is the saved file's, or the live one's when there was no saved file.
		mode fs.FileMode
	}{
		{"restore", saved, carried, false, 0o600},
		{"interrupted restore", saved, carried, true, 0o600},
		{"no config at the restore point", "", `{"guideRemovedFrom":["codex"]}`, false, 0o644},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := switchedWith(t, "", tc.saved)
			path := w.env.ConfigPath()
			if err := os.WriteFile(path, []byte(`{"guideRemovedFrom":["codex"]}`), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, 0o644); err != nil {
				t.Fatal(err)
			}
			if tc.interrupted {
				// Stopped after it saved the next point and wrote the config.
				in := CheckRestore(w.after).Install
				live, err := readState(w.env, in)
				if err != nil {
					t.Fatal(err)
				}
				_, state, err := loadPoint(currentPoint(RestoreDir(w.env)))
				if err != nil {
					t.Fatal(err)
				}
				state[savedConfig].data = config.CarryGuideRemoval(live[savedConfig].data, state[savedConfig].data)
				if _, err := w.after.saveNext(context.Background(), RestoreDir(w.env), in, live, state, ""); err != nil {
					t.Fatal(err)
				}
				if err := writeFileState(path, state[savedConfig]); err != nil {
					t.Fatal(err)
				}
			}
			if res := w.restore(t, w.after); res.Err != nil || res.Warning != "" {
				t.Fatalf("restore = %+v", res)
			}
			var got bytes.Buffer
			if err := json.Compact(&got, []byte(readFile(t, path))); err != nil || got.String() != tc.want {
				t.Errorf("config = %s, %v; want %s", got.String(), err, tc.want)
			}
			if st, err := os.Stat(path); err != nil || st.Mode().Perm() != tc.mode {
				t.Errorf("mode = %v, %v; want %v", st.Mode(), err, tc.mode)
			}
			if copies, err := filepath.Glob(filepath.Join(RestoreDir(w.env), "*", editedConfigs)); err != nil || len(copies) != 0 {
				t.Errorf("copies = %q, %v", copies, err)
			}
		})
	}
}

// A restore after a switch to another line goes back to the line it came from, in both directions.
func TestRestoreUndoesALineSwitch(t *testing.T) {
	skipWindows(t)
	type release struct{ line, version, channel, signer string }
	main := release{version.LineMain, "0.35.0", ChannelStable, verify.IdentityStable}
	gueyp := release{version.LineGueyp, "0.35.0-gueyp.exp.1", ChannelExperimental, verify.IdentityGueyp}
	for _, tc := range []struct{ from, to release }{{gueyp, main}, {main, gueyp}} {
		t.Run("to "+tc.to.line, func(t *testing.T) {
			in := newInstall(t, tc.from.version, ChannelPre)
			if err := os.WriteFile(in.exe, []byte(reapplyScript(tc.from.version, 0)), 0o755); err != nil {
				t.Fatal(err)
			}
			in.rec.follow(tc.from.line, tc.from.channel)
			if err := writeReceipt(in.receipt, in.rec); err != nil {
				t.Fatal(err)
			}
			o := in.options(newWorld(t, &relSpec{version: tc.to.version, signer: tc.to.signer, script: reapplyScript(tc.to.version, 0)}, nil))
			o.line, o.Line, o.Channel = tc.from.line, tc.to.line, tc.to.channel
			seedInstalled(t, *o.Env, tc.from.version)
			record(t, *o.Env, "some-item@user", "listed", tc.from.version)
			records := o.Env.StatePaths().Manifest
			saved, savedRecords := stateFiles(t, in, *o.Env), readFile(t, records)
			if res := Run(context.Background(), CheckForUpdate(context.Background(), o), o); res.Err != nil || !res.Updated {
				t.Fatalf("run = %+v", res)
			}
			if r, err := ReadReceipt(in.receipt); err != nil || r.Line != tc.to.line {
				t.Fatalf("receipt after the switch = %+v, %v", r, err)
			}
			w := restoreWorld{in: in, env: *o.Env}
			// The saved records count when the current ones are gone.
			if err := os.Remove(records); err != nil {
				t.Fatal(err)
			}
			res := w.restore(t, Options{Executable: in.exe, Current: tc.to.version, BaseURL: "http://127.0.0.1:1", Env: o.Env, line: tc.to.line})
			if res.Err != nil || !res.Updated || res.Version != tc.from.version || res.Channel != tc.from.channel {
				t.Fatalf("restore = %+v", res)
			}
			sameState(t, stateFiles(t, in, w.env), saved)
			if got := readFile(t, records); got != savedRecords {
				t.Errorf("record = %q, want %q", got, savedRecords)
			}
		})
	}
}

// A saved file that is damaged, missing or not this install's refuses the restore and changes nothing.
func TestRestoreRefusesABadRestorePoint(t *testing.T) {
	edit := func(name string, change func(map[string]any)) func(*testing.T, restoreWorld, string) {
		return func(t *testing.T, w restoreWorld, dir string) {
			p := filepath.Join(dir, name)
			var doc map[string]any
			if err := json.Unmarshal([]byte(readFile(t, p)), &doc); err != nil {
				t.Fatal(err)
			}
			change(doc)
			data, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	write := func(name, text string) func(*testing.T, restoreWorld, string) {
		return func(t *testing.T, _ restoreWorld, dir string) {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	remove := func(name string) func(*testing.T, restoreWorld, string) {
		return func(t *testing.T, _ restoreWorld, dir string) {
			if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, tc := range []struct {
		name  string
		spoil func(*testing.T, restoreWorld, string)
		want  string
	}{
		{"none", remove(""), "there is no restore point"},
		{"binary changed", write(savedBinary, "#!/bin/sh\necho 0.35.0-dev.3\n"), "agi does not match its checksum"},
		{"binary missing", remove(savedBinary), "agi is missing"},
		{"config changed", write(savedConfig, `{"private":"`+secret+`"}`), "config.json does not match its checksum"},
		{"records missing", remove(savedManifest), "manifest.json is missing"},
		{"description missing", remove(pointFile), "point.json is missing"},
		{"description cut short", write(pointFile, "{"), "point.json cannot be read"},
		{"file not listed", edit(pointFile, func(d map[string]any) { d["files"] = d["files"].([]any)[:2] }), "point.json is incomplete"},
		{"newer format", edit(pointFile, func(d map[string]any) { d["format"] = 2 }), "saved by a newer agi"},
		{"other install", edit(pointFile, func(d map[string]any) { d["executable"] = "/other/agi" }), "is for /other/agi"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := switched(t, "")
			good := CheckRestore(w.after)
			tc.spoil(t, w, filepath.Join(RestoreDir(w.env), pointCurrent))
			before := snapshot(t, w.in.dir)
			c := CheckRestore(w.after)
			if c.Restorable || !strings.Contains(c.Summary(), tc.want) || strings.Contains(c.Summary(), secret) {
				t.Errorf("summary = %q, want %q", c.Summary(), tc.want)
			}
			// Spoiled after the check, too.
			for _, check := range []RestoreCheck{c, good} {
				if res := Restore(context.Background(), check, w.after); res.Err == nil || res.Updated || res.Inconsistent || !strings.Contains(res.Message, tc.want) {
					t.Errorf("restore = %+v", res)
				}
			}
			sameSnapshot(t, before, snapshot(t, w.in.dir))
		})
	}
}

// Without a restore point nothing is switched, and a failed update keeps the earlier one.
func TestRestorePointAndFailedUpdates(t *testing.T) {
	skipWindows(t)
	t.Run("cannot save", func(t *testing.T) {
		for _, tc := range []struct{ name, version string }{{"new binary", "0.35.0"}, {"channel only", "0.34.0"}} {
			t.Run(tc.name, func(t *testing.T) {
				in := newInstall(t, "0.34.0", ChannelPre)
				o := in.options(newWorld(t, &relSpec{version: tc.version}, nil))
				o.Channel = ChannelStable
				seedInstalled(t, *o.Env, "0.34.0")
				if err := os.WriteFile(RestoreDir(*o.Env), nil, 0o600); err != nil {
					t.Fatal(err)
				}
				before := snapshot(t, in.dir)
				res := Run(context.Background(), CheckForUpdate(context.Background(), o), o)
				if res.Err == nil || res.Updated || !strings.Contains(res.Message, "could not save a restore point") {
					t.Errorf("run = %+v", res)
				}
				sameSnapshot(t, before, snapshot(t, in.dir))
			})
		}
	})
	t.Run("update fails", func(t *testing.T) {
		w := switched(t, "")
		o := w.after
		script := "#!/bin/sh\ncase \"$0\" in *.agi-update-*) echo 0.36.0;; *) exit 1;; esac\n"
		o.BaseURL = newWorld(t, &relSpec{version: "0.36.0", script: script}, nil)
		o = WithChecksumVerifier(o, fakeVerify)
		before := snapshot(t, w.in.dir)
		if res := Run(context.Background(), CheckForUpdate(context.Background(), o), o); res.Err == nil || res.Inconsistent {
			t.Fatalf("run = %+v", res)
		}
		sameSnapshot(t, before, snapshot(t, w.in.dir))
	})
	t.Run("another one runs", func(t *testing.T) {
		w := switched(t, "")
		c := CheckRestore(w.after)
		_, release, err := openPoints(w.env)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		before := snapshot(t, w.in.dir)
		if res := Restore(context.Background(), c, w.after); res.Err == nil || !strings.Contains(res.Message, "another agi update is running") {
			t.Errorf("restore = %+v", res)
		}
		sameSnapshot(t, before, snapshot(t, w.in.dir))
	})
}

// A switch that only follows another channel is restored too.
func TestRestoreAChannelOnlySwitch(t *testing.T) {
	skipWindows(t)
	in := newInstall(t, "0.34.0", ChannelPre)
	if err := os.WriteFile(in.exe, []byte("#!/bin/sh\necho 0.34.0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	o := in.options(newWorld(t, &relSpec{version: "0.34.0"}, nil))
	o.Channel = ChannelStable
	before := stateFiles(t, in, *o.Env)
	res := Run(context.Background(), CheckForUpdate(context.Background(), o), o)
	if r, err := ReadReceipt(in.receipt); res.Err != nil || res.Updated || err != nil || r.ChannelName != ChannelStable {
		t.Fatalf("run = %+v, receipt %+v, %v", res, r, err)
	}
	if res := (restoreWorld{in: in, env: *o.Env}).restore(t, o); res.Err != nil || res.Warning != "" {
		t.Fatalf("restore = %+v", res)
	}
	sameState(t, stateFiles(t, in, *o.Env), before)
	if _, found, err := startup.ReadMarker(*o.Env); found || err != nil {
		t.Errorf("a marker that did not exist is there: %v, %v", found, err)
	}
}

// A file that cannot be written undoes the ones before it and the binary.
func TestFailedRestoreChangesNothing(t *testing.T) {
	w := switched(t, "")
	if os.Geteuid() == 0 {
		t.Skip("root writes to read-only folders")
	}
	dir := filepath.Dir(w.env.ConfigPath())
	before := snapshot(t, w.in.dir)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	c := CheckRestore(w.after)
	res := Restore(context.Background(), c, w.after)
	if res.Err == nil || res.Updated || !strings.Contains(res.Message, "could not restore "+w.env.ConfigPath()) {
		t.Errorf("restore = %+v", res)
	}
	sameSnapshot(t, before, snapshot(t, w.in.dir))
}

const killedHome = "AGI_TEST_KILLED_RESTORE"

// TestKilledRestoreChild is the process that TestRestoreAfterACrash kills.
func TestKilledRestoreChild(t *testing.T) {
	exe := paths.FromOS().Var(killedHome)
	if exe == "" {
		t.Skip("run by TestRestoreAfterACrash")
	}
	env := paths.New(map[string]string{"HOME": filepath.Join(filepath.Dir(exe), "home")}, paths.Posix(), nil)
	o := Options{Executable: exe, Current: "0.34.0", Env: &env, line: version.LineMain}
	res := Restore(context.Background(), CheckRestore(o), o)
	t.Fatalf("not killed: %+v", res)
}

// A restore killed after it swapped the binary, or while the restored binary re-applies, is finished
// by the next one, and the state from before both is the restore point.
func TestRestoreAfterACrash(t *testing.T) {
	for _, tc := range []struct{ name, when string }{
		{"after the swap", "[ \"$1\" = --version ]"},
		{"in the re-apply", "[ \"$1\" = install ]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			skipWindows(t)
			flag := filepath.Join(t.TempDir(), "kill")
			// The script outlives the killed process, which would otherwise see it end just before its own end.
			script := "#!/bin/sh\ncase \"$0\" in *.agi-update-*) ;; *) if " + tc.when + " && [ -e '" + flag + "' ]; then rm '" + flag + "'; kill -9 $PPID; while kill -0 $PPID 2>/dev/null; do sleep 0.1; done; fi;; esac\n" +
				"[ \"$1\" = --version ] && echo 0.35.0-dev.3\nexit 0\n"
			w := switched(t, script)
			if err := os.WriteFile(flag, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv(killedHome, w.in.exe)
			cmd := exec.Command(os.Args[0], "-test.run=^TestKilledRestoreChild$")
			if out, err := cmd.CombinedOutput(); err == nil || strings.Contains(string(out), "not killed") {
				t.Fatalf("the child ended by itself: %v\n%s", err, out)
			}
			if got := readFile(t, w.in.exe); got != script {
				t.Fatalf("the binary was not swapped: %q", got)
			}
			if got := strings.Contains(readFile(t, w.env.ConfigPath()), secret); got != (tc.name == "in the re-apply") {
				t.Fatalf("config restored before the kill = %v", got)
			}
			// Until then any start of agi re-applies.
			if got := marker(t, w.env); got != version.FirstGoVersion {
				t.Errorf("marker = %q", got)
			}
			// One that fails keeps what the killed one saved.
			if os.Geteuid() != 0 {
				if err := os.Chmod(w.in.dir, 0o555); err != nil {
					t.Fatal(err)
				}
				res := Restore(context.Background(), CheckRestore(w.before), w.before)
				if err := os.Chmod(w.in.dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if res.Err == nil {
					t.Fatalf("restore = %+v", res)
				}
			}
			// The user edits the config before the next try: that is kept aside.
			const edited = `{"private":"` + secret + `","edited":true}`
			if err := os.WriteFile(w.env.ConfigPath(), []byte(edited), 0o600); err != nil {
				t.Fatal(err)
			}
			res := w.restore(t, w.before)
			copied := filepath.Join(RestoreDir(w.env), pointCurrent, "config.edited-1.json")
			if res.Err != nil || res.Warning != "" || !strings.Contains(strings.Join(res.Notes, "\n"), copied) {
				t.Fatalf("restore = %+v", res)
			}
			if got := readFile(t, copied); got != edited {
				t.Errorf("copy = %q", got)
			}
			sameState(t, stateFiles(t, w.in, w.env), w.saved)
			if res := w.restore(t, w.before); res.Err != nil {
				t.Fatalf("second restore = %+v", res)
			}
			sameState(t, stateFiles(t, w.in, w.env), w.switched)
		})
	}
}

// Every retry keeps the config that it finds changed, without replacing an earlier copy.
func TestInterruptedRestoreKeepsEveryEdit(t *testing.T) {
	w := switched(t, "")
	in := CheckRestore(w.after).Install
	live, err := readState(w.env, in)
	if err != nil {
		t.Fatal(err)
	}
	next := filepath.Join(RestoreDir(w.env), pointNext)
	try := func(cfg string) {
		t.Helper()
		now := maps.Clone(live)
		now[savedConfig] = &fileState{data: []byte(cfg), mode: 0o600}
		if _, err := w.after.saveNext(context.Background(), RestoreDir(w.env), in, now, live, ""); err != nil {
			t.Fatal(err)
		}
	}
	original := string(live[savedConfig].data)
	for _, cfg := range []string{original, `{"edit":1}`, original, "{ cut short"} {
		try(cfg)
	}
	got, err := filepath.Glob(filepath.Join(next, editedConfigs))
	if err != nil || len(got) != 2 || readFile(t, got[0]) != `{"edit":1}` || readFile(t, got[1]) != "{ cut short" {
		t.Errorf("copies = %q, %v", got, err)
	}
	if _, _, err := loadPoint(next); err != nil {
		t.Error(err)
	}
}

// What an interrupted restore left outlives an update that fails, and is not used once another version
// was installed.
func TestInterruptedRestoreThenAnotherRun(t *testing.T) {
	interrupted := func(t *testing.T) (restoreWorld, string) {
		t.Helper()
		w := switched(t, "")
		in := CheckRestore(w.after).Install
		live, err := readState(w.env, in)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.after.saveNext(context.Background(), RestoreDir(w.env), in, live, live, ""); err != nil {
			t.Fatal(err)
		}
		return w, filepath.Join(RestoreDir(w.env), pointNext)
	}
	t.Run("failed update", func(t *testing.T) {
		w, next := interrupted(t)
		before := snapshot(t, next)
		s, err := w.after.saveRestorePoint(context.Background(), CheckRestore(w.after).Install)
		if err != nil {
			t.Fatal(err)
		}
		if exists(osFS{}, next) {
			t.Error("a new restore point is there beside next")
		}
		s.drop()
		s.release()
		sameSnapshot(t, before, snapshot(t, next))
		if s, err = w.after.saveRestorePoint(context.Background(), CheckRestore(w.after).Install); err != nil {
			t.Fatal(err)
		}
		s.keep()
		s.release()
		entries, err := os.ReadDir(RestoreDir(w.env))
		if err != nil || len(entries) != 2 {
			t.Errorf("left %v, %v", entries, err)
		}
	})
	t.Run("crash in the promotion", func(t *testing.T) {
		w, next := interrupted(t)
		dir := RestoreDir(w.env)
		before := snapshot(t, next)
		for from, to := range map[string]string{pointNext: pointHeld, pointCurrent: pointPrevious} {
			if err := os.Rename(filepath.Join(dir, from), filepath.Join(dir, to)); err != nil {
				t.Fatal(err)
			}
		}
		if err := settlePoints(dir); err != nil {
			t.Fatal(err)
		}
		sameSnapshot(t, before, snapshot(t, next))
		if p, ok := SavedPoint(w.env); !ok || p.Version != "0.35.0-dev.3" {
			t.Errorf("current = v%s", p.Version)
		}
	})
	t.Run("earlier point cannot come back", func(t *testing.T) {
		w, next := interrupted(t)
		dir := RestoreDir(w.env)
		s, err := w.after.saveRestorePoint(context.Background(), CheckRestore(w.after).Install)
		if err != nil {
			t.Fatal(err)
		}
		// drop finds no previous, as when its rename fails.
		aside := filepath.Join(dir, "aside")
		if err := os.Rename(filepath.Join(dir, pointPrevious), aside); err != nil {
			t.Fatal(err)
		}
		s.drop()
		s.release()
		if err := os.Rename(aside, filepath.Join(dir, pointPrevious)); err != nil {
			t.Fatal(err)
		}
		if err := settlePoints(dir); err != nil {
			t.Fatal(err)
		}
		if p, ok := SavedPoint(w.env); !ok || p.Version != "0.35.0-dev.3" || !exists(osFS{}, next) {
			t.Errorf("current = v%s, next there = %v", p.Version, exists(osFS{}, next))
		}
	})
	t.Run("reinstalled", func(t *testing.T) {
		w, _ := interrupted(t)
		if err := os.WriteFile(w.in.exe, []byte(reapplyScript("0.36.0", 0)), 0o755); err != nil {
			t.Fatal(err)
		}
		r, err := ReadReceipt(w.in.receipt)
		if err != nil {
			t.Fatal(err)
		}
		r.Version = "0.36.0"
		if err := writeReceipt(w.in.receipt, r); err != nil {
			t.Fatal(err)
		}
		installed := stateFiles(t, w.in, w.env)
		for i := range 2 {
			if res := w.restore(t, w.after); res.Err != nil {
				t.Fatalf("restore %d = %+v", i+1, res)
			}
		}
		sameState(t, stateFiles(t, w.in, w.env), installed)
	})
}

// A second try that fails while it writes the files keeps the state that the killed one saved.
func TestFailedSecondTryKeepsTheReplacedState(t *testing.T) {
	w := switched(t, "")
	if os.Geteuid() == 0 {
		t.Skip("root writes to read-only folders")
	}
	dir := RestoreDir(w.env)
	live, err := readState(w.env, CheckRestore(w.after).Install)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.after.saveNext(context.Background(), dir, CheckRestore(w.after).Install, live, live, ""); err != nil {
		t.Fatal(err)
	}
	cfgDir := filepath.Dir(w.env.ConfigPath())
	if err := os.Chmod(cfgDir, 0o555); err != nil {
		t.Fatal(err)
	}
	res := Restore(context.Background(), CheckRestore(w.after), w.after)
	if err := os.Chmod(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if res.Err == nil || res.Inconsistent {
		t.Fatalf("restore = %+v", res)
	}
	if p, _, err := loadPoint(filepath.Join(dir, pointNext)); err != nil || p.Version != "0.34.0" {
		t.Errorf("next = %+v, %v", p, err)
	}
}

// Another run between the check and the update or restore stops it.
func TestInstallChangedSinceTheCheck(t *testing.T) {
	w := switched(t, "")
	o := WithChecksumVerifier(w.after, fakeVerify)
	o.BaseURL = newWorld(t, &relSpec{version: "0.36.0"}, nil)
	update, restore := CheckForUpdate(context.Background(), o), CheckRestore(o)
	r, err := ReadReceipt(w.in.receipt)
	if err != nil {
		t.Fatal(err)
	}
	r.Version = "0.34.1"
	if err := writeReceipt(w.in.receipt, r); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, w.in.dir)
	for _, res := range []Result{Run(context.Background(), update, o), Restore(context.Background(), restore, o)} {
		if res.Err == nil || !strings.Contains(res.Message, "changed since it was checked") {
			t.Errorf("result = %+v", res)
		}
	}
	sameSnapshot(t, before, snapshot(t, w.in.dir))
	// An app that was left open saves the version of the binary, not its own.
	o.Current = "0.33.0"
	if res := Run(context.Background(), CheckForUpdate(context.Background(), o), o); res.Err != nil {
		t.Fatalf("run = %+v", res)
	}
	if p, ok := SavedPoint(w.env); !ok || p.Version != "0.34.0" {
		t.Errorf("saved v%s", p.Version)
	}
}

// A crash between the two renames that replace the restore point loses neither.
func TestCurrentPointAfterACrash(t *testing.T) {
	for _, tc := range []struct {
		left []string
		want string
	}{
		{[]string{pointPrevious, pointNew}, pointPrevious},
		{[]string{pointPrevious, pointNext}, pointNext},
		{[]string{pointCurrent, pointPrevious, pointSaving}, pointCurrent},
		{[]string{pointSaving}, ""},
		{[]string{pointCurrent, pointPrevious, pointHeld}, pointCurrent},
	} {
		dir := t.TempDir()
		for _, name := range tc.left {
			if err := os.MkdirAll(filepath.Join(dir, name, name), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if err := settlePoints(dir); err != nil {
			t.Fatal(err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if tc.want == "" {
			if len(entries) != 0 {
				t.Errorf("%v: left %v", tc.left, entries)
			}
			continue
		}
		if len(entries) != 1 || !exists(osFS{}, filepath.Join(dir, pointCurrent, tc.want)) {
			t.Errorf("%v: left %v, want %s as current", tc.left, entries, tc.want)
		}
	}
}

// Items installed since are removed when the saved configuration has none, and unreadable records
// are replaced by the saved ones.
func TestRestoreRecords(t *testing.T) {
	skipWindows(t)
	setup := func(t *testing.T) (restoreWorld, Options) {
		in := newInstall(t, "0.34.0", ChannelStable)
		if err := os.WriteFile(in.exe, []byte(reapplyScript("0.34.0", 0)), 0o755); err != nil {
			t.Fatal(err)
		}
		o := in.options(newWorld(t, &relSpec{version: "0.35.0", script: reapplyScript("0.35.0", 0)}, nil))
		return restoreWorld{in: in, env: *o.Env}, o
	}
	update := func(t *testing.T, o Options) {
		if res := Run(context.Background(), CheckForUpdate(context.Background(), o), o); res.Err != nil || !res.Updated {
			t.Fatalf("run = %+v", res)
		}
	}
	t.Run("first items installed since", func(t *testing.T) {
		w, o := setup(t)
		update(t, o)
		seedInstalled(t, w.env, "0.35.0")
		// Two files of the item, one of which the user edited.
		ver, sum := "0.35.0", sha256Hex([]byte("content"))
		var records []*manifest.Record
		for _, name := range []string{"plain", "edited"} {
			p := filepath.Join(w.env.Home(), name)
			if err := os.WriteFile(p, []byte("content"), 0o644); err != nil {
				t.Fatal(err)
			}
			records = append(records, &manifest.Record{Kind: manifest.KindFile, Runtime: "claude", Component: "c", Path: p, Label: name, Sha: &sum, Version: &ver})
		}
		if err := manifest.Save(w.env.StatePaths().Manifest, &manifest.Manifest{Records: records}); err != nil {
			t.Fatal(err)
		}
		edited := records[1].Path
		if err := os.WriteFile(edited, []byte("mine"), 0o644); err != nil {
			t.Fatal(err)
		}
		res := w.restore(t, o)
		if res.Err != nil || res.Reapplied || res.Warning != "" || len(res.Notes) != 1 || !strings.Contains(res.Notes[0], edited+" was installed since, but it was edited") {
			t.Fatalf("restore = %+v", res)
		}
		if exists(osFS{}, records[0].Path) || readFile(t, edited) != "mine" {
			t.Error("the plain file stayed or the edited one changed")
		}
		if _, err := os.Stat(w.env.ConfigPath()); !os.IsNotExist(err) {
			t.Errorf("a config that did not exist: %v", err)
		}
	})
	t.Run("unreadable records", func(t *testing.T) {
		w, o := setup(t)
		seedInstalled(t, w.env, "0.34.0")
		update(t, o)
		if err := os.WriteFile(w.env.StatePaths().Manifest, []byte("{"), 0o644); err != nil {
			t.Fatal(err)
		}
		if res := w.restore(t, o); res.Err != nil || !res.Reapplied {
			t.Fatalf("restore = %+v", res)
		}
		if m, err := manifest.Load(w.env.StatePaths().Manifest); err != nil || len(m.Records) == 0 {
			t.Errorf("records = %+v, %v", m, err)
		}
	})
	// The restored version calls the item kaneo and wrote its files again. What the replaced version
	// installed as track, which is kaneo under its new name, is nothing it knows or will ever remove.
	t.Run("item renamed since", func(t *testing.T) {
		for _, fails := range []bool{false, true} {
			w, o := setup(t)
			if fails {
				if err := os.WriteFile(w.in.exe, []byte(reapplyScript("0.34.0", 1)), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			seedInstalled(t, w.env, "0.34.0")
			if err := os.WriteFile(w.env.ConfigPath(), []byte(`{"catalog":[{"item":"kaneo","runtimes":["claude"]}]}`), 0o644); err != nil {
				t.Fatal(err)
			}
			update(t, o)
			old := record(t, w.env, "kaneo@user", "old", "0.34.0")
			moved := record(t, w.env, "kaneo@user", "moved", "0.35.0")
			since := record(t, w.env, "track@user", "since", "0.35.0")
			repo := t.TempDir()
			inRepo := record(t, w.env, catalog.EntryKey("track", repo), "in-repo", "0.35.0")
			away := record(t, w.env, catalog.EntryKey("track", filepath.Join(repo, "not-mounted")), "away", "0.35.0")
			o.Current = "0.35.0"
			if res := w.restore(t, o); res.Err != nil || res.Reapplied == fails || len(res.Notes) != 0 {
				t.Fatalf("restore = %+v", res)
			}
			if !exists(osFS{}, old) || !exists(osFS{}, moved) {
				t.Error("a file of the listed item is gone")
			}
			// Before the re-apply worked, nothing of the item may go.
			for _, p := range []string{since, inRepo} {
				// Nothing lists the one in the repository, so it goes either way.
				if got := exists(osFS{}, p); got != (fails && p == since) {
					t.Errorf("re-apply fails: %v, but %s is there: %v", fails, p, got)
				}
			}
			// Its files cannot be reached now, and only its records can bring agi back to them.
			m, err := manifest.Load(w.env.StatePaths().Manifest)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(m.Records, func(r *manifest.Record) bool { return r.Path == away }) || !exists(osFS{}, away) {
				t.Errorf("re-apply fails: %v, the records of a repository whose folder is missing are gone", fails)
			}
		}
	})
	t.Run("re-apply fails", func(t *testing.T) {
		w, o := setup(t)
		if err := os.WriteFile(w.in.exe, []byte(reapplyScript("0.34.0", 1)), 0o755); err != nil {
			t.Fatal(err)
		}
		seedInstalled(t, w.env, "0.34.0")
		update(t, o)
		// Another file of an item the saved configuration lists: only a re-apply may replace it.
		listed := record(t, w.env, "some-item@user", "listed", "0.35.0")
		o.Current = "0.35.0"
		res := w.restore(t, o)
		if res.Err != nil || res.Reapplied || !strings.Contains(res.Warning, "run `agent-config install` to re-apply them") {
			t.Fatalf("restore = %+v", res)
		}
		if got := marker(t, w.env); got != version.FirstGoVersion {
			t.Errorf("marker = %q, want one that the next start re-applies over", got)
		}
		if !exists(osFS{}, listed) {
			t.Error("a file of a listed item is gone before the re-apply worked")
		}
	})
}

// record adds a record of ver for a file of item and returns the path of the file.
func record(t *testing.T, env paths.Paths, item, name, ver string) string {
	t.Helper()
	p, sum := filepath.Join(env.Home(), name), sha256Hex([]byte("content"))
	if err := os.WriteFile(p, []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(env.StatePaths().Manifest)
	if err != nil {
		t.Fatal(err)
	}
	m.Records = append(m.Records, &manifest.Record{Kind: manifest.KindFile, Item: &item, Runtime: "claude", Path: p, Label: name, Sha: &sum, Version: &ver})
	if err := manifest.Save(env.StatePaths().Manifest, m); err != nil {
		t.Fatal(err)
	}
	return p
}

// The restored version may still have the retired review-models component: what it lists stays for
// its own re-apply to decide.
func TestRestoreRetiredComponent(t *testing.T) {
	skipWindows(t)
	const listing, without = `"skill","review-models"`, `"skill"`
	for _, tc := range []struct {
		name, components, version string
		code                      int
		stays                     bool
	}{
		{"listed, re-apply fails", listing, "0.35.0", 1, true},
		{"not listed", without, "0.35.0", 1, false},
		{"written by the restored version", without, "0.34.0", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := newInstall(t, "0.34.0", ChannelStable)
			if err := os.WriteFile(in.exe, []byte(reapplyScript("0.34.0", tc.code)), 0o755); err != nil {
				t.Fatal(err)
			}
			o := in.options(newWorld(t, &relSpec{version: "0.35.0", script: reapplyScript("0.35.0", 0)}, nil))
			env := *o.Env
			seedInstalled(t, env, "0.34.0")
			cfg := `{"components":[` + tc.components + `],"catalog":[{"item":"model-ladder","runtimes":["claude"]}]}`
			if err := os.WriteFile(env.ConfigPath(), []byte(cfg), 0o644); err != nil {
				t.Fatal(err)
			}
			if res := Run(context.Background(), CheckForUpdate(context.Background(), o), o); res.Err != nil || !res.Updated {
				t.Fatalf("run = %+v", res)
			}
			file := record(t, env, manifest.LadderItem, "review", tc.version)
			m, err := manifest.Load(env.StatePaths().Manifest)
			if err != nil {
				t.Fatal(err)
			}
			m.Records[len(m.Records)-1].Component = config.RetiredComponent
			if err := manifest.Save(env.StatePaths().Manifest, m); err != nil {
				t.Fatal(err)
			}
			o.Current = "0.35.0"
			if res := (restoreWorld{in: in, env: env}).restore(t, o); res.Err != nil || res.Reapplied != (tc.code == 0) {
				t.Fatalf("restore = %+v", res)
			}
			if got := exists(osFS{}, file); got != tc.stays {
				t.Errorf("file is there: %v, want %v", got, tc.stays)
			}
		})
	}
}

// A restore of the same version finds what was installed since by the configuration alone.
func TestRestoreTheSameVersion(t *testing.T) {
	skipWindows(t)
	in := newInstall(t, "0.34.0", ChannelPre)
	if err := os.WriteFile(in.exe, []byte(reapplyScript("0.34.0", 0)), 0o755); err != nil {
		t.Fatal(err)
	}
	o := in.options(newWorld(t, &relSpec{version: "0.34.0"}, nil))
	o.Channel, o.Current = ChannelStable, "0.34.0"
	seedInstalled(t, *o.Env, "0.34.0")
	if res := Run(context.Background(), CheckForUpdate(context.Background(), o), o); res.Err != nil {
		t.Fatalf("run = %+v", res)
	}
	since := record(t, *o.Env, "kaneo@user", "since", "0.34.0")
	listed := record(t, *o.Env, "some-item@user", "listed", "0.34.0")
	if res := (restoreWorld{in: in, env: *o.Env}).restore(t, o); res.Err != nil || !res.Reapplied || len(res.Notes) != 0 {
		t.Fatalf("restore = %+v", res)
	}
	if exists(osFS{}, since) || !exists(osFS{}, listed) {
		t.Error("the item installed since stayed or the listed one is gone")
	}
}

// A saved configuration that cannot be read says nothing about what is listed, so nothing is removed.
func TestRestoreAnUnreadableConfig(t *testing.T) {
	w := switched(t, "")
	if err := os.WriteFile(w.env.ConfigPath(), []byte("{ cut short"), 0o600); err != nil {
		t.Fatal(err)
	}
	o := w.after
	if res := w.restore(t, o); res.Err != nil {
		t.Fatalf("restore = %+v", res)
	}
	// The broken configuration is in the restore point now.
	file := record(t, w.env, "kaneo@user", "wanted", "0.35.0-dev.3")
	res := w.restore(t, w.before)
	if res.Err != nil || !strings.Contains(strings.Join(res.Notes, "\n"), "config.json is not valid JSON") {
		t.Fatalf("restore = %+v", res)
	}
	if !exists(osFS{}, file) {
		t.Error("a file is gone although nothing says what is listed")
	}
}

// No restore can run while an update has the new binary re-apply the items.
func TestNoRestoreDuringTheReapply(t *testing.T) {
	w := switched(t, "")
	o := w.after
	o.BaseURL = newWorld(t, &relSpec{version: "0.36.0", script: reapplyScript("0.36.0", 0)}, nil)
	o = WithChecksumVerifier(o, fakeVerify)
	ran := false
	o.reapply = func(ctx context.Context, _ string) ([]string, error) {
		ran = true
		if res := Restore(ctx, CheckRestore(w.after), w.after); !errors.Is(res.Err, errUpdateRunning) {
			t.Errorf("restore = %+v", res)
		}
		return nil, nil
	}
	if res := Run(context.Background(), CheckForUpdate(context.Background(), o), o); res.Err != nil || !res.Reapplied || !ran {
		t.Fatalf("run = %+v", res)
	}
	w.restore(t, o)
}

// Only what the restored configuration does not list may count as installed since.
func TestListed(t *testing.T) {
	repo := filepath.ToSlash(t.TempDir())
	cfg, err := config.Parse([]byte(`{"components":["skill"],"catalog":[
		{"item":"continue","runtimes":["claude"]},{"item":"model-ladder","runtimes":["claude"]},
		{"item":"continue","project":"`+repo+`","runtimes":["pi"]},{"item":"not-known","runtimes":["claude"]}]}`), catalog.ConfigOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		item      string
		runtime   tiers.Runtime
		component string
		want      bool
	}{
		{"continue@user", "claude", "", true},
		{"continue@user", "pi", "", false},
		{"continue@user", "", "", true},
		{catalog.EntryKey("continue", repo), "pi", "", true},
		{catalog.EntryKey("continue", repo+"-other"), "pi", "", false},
		{"not-known@user", "pi", "", true},
		{"kaneo@user", "claude", "", false},
		{"model-ladder@user", "claude", "skill", true},
		{"model-ladder@user", "claude", "agents", false},
		{hookcmd.ShimItem, "", "", true},
	} {
		r := &manifest.Record{Item: &c.item, Runtime: c.runtime, Component: c.component}
		if got := listed(cfg, r); got != c.want {
			t.Errorf("listed(%s %s %s) = %v", c.item, c.runtime, c.component, got)
		}
	}
}

// A config kept elsewhere through a symlink stays one.
func TestRestoreWritesThroughASymlink(t *testing.T) {
	w := switched(t, "")
	real := filepath.Join(t.TempDir(), "dotfiles.json")
	if err := os.Rename(w.env.ConfigPath(), real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, w.env.ConfigPath()); err != nil {
		t.Fatal(err)
	}
	if res := w.restore(t, w.after); res.Err != nil {
		t.Fatalf("restore = %+v", res)
	}
	if st, err := os.Lstat(w.env.ConfigPath()); err != nil || st.Mode()&fs.ModeSymlink == 0 || readFile(t, real) != savedConfigText {
		t.Errorf("config = %v, %v, %q", st, err, readFile(t, real))
	}
}

// A package manager's copy gets the answer that an update gets, and an unknown one a reason.
func TestRestoreOnAForeignInstall(t *testing.T) {
	env := paths.New(map[string]string{"HOME": t.TempDir(), "GOBIN": "/go/bin"}, paths.Posix(), nil)
	managed, manager := "/opt/homebrew/bin/agi", "Homebrew"
	if runtime.GOOS == "windows" {
		managed, manager = `C:\Users\u\scoop\apps\agent-config\current\agi.exe`, "Scoop"
	}
	for exe, want := range map[string]string{
		managed:          "agi was installed with " + manager + "; update it with: ",
		"/somewhere/agi": "cannot restore: no install receipt next to ",
	} {
		c := CheckRestore(Options{Executable: exe, Env: &env, Current: "0.34.0"})
		if c.Restorable || !strings.HasPrefix(c.Summary(), want) {
			t.Errorf("%s: %q", exe, c.Summary())
		}
		if slices.Contains([]bool{c.PackageManaged()}, strings.HasPrefix(want, "cannot")) {
			t.Errorf("%s: package managed = %v", exe, c.PackageManaged())
		}
	}
	if _, err := os.Stat(RestoreDir(env)); !os.IsNotExist(err) {
		t.Errorf("the check made a folder: %v", err)
	}
}
