package plansettings

import (
	"testing"
)

func TestResolvePlanRepo(t *testing.T) {
	const pointer = `{"planRepo":{"remote":"git@github.com:team/plans.git","product":"yoomi"}}`
	root := t.TempDir()
	path := writeLayer(t, root, RepoFile, pointer)
	s, err := Resolve(Layers{RepoRoot: root, MainCheckout: root})
	if err != nil {
		t.Fatal(err)
	}
	if s.PlanRepoRemote != "git@github.com:team/plans.git" || s.PlanRepoProduct != "yoomi" || s.Tracking != TrackingLocal {
		t.Errorf("got %+v", s)
	}
	checkSources(t, s.Sources, map[string]string{"planRepo": path})

	personal := writeLayer(t, root, PersonalFile, pointer)
	_, err = Resolve(Layers{RepoRoot: root, MainCheckout: root})
	mustContain(t, err, personal, "planRepo: set it in the committed .plans/settings.json only")
}
