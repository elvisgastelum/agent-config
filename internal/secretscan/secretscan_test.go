package secretscan

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func secrets() map[string]string {
	return map[string]string{
		"GitHub token":                    "gh" + "p_" + strings.Repeat("a1", 18),
		"AWS access key id":               "AK" + "IA" + "ABCDEFGH12345678",
		"Slack token":                     "xo" + "xb-" + "1234567890-abcdef",
		"sk- API key (OpenAI, Anthropic)": "sk" + "-" + "proj1" + strings.Repeat("ab", 10),
		"GitLab token":                    "gl" + "pat-" + "a1B2_c3D4-e5F6g7H8i9",
		"Slack webhook":                   "https://hooks.slack" + ".com/services/T0AB/B0CD/" + "e1f2",
		"private key block":               "-----BEGIN " + "RSA PRIVATE" + " KEY-----",
		"Bearer token":                    "Bearer " + "abcd1234" + strings.Repeat("ef", 8),
		"Authorization header value":      "\"Authorization\": \"Basic " + "dXNlcjpwYXNzd29yZDEyMw" + "\"",
	}
}

func TestScanKinds(t *testing.T) {
	t.Parallel()
	for kind, secret := range secrets() {
		got := Scan("f.json", []byte("{\n  \"a\": \"x "+secret+"\"\n}\n"), nil)
		found := false
		for _, m := range got {
			if m.Kind == kind && m.Line == 2 && m.File == "f.json" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s not found: %+v", kind, got)
		}
	}
}

func TestScanNegatives(t *testing.T) {
	t.Parallel()
	for _, s := range []string{
		"Bearer tokens are sent",
		"risk-assessment-for-the-whole-plan",
		"sk-learn-pipeline-refactor-for-models",
		"authorization: none of the above applies here",
	} {
		if got := Scan("f", []byte(s), nil); len(got) != 0 {
			t.Errorf("%q matched: %+v", s, got)
		}
	}
}

func TestScanJSONEscape(t *testing.T) {
	t.Parallel()
	gh := secrets()["GitHub token"]
	data := []byte("{\n\"note\": \"ok\\n" + gh + "\\t" + gh + "\"\n}\n")
	got := Scan("f", data, nil)
	if len(got) != 1 || got[0].Line != 2 || got[0].Kind != "GitHub token" {
		t.Errorf("matches = %+v, want one on line 2", got)
	}
	slash := []byte("\"a\\/" + secrets()["sk- API key (OpenAI, Anthropic)"] + "\"")
	if got := Scan("f", slash, nil); len(got) != 1 {
		t.Errorf("after \\/: %+v", got)
	}
}

func TestScanTokens(t *testing.T) {
	t.Parallel()
	token := "tok\"en" + strings.Repeat("q", 12)
	data := []byte("a\nb\n{\"x\": \"tok\\\"en" + strings.Repeat("q", 12) + "\", \"y\": \"" + token + "\"}\n")
	got := Scan("f", data, []string{"", token})
	if len(got) != 1 || got[0].Line != 3 || got[0].Kind != "a stored agi credential" {
		t.Errorf("matches = %+v", got)
	}
}

// TestNeedles: every example is found through the needles of its own pattern, in whatever case the pattern takes.
func TestNeedles(t *testing.T) {
	t.Parallel()
	all := secrets()
	for _, p := range Patterns {
		example := all[p.Kind]
		if example == "" {
			t.Errorf("%s has no example", p.Kind)
		}
		if len(p.needles) == 0 {
			t.Errorf("%s has no needle, so it never matches", p.Kind)
		}
		for _, text := range []string{example, strings.ToUpper(example), strings.ToLower(example)} {
			if p.Re.MatchString(text) != (p.Re.MatchString(text) && p.mayMatch([]byte("a "+text+" z"))) {
				t.Errorf("%s: the needles miss a match", p.Kind)
			}
		}
	}
}

func TestScanAfterEscapes(t *testing.T) {
	t.Parallel()
	for kind, secret := range secrets() {
		for _, before := range []string{"\\u003c", "\\u0026", "\\n", "\\/", "\\\""} {
			if got := Scan("f", []byte(before+secret), nil); len(got) == 0 {
				t.Errorf("%s after %s is not found", kind, before)
			}
		}
	}
	for _, s := range []string{"\\", "\\u", "\\u00", "\\uZZZZ", "\\u00e9"} {
		if got := unescape([]byte(s)); len(got) != len(s) {
			t.Errorf("%q changed its length", s)
		}
	}
}

// TestScanNamesEachText: two secrets of one kind on one line are two matches, so to allow one does not hide the other.
func TestScanNamesEachText(t *testing.T) {
	t.Parallel()
	one := secrets()["GitHub token"]
	two := strings.Replace(one, "a1a1", "b2b2", 1)
	if got := Scan("f", []byte(one+" "+two+" "+one), nil); len(got) != 2 {
		t.Errorf("%d matches, want 2", len(got))
	}
	// The first line of a key is the same for every key, so the text of the match goes on.
	key := secrets()["private key block"]
	a, b := Scan("f", []byte(key+"\nMIIa\n"), nil), Scan("f", []byte(key+"\nMIIb\n"), nil)
	if a[0].Text == b[0].Text {
		t.Error("two keys have one text")
	}
}

func TestMatchDoesNotPrintTheSecret(t *testing.T) {
	t.Parallel()
	secret := secrets()["GitHub token"]
	m := Scan("f", []byte(secret), nil)
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{fmt.Sprint(m), fmt.Sprintf("%v %+v %#v %q %s %x", m, m, m, m, m, m), fmt.Sprintf("%s %q %x", m[0].Text, m[0].Text, m[0].Text), string(data)} {
		if strings.Contains(text, secret) || strings.Contains(text, fmt.Sprintf("%x", secret)) {
			t.Errorf("printed: %s", text)
		}
	}
}

// BenchmarkScan is a first import of 10,000 files of about 1 KB.
func BenchmarkScan(b *testing.B) {
	line := `{"table":"tickets","key":"942976173249342531","field":"outcome","value":"The task-list asks for a private page, see risk-notes","time":"2026-12-29T10:00:00Z"}` + "\n"
	data := []byte(strings.Repeat(line, 6))
	for b.Loop() {
		for range 10000 {
			Scan("f", data, nil)
		}
	}
}
