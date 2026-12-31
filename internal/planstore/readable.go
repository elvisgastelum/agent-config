package planstore

import (
	"errors"
	"fmt"
	"strings"
)

// A new plan has readable ids: the epics, tickets, decisions, facts and findings of the plan "rag" are RAG-7K2MX
// and the like, three letters of the plan (plan.prefix) and a random code. A code is new among all plans that this
// machine knows, and two machines that cannot see each other almost never make the same one. A plan without a prefix
// keeps its ids and goes on making them the old way (see ids.go).

// codeLen is how many characters follow the letters of a readable id. With 5, two machines that make 150 tickets each
// without seeing each other get an equal one in 1 of about 1,500 plans; with 4, in 1 of 46.
const codeLen = 5

// codeDigits is Crockford's base32 alphabet, which leaves out the letters that look like a digit, and the U.
const codeDigits = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// readable returns a new id with the letters. The code always has a letter, so it never looks like a ticket of a
// tracker, such as FEX-2.
func (g *idGen) readable(prefix string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	for {
		var code [codeLen]byte
		letter := false
		for i, r := 0, g.random(); i < codeLen; i, r = i+1, r>>5 {
			code[i] = codeDigits[r&31]
			letter = letter || code[i] > '9'
		}
		id := prefix + "-" + string(code[:])
		if _, used := g.used[id]; letter && !used {
			g.use(id, true)
			return id
		}
	}
}

// take keeps the ids from being made again.
func (g *idGen) take(ids []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, id := range ids {
		if !g.used[id] {
			g.use(id, false)
		}
	}
}

func (g *idGen) use(id string, made bool) {
	if g.used == nil {
		g.used = map[string]bool{}
	}
	g.used[id] = made
}

// made reports whether readable returned the id, as opposed to somebody who typed it.
func (g *idGen) made(id string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.used[id]
}

// reservedPrefix starts the ids of PRDs, such as PRD-APP-001.
const reservedPrefix = "PRD"

// cleanPrefix returns the letters that somebody typed in upper case.
func cleanPrefix(typed string) (string, error) {
	p := strings.ToUpper(typed)
	if len(typed) != 3 || strings.Trim(p, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		return "", fmt.Errorf("%w: the prefix %q must be three letters from A to Z, such as RAG", ErrInvalidNew, typed)
	}
	if p == reservedPrefix {
		return "", fmt.Errorf("%w: the ids of PRDs start with %s, so choose another prefix", ErrInvalidNew, p)
	}
	return p, nil
}

// choosePrefix makes the letters of a new plan from its name: of three words the first letter of each, of two words
// two letters and one, of one word the first three. When another plan has them, the last letter changes first, to a
// later one of the name if possible.
func choosePrefix(name string, taken func(string) bool) (string, error) {
	const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	name = strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return -1
		}
		return r
	}, strings.ToUpper(name))
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '-' })
	all := strings.Join(words, "")
	at := []int{0, 1, 2} // where the letters are in all
	switch {
	case len(words) > 2:
		at = []int{0, len(words[0]), len(words[0]) + len(words[1])}
	case len(words) == 2 && len(words[0]) > 1:
		at[2] = len(words[0])
	}
	first, rest := "", ""
	for _, i := range at {
		if i < len(all) {
			first, rest = first+all[i:i+1], all[i+1:]
		}
	}
	for len(first) < 3 {
		first += "X"
	}
	free := func(p string) bool { return p != reservedPrefix && !taken(p) }
	for _, last := range first[2:] + rest + letters {
		if p := first[:2] + string(last); free(p) {
			return p, nil
		}
	}
	for _, a := range first[:1] + letters {
		for _, b := range letters {
			for _, c := range letters {
				if p := string([]rune{a, b, c}); free(p) {
					return p, nil
				}
			}
		}
	}
	return "", errors.New("planstore: every prefix belongs to another plan")
}
