package planstore

import (
	"context"
	"crypto/rand"
	"database/sql/driver"
	"encoding/binary"
	"fmt"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"
)

// New records get collision-free ids built from the time and randomness, so two branches that
// each add records never create the same record file (decisions 59 and 60). An INSERT that
// gives a row no id (or a NULL id) gets one; an id given is kept.

// idShape is how a table's new ids look.
type idShape int

const (
	textID idShape = iota + 1 // a short lowercase base32 string (TEXT PRIMARY KEY)
	intID                     // a positive 63-bit integer (INTEGER PRIMARY KEY)
)

// idColumn is the key column that gets a new id; every table of newIDTables keys its rows by it.
const idColumn = "id"

// newIDTables are the tables whose rows get new ids. The other tables keep their keys as they
// are: plan (always 1), blocks, ticket_sessions, design_tracks, design_states and design_trace
// (keyed by the rows they join).
var newIDTables = map[string]idShape{
	"epics": textID, "tickets": textID,
	"design_designs": textID, "design_elements": textID, "design_requirements": textID,
	"facts": intID, "decisions": intID, "findings": intID,
	"design_gates": intID, "design_gaps": intID,
}

// The SQL functions that make new ids; the rewritten INSERT calls them once per row.
const (
	newTextIDFunc = "agi_new_text_id"
	newIntIDFunc  = "agi_new_int_id"
	readableFunc  = "agi_new_readable_id" // with the letters of the plan
)

// idFuncs are only for agi: a statement that somebody typed must not call them.
var idFuncs = []string{newTextIDFunc, newIntIDFunc, readableFunc}

func (s idShape) function() string {
	if s == textID {
		return newTextIDFunc
	}
	return newIntIDFunc
}

func init() {
	// Not deterministic, so SQLite calls them for every row instead of once per statement.
	if err := sqlite.RegisterScalarFunction(newTextIDFunc, 0, func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
		return ids.text(), nil
	}); err != nil {
		panic(err)
	}
	if err := sqlite.RegisterScalarFunction(newIntIDFunc, 0, func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
		return ids.int(), nil
	}); err != nil {
		panic(err)
	}
	if err := sqlite.RegisterScalarFunction(readableFunc, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		return ids.readable(fmt.Sprint(args[0])), nil
	}); err != nil {
		panic(err)
	}
}

// Id layout. Both put the Unix time in milliseconds in the high bits, so ids sort by the time
// they were made, and random bits below it, so two branches making ids in the same millisecond
// differ (one in 2^19 or 2^25 for one pair).
const (
	intRandBits  = 19 // 44 time bits remain: positive until the year 2527
	textTimeLen  = 9  // base32 digits of time: 45 bits, until the year 3084
	textRandLen  = 5  // base32 digits of randomness: 25 bits
	textRandBits = 5 * textRandLen
)

// base32Digits is Crockford's base32 alphabet in lower case; its digits are in ASCII order, so
// ids of the same length sort as text in the order they were made.
const base32Digits = "0123456789abcdefghjkmnpqrstvwxyz"

// idGen makes ids; within one process they only grow, so the rows of one statement sort in
// the order they were inserted.
type idGen struct {
	mu       sync.Mutex
	now      func() time.Time
	random   func() uint64
	lastInt  int64
	lastMS   uint64 // time and random part of the last text id
	lastRand uint64
	used     map[string]bool // the readable ids that readable must not make again; true for those it made
}

var ids = &idGen{now: time.Now, random: randomUint64}

func randomUint64() uint64 {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Errorf("planstore: no randomness for a new id: %w", err))
	}
	return binary.BigEndian.Uint64(b[:])
}

func (g *idGen) millis() uint64 {
	ms := g.now().UnixMilli()
	if ms < 0 {
		return 0
	}
	return uint64(ms)
}

// int returns a new positive 63-bit id: the time in milliseconds over 19 random bits.
func (g *idGen) int() int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	ms := g.millis() & (1<<(63-intRandBits) - 1)
	v := int64(ms<<intRandBits | g.random()&(1<<intRandBits-1))
	if v <= g.lastInt {
		v = g.lastInt + 1
	}
	g.lastInt = v
	return v
}

// after makes the next ids from int greater than floor, an id made by a clock up to a day ahead of
// this one: a decision can only supersede one with a smaller id. They start at random in the
// millisecond after the floor's, so two checkouts past the same floor still differ. A floor further
// ahead was typed by hand and is ignored, or every later id would carry its time.
func (g *idGen) after(floor int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	ms, now := uint64(floor)>>intRandBits, g.millis()
	if floor <= g.lastInt || ms < now || ms > now+uint64(24*time.Hour/time.Millisecond) {
		return
	}
	g.lastInt = int64((ms+1)<<intRandBits | g.random()&(1<<intRandBits-1))
}

// text returns a new id of 14 lowercase base32 digits: 9 of time in milliseconds, 5 random.
func (g *idGen) text() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	ms := g.millis() & (1<<(5*textTimeLen) - 1)
	r := g.random() & (1<<textRandBits - 1)
	if ms < g.lastMS || (ms == g.lastMS && r <= g.lastRand) {
		ms, r = g.lastMS, g.lastRand+1
		if r == 1<<textRandBits {
			ms, r = ms+1, 0
		}
	}
	g.lastMS, g.lastRand = ms, r
	return formatTextID(ms, r)
}

// formatTextID writes a text id: 9 base32 digits of ms, then 5 of r.
func formatTextID(ms, r uint64) string {
	var b [textTimeLen + textRandLen]byte
	for i := textTimeLen - 1; i >= 0; i-- {
		b[i] = base32Digits[ms&31]
		ms >>= 5
	}
	for i := len(b) - 1; i >= textTimeLen; i-- {
		b[i] = base32Digits[r&31]
		r >>= 5
	}
	return string(b[:])
}

// textAfter returns a new text id that sorts after floor, the newest id already in use ("" for
// none), as ids made on another machine or by another process can be ahead of this clock. Past
// such a floor it keeps the floor's millisecond with fresh randomness above the floor's, or takes
// the next millisecond, so two checkouts past the same floor still differ. The generator itself
// is left as it is. A floor that is not a text id, or the last one there is, is an error.
func (g *idGen) textAfter(floor string) (string, error) {
	if id := g.text(); id > floor {
		return id, nil
	}
	if ms, r, ok := parseTextID(floor); ok {
		g.mu.Lock()
		nr := g.random() & (1<<textRandBits - 1)
		g.mu.Unlock()
		if nr <= r {
			ms++
		}
		if ms < 1<<(5*textTimeLen) {
			return formatTextID(ms, nr), nil
		}
	}
	return "", fmt.Errorf("planstore: no new id sorts after %q", floor)
}

// parseTextID splits an id made by text into its time and random parts.
func parseTextID(id string) (ms, r uint64, ok bool) {
	if len(id) != textTimeLen+textRandLen {
		return 0, 0, false
	}
	for i := 0; i < len(id); i++ {
		d := strings.IndexByte(base32Digits, id[i])
		if d < 0 {
			return 0, 0, false
		}
		if i < textTimeLen {
			ms = ms<<5 | uint64(d)
		} else {
			r = r<<5 | uint64(d)
		}
	}
	return ms, r, true
}

// withNewIDs rewrites an INSERT or REPLACE into a table of newIDTables so that every row it
// inserts without an id, or with a NULL id, gets a new one; any other statement comes back as it
// is. The rows go through a CTE:
//
//	INSERT INTO decisions (topic, ...) VALUES (...), (...) RETURNING id
//
// becomes
//
//	INSERT INTO decisions ("id", "topic", ...) WITH agi_new_rows("c1", ...) AS (VALUES (...), (...))
//	SELECT agi_new_int_id(), "c1", ... FROM agi_new_rows WHERE true RETURNING id
//
// so VALUES and SELECT sources, a leading WITH, upserts and RETURNING all keep working, and
// RETURNING reports the id the row got. An INSERT without a column list reads the table's
// columns through q. prefix is the letters of a plan with readable ids, else "".
func withNewIDs(ctx context.Context, q querier, text, prefix string) (string, error) {
	toks, _, err := tokenize(text)
	if err != nil || len(toks) == 0 {
		return text, nil
	}
	n := len(toks)
	i := 0
	if isWord(toks[0], "WITH") {
		// Skip the CTEs: the statement's verb is the first INSERT or REPLACE outside parentheses.
		depth := 0
		for i = 1; i < n; i++ {
			t := toks[i]
			if t.text == "(" {
				depth++
			} else if t.text == ")" {
				depth--
			} else if depth == 0 && (isWord(t, "INSERT") || isWord(t, "REPLACE")) {
				break
			} else if depth == 0 && (isWord(t, "SELECT") || isWord(t, "VALUES") || isWord(t, "UPDATE") || isWord(t, "DELETE")) {
				return text, nil
			}
		}
	}
	if i >= n {
		return text, nil
	}
	switch {
	case isWord(toks[i], "INSERT"):
		i++
		if i < n && isWord(toks[i], "OR") {
			i += 2
		}
	case isWord(toks[i], "REPLACE"):
		i++
	default:
		return text, nil
	}
	if i >= n || !isWord(toks[i], "INTO") {
		return text, nil
	}
	i++
	if i >= n {
		return text, nil
	}
	table := identName(toks[i])
	i++
	if i+1 < n && toks[i].text == "." {
		if !strings.EqualFold(table, "main") {
			return text, nil
		}
		table = identName(toks[i+1])
		i += 2
	}
	shape, ok := newIDTables[strings.ToLower(table)]
	if !ok {
		return text, nil
	}
	fn := shape.function() + "()"
	if k, _ := kindOf(strings.ToLower(table)); prefix != "" && k.Readable == createdColumn {
		fn = readableFunc + "(" + sqlText(prefix) + ")"
	} else if strings.EqualFold(table, "decisions") {
		var newest int64
		if err := q.QueryRowContext(ctx, "SELECT coalesce(max(id), 0) FROM decisions").Scan(&newest); err != nil {
			return "", fmt.Errorf("planstore: newest decision: %w", err)
		}
		ids.after(newest)
	}
	if i < n && isWord(toks[i], "AS") {
		i += 2
	}
	if i >= n {
		return text, nil
	}
	head := text[:toks[i].pos]

	// The column list, if any.
	// Anything but names separated by commas is left to SQLite to report.
	var cols []string
	if toks[i].text == "(" {
		j := i + 1
		for ; j < n && toks[j].text != ")"; j++ {
			want := len(cols) == 0 || toks[j-1].text == ","
			if !want {
				if toks[j].text != "," {
					return text, nil
				}
				continue
			}
			if !isIdent(toks[j]) {
				return text, nil
			}
			cols = append(cols, identName(toks[j]))
		}
		if j >= n || len(cols) == 0 || toks[j-1].text == "," {
			return text, nil
		}
		i = j + 1
	}
	if i >= n {
		return text, nil
	}

	// DEFAULT VALUES: only the id is given.
	if isWord(toks[i], "DEFAULT") && i+1 < n && isWord(toks[i+1], "VALUES") {
		if len(cols) > 0 {
			return text, nil
		}
		return head + "(" + quote(idColumn) + ") VALUES (" + fn + ") " + text[toks[i+1].pos+len(toks[i+1].text):], nil
	}

	// The source ends at ON CONFLICT or RETURNING outside parentheses.
	start, end := i, n
	depth := 0
	for j := i; j < n; j++ {
		t := toks[j]
		switch {
		case t.text == "(":
			depth++
		case t.text == ")":
			depth--
		case depth == 0 && isWord(t, "RETURNING"),
			depth == 0 && isWord(t, "ON") && j+1 < n && isWord(toks[j+1], "CONFLICT"):
			end = j
		}
		if end != n {
			break
		}
	}
	if end == start {
		return text, nil
	}
	// The source ends with its last token, so a comment after it cannot swallow the SQL the
	// rewrite adds; the tail (an upsert, RETURNING) keeps its comments, as it stays last.
	last := toks[end-1]
	source := text[toks[start].pos : last.pos+len(last.text)]
	tail := ""
	if end < n {
		tail = " " + text[toks[end].pos:]
	}

	if cols == nil {
		if cols, err = tableColumns(ctx, q, table); err != nil {
			return "", fmt.Errorf("planstore: columns of %s: %w", table, err)
		}
		if len(cols) == 0 {
			return text, nil // no such table: SQLite reports it
		}
	}
	// A VALUES source whose first row has another number of values than there are columns is
	// left as it is, so the error is SQLite's own, not one about the rewrite's CTE.
	if isWord(toks[start], "VALUES") && valuesWidth(toks[start+1:end]) != len(cols) {
		return text, nil
	}
	cte := cteName(toks)
	targets := make([]string, 0, len(cols)+1)
	exprs := make([]string, 0, len(cols)+1)
	names := make([]string, len(cols))
	hasID := false
	for k, c := range cols {
		names[k] = quote(fmt.Sprintf("c%d", k+1))
		targets = append(targets, quote(c))
		if strings.EqualFold(c, idColumn) {
			hasID = true
			exprs = append(exprs, "coalesce("+names[k]+", "+fn+")")
		} else {
			exprs = append(exprs, names[k])
		}
	}
	if !hasID {
		targets = append([]string{quote(idColumn)}, targets...)
		exprs = append([]string{fn}, exprs...)
	}
	return head + "(" + strings.Join(targets, ", ") + ") WITH " + cte + "(" + strings.Join(names, ", ") +
		") AS (" + source + ") SELECT " + strings.Join(exprs, ", ") +
		" FROM " + cte + " WHERE true" + tail, nil
}

// valuesWidth is the number of values in the first row of a VALUES list (the tokens after
// VALUES), or -1 when it does not start with a parenthesized row.
func valuesWidth(toks []token) int {
	if len(toks) == 0 || toks[0].text != "(" {
		return -1
	}
	depth, width := 0, 1
	for _, t := range toks {
		switch t.text {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return width
			}
		case ",":
			if depth == 1 {
				width++
			}
		}
	}
	return -1
}

// cteName is the name of the rewrite's CTE: agi_new_rows, with underscores added until no token
// of the statement uses it.
func cteName(toks []token) string {
	name := "agi_new_rows"
	for {
		used := false
		for _, t := range toks {
			if strings.EqualFold(identName(t), name) {
				used = true
				break
			}
		}
		if !used {
			return name
		}
		name += "_"
	}
}

// isIdent reports whether t can name a column: a bare word or a quoted identifier.
func isIdent(t token) bool {
	if t.word {
		return true
	}
	switch t.text[0] {
	case '"', '`', '[':
		return true
	}
	return false
}

// isWord reports whether t is the bare word w, ignoring case.
func isWord(t token, w string) bool { return t.word && strings.EqualFold(t.text, w) }

// identName is the name an identifier token stands for: quotes and brackets removed.
func identName(t token) string {
	s := t.text
	if len(s) >= 2 {
		switch q := s[0]; q {
		case '"', '`':
			if s[len(s)-1] == q {
				return strings.ReplaceAll(s[1:len(s)-1], string([]byte{q, q}), string(q))
			}
		case '[':
			if s[len(s)-1] == ']' {
				return s[1 : len(s)-1]
			}
		case '\'':
			if s[len(s)-1] == q {
				return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
			}
		}
	}
	return s
}
