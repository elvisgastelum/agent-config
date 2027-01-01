package cli

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/items/design"
)

// globalOption is one entry of the options table the TS CLI hands to util.parseArgs.
type globalOption struct {
	name     string
	short    string
	str      bool
	multiple bool
}

// globalOptions mirrors the parseArgs options of main() in cli.ts, in order.
var globalOptions = buildGlobalOptions()

func buildGlobalOptions() []globalOption {
	opts := []globalOption{
		{name: "runtime", str: true, multiple: true},
		{name: "component", str: true, multiple: true},
		{name: "model", str: true, multiple: true},
		{name: "effort", str: true, multiple: true},
		// Removed: still parsed, so that install can say so (app.CheckCatalogFlags).
		{name: app.RemovedReviewFlag, str: true, multiple: true},
		{name: "min-lines", str: true},
		{name: "project", str: true},
		{name: "url", str: true},
		{name: "tracking", str: true},
		{name: "name", str: true},
		{name: "prd-path", str: true},
		{name: "prd-remote", str: true},
		{name: "url-template", str: true},
		{name: "saas-default", str: true},
		{name: "path", str: true},
		{name: "remote", str: true},
	}
	for _, f := range design.Flags() {
		opts = append(opts, globalOption{name: f, str: true})
	}
	return append(opts,
		globalOption{name: "tier", str: true},
		globalOption{name: "cwd", str: true},
		globalOption{name: "no-climb"},
		globalOption{name: "timeout", str: true},
		globalOption{name: "max-time", str: true},
		globalOption{name: "verify", str: true},
		globalOption{name: "binary", str: true},
		globalOption{name: "password-stdin"},
		globalOption{name: "password-file", str: true},
		globalOption{name: "channel", str: true},
		globalOption{name: "line", str: true},
		globalOption{name: "branch", str: true},
		globalOption{name: "checkout", str: true},
		globalOption{name: "pre"},
		globalOption{name: "stable"},
		globalOption{name: "restore"},
		globalOption{name: "yes", short: "y"},
		globalOption{name: "dry-run"},
		globalOption{name: "force"},
		globalOption{name: "json"},
		globalOption{name: "version", short: "v"},
		globalOption{name: "help", short: "h"},
	)
}

// registerGlobalFlags registers every global option on cmd, hidden.
func registerGlobalFlags(cmd *cobra.Command) {
	fs := cmd.Flags()
	fs.SortFlags = false
	for _, o := range globalOptions {
		switch {
		case o.str && o.multiple:
			fs.StringArrayP(o.name, o.short, nil, "")
		case o.str:
			fs.StringP(o.name, o.short, "", "")
		default:
			strictBool(fs, o.name, o.short)
		}
		if slices.Contains(delegateOnlyFlags, o.name) || slices.Contains(fixOnlyFlags, o.name) ||
			slices.Contains(updateOnlyFlags, o.name) || o.name == app.RemovedReviewFlag || o.name == "version" || o.name == "help" {
			_ = fs.MarkHidden(o.name)
		}
	}
}

func findLong(name string) *globalOption {
	for i := range globalOptions {
		if globalOptions[i].name == name {
			return &globalOptions[i]
		}
	}
	return nil
}

func findShort(c string) *globalOption {
	for i := range globalOptions {
		if globalOptions[i].short == c {
			return &globalOptions[i]
		}
	}
	return nil
}

// renamedDesignFlag is the --design-<x> flag that the removed --figma-<x> spelling raw now is.
func renamedDesignFlag(raw string) (string, bool) {
	rest, ok := strings.CutPrefix(raw, "--figma-")
	name := design.FlagPrefix + rest
	return "--" + name, ok && findLong(name) != nil
}

// checkParseArgs reproduces the strict-mode errors of Node's util.parseArgs with
// allowPositionals, and returns the positionals when the arguments are valid.
func checkParseArgs(args []string) (positionals []string, err error) {
	type token struct {
		raw    string
		opt    *globalOption
		value  string
		hasVal bool
		inline bool
	}
	var tokens []token
	args = slices.Clone(args)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			positionals = append(positionals, args[i+1:]...)
			i = len(args)
		case strings.HasPrefix(arg, "--"):
			name, val, inline := arg[2:], "", false
			// Node only splits at an "=" with index 3 or more, so "--=x" is one unknown option.
			if idx := strings.Index(arg, "="); idx >= 3 {
				name, val, inline = arg[2:idx], arg[idx+1:], true
			}
			t := token{raw: "--" + name, opt: findLong(name)}
			if inline {
				t.value, t.hasVal, t.inline = val, true, true
			} else if t.opt != nil && t.opt.str && i+1 < len(args) {
				i++
				t.value, t.hasVal = args[i], true
			}
			tokens = append(tokens, t)
		case len(arg) > 1 && arg[0] == '-':
			_, size := utf8.DecodeRuneInString(arg[1:])
			first := findShort(arg[1 : 1+size])
			if len(arg) == 1+size {
				t := token{raw: arg, opt: first}
				if first != nil && first.str && i+1 < len(args) {
					i++
					t.value, t.hasVal = args[i], true
				}
				tokens = append(tokens, t)
			} else if first != nil && first.str {
				tokens = append(tokens, token{raw: arg[:1+size], opt: first, value: arg[1+size:], hasVal: true, inline: true})
			} else {
				for j := 1; j < len(arg); {
					_, w := utf8.DecodeRuneInString(arg[j:])
					c := arg[j : j+w]
					j += w
					o := findShort(c)
					t := token{raw: "-" + c, opt: o}
					if o != nil && o.str {
						if j < len(arg) {
							t.value, t.hasVal, t.inline = arg[j:], true, true
							tokens = append(tokens, t)
							break
						}
						if i+1 < len(args) {
							i++
							t.value, t.hasVal = args[i], true
						}
					}
					tokens = append(tokens, t)
				}
			}
		default:
			positionals = append(positionals, arg)
		}
	}
	fail := func(msg string) error { return usageErrorf("%s\n%s", msg, parseArgsHint) }
	for _, t := range tokens {
		switch {
		case t.opt == nil:
			if repl, ok := renamedDesignFlag(t.raw); ok {
				return nil, fail(fmt.Sprintf("Unknown option '%s': it is now '%s'.", t.raw, repl))
			}
			return nil, fail(fmt.Sprintf(`Unknown option '%s'. To specify a positional argument starting with a '-', place it at the end of the command after '--', as in '-- "%s"`, t.raw, t.raw))
		case t.opt.str && !t.hasVal:
			return nil, fail(fmt.Sprintf("Option '%s <value>' argument missing", t.raw))
		case t.opt.str && !t.inline && len(t.value) > 1 && t.value[0] == '-':
			example := fmt.Sprintf("'%s=-XYZ'", t.raw)
			if !strings.HasPrefix(t.raw, "--") {
				example = fmt.Sprintf("'--%s=-XYZ' or '%s-XYZ'", t.opt.name, t.raw)
			}
			return nil, fail(fmt.Sprintf("Option '%s' argument is ambiguous.\nDid you forget to specify the option argument for '%s'?\nTo specify an option argument starting with a dash use %s.", t.raw, t.raw, example))
		case !t.opt.str && t.hasVal:
			usage := "--" + t.opt.name
			if t.opt.short != "" {
				usage = "-" + t.opt.short + ", " + usage
			}
			return nil, fail(fmt.Sprintf("Option '%s' does not take an argument", usage))
		}
	}
	return positionals, nil
}
