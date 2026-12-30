package plansettings

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
)

const planRemote = "https://git.example.com/team/plans.git"

// connectRepo gives a repository whose committed settings hold text, or no settings file when text is "".
func connectRepo(t *testing.T, text string) (gitroot.Info, string) {
	t.Helper()
	repo := mkRepo(t, gitEnv(t), "repo")
	info, err := gitroot.Resolve(repo)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(info.Root, ".plans", "settings.json")
	if text != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return info, path
}

func TestConnect(t *testing.T) {
	info, path := connectRepo(t, "")
	want := PlanRepo{Remote: planRemote, Product: "web"}
	if have, err := CheckConnect(info, want); err != nil || have != (PlanRepo{}) || exists(path) {
		t.Fatalf("CheckConnect: %+v, %v", have, err)
	}
	got, changed, err := Connect(info, want)
	if err != nil || !changed || got != path {
		t.Fatalf("Connect: %q, %v, %v", got, changed, err)
	}
	if have, err := CheckConnect(info, PlanRepo{}); err != nil || have != want {
		t.Errorf("CheckConnect: %+v, %v", have, err)
	}
}

func TestConnectKeepsOtherSettings(t *testing.T) {
	info, path := connectRepo(t, `{"tracking": "kaneo", "kaneo": {"url": "https://k.example", "project": "RIG"}}`)
	if _, changed, err := Connect(info, PlanRepo{Remote: planRemote, Product: "web"}); err != nil || !changed {
		t.Fatalf("Connect: %v, %v", changed, err)
	}
	want := string(Marshal(config.PlanSettings{Tracking: "kaneo", KaneoURL: "https://k.example", KaneoProject: "RIG", PlanRepoRemote: planRemote, PlanRepoProduct: "web"}))
	if got := readFile(t, path); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestConnectNamedAlready: a file that names the plan repo is not written, and another one is refused.
func TestConnectNamedAlready(t *testing.T) {
	text := `{"planRepo": {"remote": "` + planRemote + `", "product": "web"}}`
	info, path := connectRepo(t, text)
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	unchanged := func() {
		t.Helper()
		st, err := os.Stat(path)
		if err != nil || !st.ModTime().Equal(old) || readFile(t, path) != text {
			t.Errorf("the file was written: %v", err)
		}
	}
	for _, to := range []PlanRepo{
		{Remote: planRemote, Product: "web"},
		{Remote: "https://git.example.com/team/plans", Product: "web"},
		{Remote: "git@git.example.com:team/plans.git"},
		{},
	} {
		got, changed, err := Connect(info, to)
		if err != nil || changed || got != path {
			t.Errorf("%+v: %q, %v, %v", to, got, changed, err)
		}
		unchanged()
	}
	for _, to := range []PlanRepo{
		{Remote: planRemote, Product: "api"},
		{Remote: "https://git.example.com/team/other.git", Product: "web"},
	} {
		_, changed, err := Connect(info, to)
		var connected *ConnectedError
		if !errors.As(err, &connected) || changed || connected.Have != (PlanRepo{Remote: planRemote, Product: "web"}) {
			t.Errorf("%+v: %v, %v", to, changed, err)
		}
		mustContain(t, err, "connected to the plan repo", path)
		unchanged()
	}
}

func TestConnectInvalidFile(t *testing.T) {
	const text = `{"tracking": "svn"}`
	info, path := connectRepo(t, text)
	_, changed, err := Connect(info, PlanRepo{Remote: planRemote, Product: "web"})
	mustContain(t, err, path, "tracking")
	if changed || readFile(t, path) != text {
		t.Errorf("an invalid file was changed: %q", readFile(t, path))
	}
}
