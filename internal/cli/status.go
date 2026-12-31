package cli

import (
	"strconv"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/jsonc"
)

func init() {
	register("status", registration{
		build: newStatusCommand,
		usage: []usageLine{
			{form: "status", text: "list what agent-config installed and whether it changed"},
		},
		flags: flagSection(flagJSON, flagsGlobal),
	})
}

func newStatusCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:  "status",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			asJSON, err := jsonFlag(cmd)
			if err != nil {
				return err
			}
			a := newApp(cmd)
			entries, err := a.Status()
			if err != nil {
				return err
			}
			unknown, err := a.UnknownItems()
			if err != nil {
				return err
			}
			text := app.StatusText(entries, unknown, a.Tildify)
			list := []*jsonc.Value{}
			for _, e := range entries {
				v := e.Record.JSON()
				// Like TS {...record, state}: a state member the record kept is overwritten in place.
				state := jsonc.NewString(string(e.State))
				replaced := false
				for i := range v.Members {
					if v.Members[i].Key == "state" {
						v.Members[i].Value = state
						replaced = true
					}
				}
				if !replaced {
					v.Members = append(v.Members, jsonc.Member{Key: "state", Value: state})
				}
				list = append(list, v)
			}
			data := withUnknownItems(jsonc.NewObject(jsonc.Member{Key: "entries", Value: jsonc.NewArray(list...)}), unknown)
			return writeOut(cmd.OutOrStdout(), asJSON, data, text)
		},
	}
	useGlobalFlags(cmd)
	return cmd
}

// withUnknownItems adds the installed items this version does not have to data, as
// "unknownItems"; without any, data stays as it was.
func withUnknownItems(data *jsonc.Value, unknown []app.UnknownItem) *jsonc.Value {
	if len(unknown) == 0 {
		return data
	}
	list := make([]*jsonc.Value, len(unknown))
	for i, u := range unknown {
		ms := []jsonc.Member{member("item", jsonc.NewString(u.Item))}
		scope := "user"
		if u.Project != "" {
			scope = "project"
			ms = append(ms, member("project", jsonc.NewString(u.Project)))
		}
		runtimes := make([]*jsonc.Value, len(u.Runtimes))
		for j, r := range u.Runtimes {
			runtimes[j] = jsonc.NewString(string(r))
		}
		list[i] = jsonc.NewObject(append(ms,
			member("runtimes", jsonc.NewArray(runtimes...)),
			member("scope", jsonc.NewString(scope)),
			member("files", jsonc.NewNumber(strconv.Itoa(u.Files))),
		)...)
	}
	data.Members = append(data.Members, member("unknownItems", jsonc.NewArray(list...)))
	return data
}
