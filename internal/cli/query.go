package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

func init() {
	register("query", registration{
		build:   newQueryCommand,
		ownArgs: true,
		usage: []usageLine{
			{form: `query [--plan <name>] [--json] "<SQL>"`, text: "run one SQL statement on a plan: reads print a table (--json:\n" +
				"an array of objects); INSERT, UPDATE, DELETE and REPLACE commit\n" +
				"in one checked transaction and write the JSON plan (--project\n" +
				"<dir>; put SQL that starts with - after --)"},
		},
	})
}

// newQueryCommand is `agi run query`: run one SQL statement on a plan: a JSON plan through its engine,
// which writes the changes back to the JSON files, or a SQLite-only plan's store. It parses its
// own flags with no preflight (see NewRootCommand).
func newQueryCommand() *cobra.Command {
	var plan, project string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "query [--plan <name>] [--json] \"<SQL>\"",
		Short: "run one SQL statement on a plan",
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.ExactArgs(1)(cmd, args); err != nil {
				return &ExitError{Code: ExitUsage, Err: err}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			store, p, err := resolvePlan(cmd, project, plan)
			if err != nil {
				return err
			}
			if p.Format == planstore.FormatSQLite {
				p = migrateForQuery(cmd, store.Info, p)
			}
			res, err := planstore.Query(cmd.Context(), p, args[0], planstore.Options{})
			if err != nil {
				var refused *planstore.RefusedError
				if errors.As(err, &refused) {
					return &ExitError{Code: ExitUsage, Err: err}
				}
				return err
			}
			warnSetAside(cmd, p, res.SetAside)
			if asJSON {
				return renderJSON(cmd.OutOrStdout(), res)
			}
			return renderTable(cmd.OutOrStdout(), res)
		},
	}
	addPlanFlags(cmd, &plan, &project)
	cmd.Flags().BoolVar(&asJSON, "json", false, "print rows as an array of objects")
	return cmd
}

// setAsideShown is how many entries warnSetAside prints one by one.
const setAsideShown = 5

// warnSetAside prints on stderr what the plan p was read without: one line per entry, and a count
// for the entries after the first setAsideShown. Stdout and the exit code stay as they are.
func warnSetAside(cmd *cobra.Command, p planstore.Plan, aside []planstore.SetAside) {
	w, id := cmd.ErrOrStderr(), planstore.PlainText(p.ID, 0) // the ID is made of directory names
	for i, s := range aside {
		if i == setAsideShown {
			_, _ = fmt.Fprintf(w, "warning: plan %s: and %d more\n", id, len(aside)-i)
			return
		}
		_, _ = fmt.Fprintf(w, "warning: plan %s: %s\n", id, s)
	}
}

// renderTable prints a result as left-aligned columns separated by two spaces, then the
// change count of a write.
func renderTable(w io.Writer, res planstore.Result) error {
	var b strings.Builder
	if len(res.Columns) > 0 {
		cells := make([][]string, 0, len(res.Rows)+1)
		cells = append(cells, res.Columns)
		for _, row := range res.Rows {
			line := make([]string, len(res.Columns))
			for i := range line {
				if i < len(row) {
					line[i] = tableCell(row[i])
				}
			}
			cells = append(cells, line)
		}
		width := make([]int, len(res.Columns))
		for _, line := range cells {
			for i, c := range line {
				width[i] = max(width[i], utf8.RuneCountInString(c))
			}
		}
		dashes := make([]string, len(width))
		for i, n := range width {
			dashes[i] = strings.Repeat("-", n)
		}
		writeLine := func(line []string) {
			var l strings.Builder
			for i, c := range line {
				if i > 0 {
					l.WriteString("  ")
				}
				l.WriteString(c)
				l.WriteString(strings.Repeat(" ", width[i]-utf8.RuneCountInString(c)))
			}
			b.WriteString(strings.TrimRight(l.String(), " "))
			b.WriteByte('\n')
		}
		writeLine(cells[0])
		writeLine(dashes)
		for _, line := range cells[1:] {
			writeLine(line)
		}
	}
	if res.Write {
		noun := "rows"
		if res.Changes == 1 {
			noun = "row"
		}
		fmt.Fprintf(&b, "changed %d %s\n", res.Changes, noun)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func tableCell(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case string:
		return escapeCell(x)
	}
	return fmt.Sprint(v)
}

// escapeCell writes \n, \r and \t as two-character escapes and every other control character
// as \xNN, so a value cannot break the table or drive the terminal.
func escapeCell(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// orderedObject is a JSON object whose keys keep the column order.
type orderedObject struct {
	keys   []string
	values []json.RawMessage
}

func (o orderedObject) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, err := marshalPlain(k)
		if err != nil {
			return nil, err
		}
		b.Write(kb)
		b.WriteByte(':')
		b.Write(o.values[i])
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// marshalPlain encodes v without HTML escaping and without the trailing newline.
func marshalPlain(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

func jsonValue(v any) (json.RawMessage, error) {
	switch x := v.(type) {
	case nil:
		return json.RawMessage("null"), nil
	case int64:
		return json.RawMessage(strconv.FormatInt(x, 10)), nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return json.RawMessage("null"), nil
		}
		return json.RawMessage(strconv.FormatFloat(x, 'g', -1, 64)), nil
	case string:
		return marshalPlain(x)
	}
	return nil, fmt.Errorf("query: unsupported value %T", v)
}

// renderJSON prints rows as an array of objects, or {"changes": N} for a write without columns.
func renderJSON(w io.Writer, res planstore.Result) error {
	var out any
	switch {
	case len(res.Columns) > 0:
		rows := make([]orderedObject, 0, len(res.Rows))
		for _, row := range res.Rows {
			o := orderedObject{keys: res.Columns, values: make([]json.RawMessage, len(res.Columns))}
			for i := range res.Columns {
				var v any
				if i < len(row) {
					v = row[i]
				}
				raw, err := jsonValue(v)
				if err != nil {
					return err
				}
				o.values[i] = raw
			}
			rows = append(rows, o)
		}
		out = rows
	case res.Write:
		out = orderedObject{keys: []string{"changes"}, values: []json.RawMessage{json.RawMessage(strconv.FormatInt(res.Changes, 10))}}
	default:
		out = []orderedObject{}
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

// autoImport turns on the migration of a SQLite-only plan on its first agi run query. Tests that
// exercise the SQLite backend itself turn it off.
var autoImport = true

// migrateForQuery imports the SQLite-only plan p into the checkout as a JSON plan before agi run query
// runs on it, and returns the plan to query: the JSON plan, or p when the import is off or fails.
// A failed import changes nothing (ImportPlan writes all or nothing), so the query still runs on
// the SQLite store, with a hint saying why it was not migrated.
func migrateForQuery(cmd *cobra.Command, info gitroot.Info, p planstore.Plan) planstore.Plan {
	errw := cmd.ErrOrStderr()
	hint := fmt.Sprintf("run \"agi run plan import --plan %s\" to make it a JSON plan", p.ID)
	if !autoImport {
		_, _ = fmt.Fprintf(errw, "hint: plan %s is stored only as SQLite; %s\n", p.ID, hint)
		return p
	}
	rep, err := planstore.ImportPlan(cmd.Context(), info.Root, p)
	if err == nil {
		var next planstore.Plan
		if next, err = planstore.Resolve(info.Root, p.ID); err == nil && next.Format == planstore.FormatText {
			_, _ = fmt.Fprintf(errw, "note: migrated plan %s from SQLite to a JSON plan in %s (%d records); %s is its engine\n",
				p.ID, rep.Dir, rep.Records, rep.Engine)
			return next
		}
		if err == nil {
			err = fmt.Errorf("it still resolves as %s", next.Format)
		}
	}
	_, _ = fmt.Fprintf(errw, "hint: plan %s is stored only as SQLite and could not be migrated (%v); %s\n", p.ID, err, hint)
	return p
}
