// Package secretinput is the masked secret input of the full-screen app: typed bytes are kept off
// string fields, every fmt verb prints a placeholder, and the view shows only a mask.
package secretinput

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// Redacted is what a secret prints as, whatever the verb.
const Redacted = "[redacted]"

// Input is the dedicated masked reader's buffer: a typed secret (the admin password, a token)
// lives here as bytes, never as a string field of the model. Every formatting verb prints a
// placeholder, so neither %v of the owner nor a panic value shows it, and Wipe and Take zero the
// bytes. Only the flow that owns it touches it, on the bubbletea goroutine, until Take hands it
// to the run.
//
// The bytes sit one pointer further down (vault): fmt cannot call Format on a value in an
// unexported field and dumps it instead, and a dump prints a nested pointer as an address only.
type Input struct{ v *vault }

type vault struct{ b []byte }

// New returns an empty input.
func New() *Input { return &Input{v: &vault{b: make([]byte, 0, 64)}} }

// String implements fmt.Stringer without the content.
func (s *Input) String() string { return Redacted }

// GoString implements fmt.GoStringer without the content.
func (s *Input) GoString() string { return Redacted }

// Format implements fmt.Formatter: every verb, %x and %q included, prints the placeholder.
func (s *Input) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, Redacted) }

// Add appends typed runes. When the buffer grows, the old backing array is wiped first, so no
// copy of a prefix is left behind.
func (s *Input) Add(runes []rune) {
	if s.v == nil {
		s.v = &vault{}
	}
	for _, r := range runes {
		if s.v.b == nil {
			s.v.b = make([]byte, 0, 64)
		}
		if len(s.v.b)+utf8.UTFMax > cap(s.v.b) {
			grown := make([]byte, len(s.v.b), 2*cap(s.v.b)+utf8.UTFMax)
			copy(grown, s.v.b)
			clear(s.v.b[:cap(s.v.b)])
			s.v.b = grown
		}
		s.v.b = utf8.AppendRune(s.v.b, r)
	}
}

// Backspace removes the last rune and wipes its bytes.
func (s *Input) Backspace() {
	if s.v == nil || len(s.v.b) == 0 {
		return
	}
	_, size := utf8.DecodeLastRune(s.v.b)
	clear(s.v.b[len(s.v.b)-size:])
	s.v.b = s.v.b[:len(s.v.b)-size]
}

// Len is the number of typed runes, what the mask shows.
func (s *Input) Len() int {
	if s.v == nil {
		return 0
	}
	return utf8.RuneCount(s.v.b)
}

// Empty reports whether nothing is typed.
func (s *Input) Empty() bool { return s.Len() == 0 }

// View is the mask: one mask symbol per typed rune, never the runes.
func (s *Input) View(mask string) string { return strings.Repeat(mask, s.Len()) }

// Wipe zeroes the buffer and drops it.
func (s *Input) Wipe() {
	if s.v == nil {
		return
	}
	clear(s.v.b[:cap(s.v.b)])
	s.v.b = nil
}

// Take returns the secret and wipes the buffer: the returned string is the only copy left,
// and the caller drops it as soon as it is done with it.
func (s *Input) Take() string {
	if s.v == nil {
		return ""
	}
	pw := string(s.v.b)
	s.Wipe()
	return pw
}
