package planstore

import (
	"context"
	"errors"
	"fmt"
	osexec "os/exec"
	"regexp"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/gitsafe"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/products"
)

// Origin is who made a change of a plan and from where. Every event and every decision written with
// Plan.FieldEvents records it. Anyone who can push can write any of it, so it is a claim to compare
// with the commit's author, and text from others when it is read.
type Origin struct {
	Actor   string // the person's handle, never an email address
	Repo    string // the code repo the change was made from, as products.RemoteKey: "host/path"; "" when it has none
	Session string // the id of the agent session that made it; "" outside one
}

// originFields are the keys of an Origin in an event, and its columns in the tables of the Kinds with
// Kind.Origin, in the order of Origin.values.
var originFields = [3]string{"actor", "repo", "session"}

func (o Origin) values() [3]string { return [3]string{o.Actor, o.Repo, o.Session} }

var (
	handlePattern = regexp.MustCompile(`^[A-Za-z0-9_](?:[A-Za-z0-9_.-]{0,62}[A-Za-z0-9_])?$`)
	// A T3 Code thread id has ":" and "%"; no slash or backslash, so a session is never a path.
	sessionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:%-]{0,199}$`)
)

// ActorKey is the git config key a person's handle is read from.
const ActorKey = "agi.actor"

// ErrNoActor means a write that must record who made it has no handle to record. The message never
// repeats a value that was refused, which may be an email address.
var ErrNoActor = errors.New("agi does not know your handle, which every change of this plan records; set the name you use on your git host with: git config --global " + ActorKey + " <handle> (letters, digits, \"-\", \"_\" and \".\"; never an email address)")

// ValidHandle reports whether v can be recorded as the actor of a change. An email address cannot.
func ValidHandle(v string) bool { return handlePattern.MatchString(v) }

// validRepo reports whether v is a repo as products.RemoteKey returns it, without credentials.
func validRepo(v string) bool {
	key, ok := products.RemoteKey("https://" + v)
	return ok && key == v && len(v) <= 512 && !strings.Contains(v, "@")
}

// validSession reports whether v is a session id: not a path or an email address, also not an
// escaped one.
func validSession(v string) bool {
	low := strings.ToLower(v)
	return sessionPattern.MatchString(v) &&
		!strings.Contains(low, "%2f") && !strings.Contains(low, "%5c") && !strings.Contains(low, "%40")
}

// clean is o without a repo or session that must not be recorded, and ErrNoActor without a valid
// actor.
func (o Origin) clean() (Origin, error) {
	if !ValidHandle(o.Actor) {
		return Origin{}, ErrNoActor
	}
	if !validRepo(o.Repo) {
		o.Repo = ""
	}
	if !validSession(o.Session) {
		o.Session = ""
	}
	return o, nil
}

// decodeOrigin reads the Origin of an event. A value agi would not write reads as missing: it must
// not take the plan down, and nobody should trust it.
func decodeOrigin(raw map[string]any) Origin {
	get := func(field string, valid func(string) bool) string {
		if s, ok := raw[field].(string); ok && valid(s) {
			return s
		}
		return ""
	}
	return Origin{
		Actor:   get("actor", ValidHandle),
		Repo:    get("repo", validRepo),
		Session: get("session", validSession),
	}
}

// OriginOf is the Origin of a change made from the code repo that dir is in.
//
// The actor is git's agi.actor, or git's user.name when that is a handle, as opposed to a full name.
// Git's user.email is never read. Without either the actor is empty, and Plan.Origin then refuses
// writes with ErrNoActor. The repo comes from the remote origin. The session is the first id among
// the variables of sessionVars.
func OriginOf(ctx context.Context, dir string) (Origin, error) {
	var o Origin
	actor, err := gitConfig(ctx, dir, ActorKey)
	if err != nil {
		return Origin{}, err
	}
	if actor == "" {
		// A set but invalid agi.actor is not replaced by another name: the write is refused.
		if actor, err = gitConfig(ctx, dir, "user.name"); err != nil {
			return Origin{}, err
		}
	}
	if ValidHandle(actor) {
		o.Actor = actor
	}
	// get-url, not the config value: an insteadOf shorthand such as "gh:team/app" names no host.
	url, err := gitLine(ctx, dir, "remote", "get-url", "origin")
	var exit *osexec.ExitError
	if err != nil && (ctx.Err() != nil || !errors.As(err, &exit)) {
		return Origin{}, err // git did not run; a failure of git means there is no such remote
	}
	if key, ok := products.RemoteKey(url); ok && validRepo(key) {
		o.Repo = key
	}
	environ := paths.FromOS().Environ()
	for _, name := range sessionVars {
		if id := lookup(environ, name); validSession(id) {
			o.Session = id
			break
		}
	}
	return o, nil
}

// sessionVars hold the id of the running agent session. T3 Code comes first: the ticket_sessions rows
// made inside it use its thread id.
var sessionVars = []string{"T3CODE_THREAD_ID", "CLAUDE_CODE_SESSION_ID", "CODEX_THREAD_ID"}

// lookup is the value of a variable in environ, "" when it is not set.
func lookup(environ []string, name string) string {
	for _, kv := range environ {
		if k, v, _ := strings.Cut(kv, "="); k == name {
			return v
		}
	}
	return ""
}

// gitConfig returns the value of a git config key as git sees it in dir, "" when it is not set.
func gitConfig(ctx context.Context, dir, key string) (string, error) {
	out, err := gitLine(ctx, dir, "config", "--get", key)
	var exit *osexec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", nil
	}
	return out, err
}

// gitLine runs git in dir and returns its trimmed output. The error leaves out what git printed,
// which may quote a config value: an email address or a token.
func gitLine(ctx context.Context, dir string, args ...string) (string, error) {
	fail := func(err error) (string, error) {
		return "", fmt.Errorf("planstore: git %s: %w", strings.Join(args, " "), err)
	}
	cmd, err := gitsafe.Command(ctx, "git", dir, args...)
	if err != nil {
		return fail(err)
	}
	for _, kv := range paths.FromOS().Environ() {
		name, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(name) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_CONFIG":
			continue // they name another repository
		}
		cmd.Env = append(cmd.Env, kv)
	}
	out, err := cmd.Output()
	if err != nil {
		return fail(err)
	}
	return strings.TrimSpace(string(out)), nil
}

// holdsOrigin reports whether a record of the Kind has one of its Kind.Origin columns.
func holdsOrigin(recs []record, k Kind) bool {
	return slices.ContainsFunc(recs, func(r record) bool {
		return r.kind.Table == k.Table && slices.ContainsFunc(k.Origin, func(c string) bool {
			_, ok := r.vals[c]
			return ok
		})
	})
}

// ensureOriginTables adds the missing Kind.Origin columns to every table and reports whether it added
// any. Only a plan with FieldEvents, or one whose records hold them, gets the columns: agi v0.36.0
// shares the engine of a plan in a code repo and would write them into its decision files, which no
// v0.36.0 can read.
func ensureOriginTables(ctx context.Context, q querier) (added bool, err error) {
	for _, k := range Kinds() {
		did, err := ensureOriginColumns(ctx, q, k)
		if err != nil {
			return false, err
		}
		added = added || did
	}
	return added, nil
}

func ensureOriginColumns(ctx context.Context, q querier, k Kind) (added bool, err error) {
	if len(k.Origin) == 0 {
		return false, nil
	}
	cols, err := tableColumns(ctx, q, k.Table)
	if err != nil {
		return false, fmt.Errorf("planstore: read %s: %w", k.Table, err)
	}
	if len(cols) == 0 {
		return false, nil
	}
	for _, c := range k.Origin {
		if slices.Contains(cols, c) {
			continue
		}
		if _, err := q.ExecContext(ctx, "ALTER TABLE "+quote(k.Table)+" ADD COLUMN "+quote(c)+" TEXT"); err != nil {
			return false, fmt.Errorf("planstore: add %s.%s: %w", k.Table, c, err)
		}
		added = true
	}
	return added, nil
}

// signRows sets the Kind.Origin columns of the rows a write to p added, whatever the write gave them:
// p.Origin for a row without a record file, and what its file holds for one that a tombstone had
// deleted (the event that restores it records who did that) or that INSERT OR REPLACE left without
// them. disk is the record files before the
// write and f what the events before it fold to. Without FieldEvents it does nothing.
func signRows(ctx context.Context, q querier, p Plan, disk map[string][]byte, f folded) error {
	if !p.FieldEvents {
		return nil
	}
	if _, err := ensureOriginTables(ctx, q); err != nil {
		return err
	}
	var recs []record
	if _, ok := disk[PlanJSON]; ok {
		var err error
		if recs, err = parseRecords(disk); err != nil {
			return err
		}
	}
	for _, k := range Kinds() {
		if len(k.Origin) == 0 {
			continue
		}
		base := map[string]record{}
		for _, r := range recs {
			if r.kind.Table == k.Table {
				base[keyText(k.Key, r.key())] = r
			}
		}
		rows, err := readAll(ctx, q, k.Table, k.Key, k.Origin)
		if err != nil {
			return err
		}
		for _, row := range rows {
			kt := keyText(k.Key, rowKey(k.Key, row.key))
			var vals [3]any
			if r, had := base[kt]; had {
				blank := !slices.ContainsFunc(row.vals, func(v any) bool { return v != nil })
				if !f.deleted[k.Table][kt] && !blank {
					continue // a change to these columns is refused like any other
				}
				for i, c := range k.Origin {
					vals[i] = r.vals[c]
				}
			} else {
				o, err := p.Origin.clean()
				if err != nil {
					return err
				}
				for i, v := range o.values() {
					if v != "" {
						vals[i] = v
					}
				}
			}
			sets := make([]string, len(k.Origin))
			args := make([]any, len(k.Origin), len(k.Origin)+len(k.Key))
			for i, c := range k.Origin {
				sets[i], args[i] = quote(c)+" = ?", vals[i]
			}
			wheres := make([]string, len(k.Key))
			for i, c := range k.Key {
				wheres[i] = quote(c) + " = ?"
			}
			query := "UPDATE " + quote(k.Table) + " SET " + strings.Join(sets, ", ") + " WHERE " + strings.Join(wheres, " AND ")
			if _, err := q.ExecContext(ctx, query, append(args, row.key...)...); err != nil {
				return fmt.Errorf("planstore: record who made %s %s: %w", k.Table, kt, err)
			}
		}
	}
	return nil
}

// signEvents gives the new events of a write to p its Origin. Without FieldEvents they get none: agi
// v0.36.0 and older refuse an event with a key they do not know.
func signEvents(p Plan, events []Event) error {
	if !p.FieldEvents {
		return nil
	}
	o, err := p.Origin.clean()
	if err != nil {
		return err
	}
	for i := range events {
		events[i].Origin = o
	}
	return nil
}
