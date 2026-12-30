package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/oldpages"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// movePages is `agi run plan move --pages`.
func movePages(cmd *cobra.Command, store planstore.Store, o oldpages.Options) error {
	if store.Repo == nil {
		return &ExitError{Code: ExitUsage, Err: &planrepo.NotConnectedError{Root: store.Info.Root}}
	}
	r, err := oldpages.Move(cmd.Context(), store.Repo, o)
	var none *oldpages.ProductError
	if errors.As(err, &none) {
		return &ExitError{Code: ExitUsage, Err: err}
	}
	if r == nil {
		return failure(err)
	}
	secret := errors.As(err, new(*planrepo.SecretError))
	if secret {
		err = fmt.Errorf("nothing was moved: %w. The names are those in the plan repo; the lines above say where each file comes from", err)
	}
	return errors.Join(sayMovedPages(cmd, store, r, o.DryRun, secret), err)
}

// sayMovedPages prints what a move of pages did. It fails when the plan repo does not have all that was to be moved,
// so exit code 0 means that it has.
func sayMovedPages(cmd *cobra.Command, store planstore.Store, r *oldpages.Report, dryRun, secret bool) error {
	plain := func(text string) string { return planstore.PlainText(planrepo.Redact(text), 0) } // names of people's files
	say := func(format string, args ...any) {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), format+"\n", args...)
	}
	if len(r.Products) == 0 && len(r.Sources) == 0 {
		say("no products and no sprint pages in %s", plain(r.File))
		return nil
	}
	would := func(done, dry string) string {
		if dryRun {
			return dry
		}
		return done
	}
	copied, missing := 0, 0
	for _, p := range r.Products {
		if p.Err != nil {
			missing++
			say("not added product %s: %s", plain(p.ID), plain(p.Err.Error()))
			continue
		}
		if len(p.Differs) > 0 {
			missing++
			say("not changed product %s: the plan repo has another %s, and agi does not write over it", plain(p.ID), strings.Join(p.Differs, " and "))
		}
		switch {
		case secret:
		case p.New:
			copied++
			say("%s product %s to %s", would("added", "would add"), plain(p.ID), planrepo.SettingsFile)
		case len(p.Set) > 0:
			copied++
			say("%s product %s: %s", would("completed", "would complete"), plain(p.ID), strings.Join(p.Set, " and "))
		case len(p.Differs) == 0:
			say("already there product %s", plain(p.ID))
		}
	}
	if len(r.Dropped) > 0 {
		say("not moved, since a plan repo has no such setting: %s", plain(strings.Join(r.Dropped, ", ")))
	}
	for _, s := range r.Sources {
		if s.Err != nil {
			missing++
			say("not read %s: %s", plain(s.What), plain(s.Err.Error()))
			continue
		}
		git := "not a git checkout"
		if s.Git != "" {
			git = s.Git
		}
		say("%s: taken as they are in %s (%s)", plain(s.What), plain(s.Dir), plain(git))
		if len(s.Extra) > 0 {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: not copied, since they are not pages: %s\n", plain(s.What), someFiles(s.Extra))
		}
	}
	for _, p := range r.Pages {
		switch name := plain(p.Name); p.State {
		case oldpages.Copied:
			copied++
			say("%s %s", would("copied", "would copy"), name)
		case oldpages.There:
			later := ""
			if p.Later {
				later = ", with later changes"
			}
			say("already there %s%s", name, later)
		case oldpages.LeftOut:
			say("left out %s: %s", name, plain(p.Why.Error()))
		case oldpages.Failed:
			missing++
			say("not copied %s from %s: %s", name, plain(p.From), plain(p.Why.Error()))
		}
	}
	switch {
	case dryRun:
		say("This was a dry run: nothing was changed. It looked at the plan repo as this machine fetched it last.")
	case copied > 0:
		say("%s and the folders in it were not changed. In a connected repository agi uses the pages in the plan repo %s.", plain(r.File), store.Repo.Key)
	}
	if missing > 0 {
		return fmt.Errorf("the plan repo does not have everything of %s; see the lines that start with \"not\"", plain(r.File))
	}
	return nil
}
