package plansettings

import (
	"errors"
	"fmt"
	"os"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/products"
)

// PlanRepo is the plan repo that a repository names, and its product there. Both are empty, or none.
type PlanRepo struct{ Remote, Product string }

// ConnectedError means that a repository names another plan repo or product than the one to connect it to.
type ConnectedError struct {
	Path string
	Have PlanRepo
}

func (e *ConnectedError) Error() string {
	return fmt.Sprintf("this repository is connected to the plan repo %s as the product %s already, and agi changed nothing. To move it, change %s in %s by hand and commit that; the plans in the old plan repo stay there",
		e.Have.Remote, e.Have.Product, config.PlanRepoKey, e.Path)
}

// team reads the committed layer file of info; a missing one holds no settings.
func team(info gitroot.Info) (ps config.PlanSettings, path string, err error) {
	path, err = PathFor(info, ScopeTeam)
	if err != nil {
		return ps, "", err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ps, path, nil
	}
	if err == nil {
		ps, err = ParseLayer(ScopeTeam, data)
	}
	if err != nil {
		return config.PlanSettings{}, path, fmt.Errorf("%s: %w", path, err)
	}
	return ps, path, nil
}

// TeamTracking is the tracking that the committed settings of the checkout at root name, "" for none.
func TeamTracking(root string) (string, error) {
	ps, _, err := team(gitroot.Info{Root: root})
	return ps.Tracking, err
}

// CheckConnect returns the plan repo that the committed settings of the repository name. It fails with a
// *ConnectedError when that is another one than want, whose empty fields match everything. Two URLs of one
// repository are the same plan repo.
func CheckConnect(info gitroot.Info, want PlanRepo) (PlanRepo, error) {
	ps, path, err := team(info)
	if err != nil {
		return PlanRepo{}, err
	}
	have := PlanRepo{Remote: ps.PlanRepoRemote, Product: ps.PlanRepoProduct}
	if have.Remote != "" && (want.Remote != "" && !products.SameRemote(have.Remote, want.Remote) || want.Product != "" && want.Product != have.Product) {
		return have, &ConnectedError{Path: path, Have: have}
	}
	return have, nil
}

// Connect names the plan repo to in the committed settings file of the repository and keeps the other settings.
// It writes nothing when the file names it already.
func Connect(info gitroot.Info, to PlanRepo) (path string, changed bool, err error) {
	have, err := CheckConnect(info, to)
	if err != nil {
		return "", false, err
	}
	ps, path, err := team(info)
	if err != nil || have.Remote != "" {
		return path, false, err
	}
	ps.PlanRepoRemote, ps.PlanRepoProduct = to.Remote, to.Product
	path, err = SaveTo(info, ScopeTeam, ps)
	return path, err == nil, err
}
