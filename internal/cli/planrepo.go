package cli

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/plansettings"
	"github.com/elvisgastelum/agent-config/internal/planstore"
	"github.com/elvisgastelum/agent-config/internal/products"
	"github.com/elvisgastelum/agent-config/internal/provider"
)

// planRepoCommand is the name of the parent of create, connect and allow-secret.
const planRepoCommand = "repo"

// askForRemote asks the person at the terminal whether to use a new remote, or whether a text is no secret. It is nil without a person, such as
// in an agent's shell, and there is no flag that answers for them. Tests replace it.
var askForRemote = func() planrepo.Ask {
	return planrepo.AskInTerminal(os.Stdin, os.Stderr, paths.FromOS().Environ())
}

// newPlanRepoCommand is `agi run plan repo`, the parent of create, connect and allow-secret.
func newPlanRepoCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   planRepoCommand,
		Short: "create the plan repo of a team, or connect this repository to it",
		Args:  cobra.ArbitraryArgs,
		RunE: func(*cobra.Command, []string) error {
			return usageErrorf("agi run plan repo needs create, connect or allow-secret")
		},
	}
	cmd.AddCommand(newPlanRepoCreateCommand(), newPlanRepoConnectCommand(), newPlanRepoAllowSecretCommand())
	return cmd
}

// newPlanRepoCreateCommand is `agi run plan repo create`.
func newPlanRepoCreateCommand() *cobra.Command {
	var productFlags, hostFlags []string
	cmd := &cobra.Command{
		Use:   "create <remote> --product <id>[=<name>]",
		Short: "turn an empty git remote into a plan repo",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return usageErrorf("agi run plan repo create needs the URL of one empty git repository")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			remote := args[0]
			host := paths.FromOS()
			clone, err := planrepo.At(host.DataDir(), remote)
			if err != nil {
				return &ExitError{Code: ExitUsage, Err: err}
			}
			settings, err := newPlanRepoSettings(clone.Key, productFlags, hostFlags)
			if err != nil {
				return err
			}
			// Before a message can repeat the command.
			if err := clone.CheckWrite(clone.Root, map[string][]byte{planrepo.SettingsFile: settings}, nil); err != nil {
				return err
			}
			if planning, known := planningRun(host); planning || !known {
				return errors.New("planning is on in this session, or agi cannot tell, and planning pushes nothing: create the plan repo after planning, or in a terminal of your own")
			}
			opened, err := clone.Create(cmd.Context(), settings, askForRemote(), planRepoLimit(cmd, host))
			if err != nil {
				return sameCommand(cmd, args, err)
			}
			warnPlanRepo(cmd, opened.Notes)
			out := cmd.OutOrStdout()
			if opened.Created {
				_, _ = fmt.Fprintf(out, "Created the plan repo %s with %s, and agi's clone of it on this machine.\n", clone.Key, planrepo.SettingsFile)
				_, _ = fmt.Fprintf(out, "Protect its default branch against force pushes and deletion, and let your team push to it.\n")
			} else {
				_, _ = fmt.Fprintf(out, "%s is a plan repo already; nothing in it was changed. The --product and --host values were not used.\n", clone.Key)
			}
			_, _ = fmt.Fprintf(out, "Products: %s\n", productList(opened.Settings.Products))
			at, _, _ := strings.Cut(clone.Key, "/")
			warnHost(cmd, opened.Settings, at)
			_, _ = fmt.Fprintf(out, "Next, in each code repository: %s %s --product <id>\n", planrepo.ConnectCommand, remote)
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&productFlags, "product", nil, "a product of the team: its id, or <id>=<name> (repeatable)")
	cmd.Flags().StringArrayVar(&hostFlags, "host", nil, "the kind of a git server: <host>=github, gitlab, gitea or git (repeatable)")
	return cmd
}

// newPlanRepoSettings is the settings file that the flags of create ask for, for the plan repo key.
func newPlanRepoSettings(key string, productFlags, hostFlags []string) ([]byte, error) {
	if len(productFlags) == 0 {
		return nil, usageErrorf("name at least one product of your team with --product <id> or --product \"<id>=<name>\"")
	}
	var list []planrepo.Product
	for _, v := range productFlags {
		id, name, _ := strings.Cut(v, "=")
		list = append(list, planrepo.Product{ID: strings.TrimSpace(id), Name: strings.TrimSpace(name)})
	}
	hosts := map[string]planrepo.Provider{}
	for _, v := range hostFlags {
		host, kind, ok := strings.Cut(v, "=")
		if _, twice := hosts[host]; !ok || twice {
			return nil, usageErrorf("--host %q: give each host once, as <host>=github, gitlab, gitea or git", v)
		}
		hosts[host] = planrepo.Provider(kind)
	}
	if _, set := hosts[gitlabHost]; !set && strings.HasPrefix(key, gitlabHost+"/") {
		hosts[gitlabHost] = planrepo.ProviderGitLab
	}
	data, err := planrepo.NewSettings(list, hosts)
	if err != nil {
		return nil, &ExitError{Code: ExitUsage, Err: err}
	}
	return data, nil
}

// newPlanRepoConnectCommand is `agi run plan repo connect`.
func newPlanRepoConnectCommand() *cobra.Command {
	var product, project string
	cmd := &cobra.Command{
		Use:   "connect [<remote>] [--product <id>]",
		Short: "connect this repository to a plan repo",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 1 {
				return usageErrorf("agi run plan repo connect takes the URL of one plan repo")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			host := paths.FromOS()
			info, err := codeRepo(host.DataDir(), cmp.Or(project, "."))
			if err != nil {
				return err
			}
			want := plansettings.PlanRepo{Product: product}
			if len(args) == 1 {
				if want.Remote = args[0]; products.ValidatePlanRemote(want.Remote) != nil {
					_, err := planrepo.At(host.DataDir(), want.Remote)
					return &ExitError{Code: ExitUsage, Err: err}
				}
			}
			have, err := plansettings.CheckConnect(info, want)
			if err != nil {
				return err
			}
			want.Remote, want.Product = cmp.Or(want.Remote, have.Remote), cmp.Or(want.Product, have.Product)
			if want.Remote == "" {
				return &ExitError{Code: ExitUsage, Err: &planrepo.NotConnectedError{Root: info.Root}}
			}
			clone, err := planrepo.At(host.DataDir(), want.Remote)
			if err != nil {
				return err
			}
			opened, err := clone.Open(cmd.Context(), askForRemote(), planRepoLimit(cmd, host))
			if err != nil {
				return sameCommand(cmd, args, err)
			}
			warnPlanRepo(cmd, opened.Notes)
			if want.Product, err = opened.PickProduct(want.Product); err != nil {
				return err
			}
			path, changed, err := plansettings.Connect(info, want)
			if err != nil {
				return err
			}
			return connected(cmd, info, opened, want.Product, path, changed)
		},
	}
	cmd.Flags().StringVar(&product, "product", "", "the id of this repository's product in the plan repo")
	cmd.Flags().StringVar(&project, "project", "", "a folder of the repository (default: the current one)")
	return cmd
}

// codeRepo finds the repository to connect, which must not be a plan repo itself.
func codeRepo(dataDir, dir string) (gitroot.Info, error) {
	info, err := gitroot.Resolve(dir)
	if err != nil {
		return info, err
	}
	if err := planstore.NotManaged(dataDir, info.Root); err != nil {
		return info, err
	}
	if _, err := os.Lstat(filepath.Join(info.Root, planrepo.SettingsFile)); err == nil {
		return info, fmt.Errorf("%s is a plan repo itself, as it holds %s; run this in a code repository", info.Root, planrepo.SettingsFile)
	}
	return info, nil
}

// connected says what connect did and what the person has to do next. agi never commits in a code repository.
func connected(cmd *cobra.Command, info gitroot.Info, opened planrepo.Opened, product, path string, changed bool) error {
	out := cmd.OutOrStdout()
	if changed {
		_, _ = fmt.Fprintf(out, "Connected this repository to the plan repo %s as the product %s, in %s.\n", opened.Clone.Key, product, path)
	} else {
		_, _ = fmt.Fprintf(out, "This repository is connected to the plan repo %s as the product %s; %s was not changed.\n", opened.Clone.Key, product, path)
	}
	file := filepath.ToSlash(filepath.Join(plansettings.Dir, plansettings.RepoFile))
	state, err := fileState(cmd, info.Root, file)
	if err != nil {
		return err
	}
	if state != "" {
		if strings.HasPrefix(state, "!!") {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: git ignores %s, so your team does not get it: change the ignore rule, or add the file with git add -f\n", file)
		}
		_, _ = fmt.Fprintf(out, "Commit %s and merge it into the default branch; agi does not commit it. Every branch without it is not connected.\n", file)
		_, _ = fmt.Fprintln(out, "agi v0.36.0 and older cannot read a settings file with planRepo: update agi on every machine and in CI first.")
	}
	origin, err := planstore.OriginOf(cmd.Context(), info.Root)
	if err != nil {
		return err
	}
	if origin.Actor == "" {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %v\n", planstore.ErrNoActor)
	}
	at, _, _ := strings.Cut(origin.Repo, "/")
	warnHost(cmd, opened.Settings, at)
	return nil
}

// fileState is what git status says about one file of the repository at root: "" when it is committed as it is.
func fileState(cmd *cobra.Command, root, file string) (string, error) {
	out, err := provider.ExecRunner{}.Run(cmd.Context(), root, "git", "status", "--porcelain", "--ignored", "--untracked-files=all", "--", file)
	return string(out), err
}

// The hosts that need no question about their kind.
const (
	githubHost = "github.com"
	gitlabHost = "gitlab.com"
)

// warnHost says what a host needs that the plan repo does not list; agi reads its pull requests as those of GitHub.
func warnHost(cmd *cobra.Command, s planrepo.Settings, host string) {
	if _, listed := s.Hosts[host]; listed || host == "" || host == githubHost {
		return
	}
	kind := "gitlab, gitea or git"
	if host == gitlabHost {
		kind = string(planrepo.ProviderGitLab)
	}
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: the plan repo does not say which kind of git server %s is, so agi reads its pull requests with gh, the tool of GitHub. If it is another kind, add %q: %q to hosts in %s, in your own clone of the plan repo, and push that\n",
		host, host, kind, planrepo.SettingsFile)
}

func productList(list []planrepo.Product) string {
	var ids []string
	for _, p := range list {
		ids = append(ids, p.ID)
	}
	return cmp.Or(strings.Join(ids, ", "), "none")
}

func warnPlanRepo(cmd *cobra.Command, notes []string) {
	for _, note := range notes {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", strings.ReplaceAll(planrepo.Redact(note), "\n", " "))
	}
}

// planRepoLimit is how long the commands wait for the remote of a clone that is there already.
func planRepoLimit(cmd *cobra.Command, host paths.Paths) time.Duration {
	limit, err := syncLimit(host.Setting(syncSecondsSetting))
	if err != nil {
		warnPlanRepo(cmd, []string{err.Error()})
	}
	return limit
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// sameCommand makes the error about a remote that nobody confirmed name this very command, which the person then
// runs in a terminal.
func sameCommand(cmd *cobra.Command, args []string, err error) error {
	var unconfirmed *planrepo.UnconfirmedError
	if !errors.As(err, &unconfirmed) {
		return err
	}
	words := append(strings.Fields(cmd.CommandPath()), args...)
	cmd.Flags().Visit(func(f *pflag.Flag) {
		values := []string{f.Value.String()}
		if list, ok := f.Value.(pflag.SliceValue); ok {
			values = list.GetSlice()
		}
		for _, v := range values {
			words = append(words, "--"+f.Name, v)
		}
	})
	for i, w := range words {
		if !plainWord.MatchString(w) {
			words[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
		}
	}
	unconfirmed.Command = strings.Join(words, " ")
	return err
}

// newPlanRepoAllowSecretCommand is `agi run plan repo allow-secret <file>`: a person says that what the secret
// scan found in a file is no secret.
func newPlanRepoAllowSecretCommand() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "allow-secret <file>",
		Short: "allow what the secret scan of the plan repo wrongly takes for a secret in a file",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return usageErrorf("agi run plan repo allow-secret needs one file")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openPlanStore(cmd, project)
			if err != nil {
				return err
			}
			if store.Repo == nil {
				return usageErrorf("this repository is not connected to a plan repo; the secret scan runs only there")
			}
			n, err := store.Repo.AllowSecrets(cmd.Context(), args[0], askForRemote())
			if err != nil {
				return err
			}
			if n == 0 {
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), "nothing to allow: the secret scan does not stop this file")
				return nil
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "allowed on this machine: %d. The next agi command goes on with the sync\n", n)
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "project directory (default: the current directory)")
	return cmd
}
