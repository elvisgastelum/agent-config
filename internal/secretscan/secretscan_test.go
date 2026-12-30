package secretscan

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/rand/v2"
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
		for _, before := range []string{"\\u003c", "x\\u0026", "x\\n", "x\\/", "x\\\"",
			"x\\u00a0", "x\\u2014", "x\\b", "x\\f", "x\\\\n", "x\\\\\\t", "x\\"} {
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
	// The first line of a key is the same for every key, so its text goes on.
	key := secrets()["private key block"]
	a, b := Scan("f", []byte(key+"\n"+strings.Repeat("MIIa1", 9)+"\n"), nil), Scan("f", []byte(key+"\n"+strings.Repeat("MIIb1", 9)+"\n"), nil)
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

// TestScanJSON: a text gives the same matches in Markdown and in JSON, so a text that a person allowed is
// allowed in both.
func TestScanJSON(t *testing.T) {
	t.Parallel()
	all := secrets()
	all["no-break space"] = strings.Replace(all["Bearer token"], " ", "\u00a0", 1)
	all["header in JSON"] = `{"Authorization": "Basic dXNlcjpwYXNzd29yZDEyMw"}`
	all["whole key"] = all["private key block"] + "\n" + strings.Repeat("MIIa1", 9) + "\n" + strings.Repeat("b2C", 20) + "=\n-----END RSA PRIVATE KEY-----"
	for kind, secret := range all {
		text := "Look: \"" + secret + "\"\nand more"
		inJSON, err := json.Marshal(map[string]string{"value": text, "z": "2026-12-29T10:00:00Z", "zz": "942976173249342531"})
		if err != nil {
			t.Fatal(err)
		}
		want, got := Scan("", []byte(text), nil), Scan("", inJSON, nil)
		if len(want) == 0 || len(got) != len(want) {
			t.Errorf("%s: %d matches in JSON, %d in Markdown", kind, len(got), len(want))
			continue
		}
		for i := range want {
			if string(got[i].Text) != string(want[i].Text) {
				t.Errorf("%s: the texts differ", kind)
			}
		}
	}
}

// TestKeyNextToAnExample: an example header does not hide a real key after it, near or far.
func TestKeyNextToAnExample(t *testing.T) {
	t.Parallel()
	header := secrets()["private key block"]
	example := Scan("", []byte(header), nil)[0].Text
	for _, between := range []string{"\n", " ... ", "\n" + strings.Repeat("some prose ", 20), strings.Repeat("some prose ", 200),
		"\nSee https://github.com/AcmeOrg/PlatformServices2/tree/main/internal/planrepo for more.\n",
		"\nsrc/main/java/com/acme/platform/oauth2/TokenService.java\n", "\ngithub.com/AcmeOrg/PlatformServices2/tree/main/internal/planrepo\n",
		"\n\"integrity\": \"sha512-" + strings.Repeat("aB3/", 20) + "==\"\n"} {
		got := Scan("", []byte(header+between+header+"\n"+strings.Repeat("MIIa1", 9)), nil)
		if len(got) != 2 || got[len(got)-1].Text == example {
			t.Errorf("after %q: %d matches", between, len(got))
		}
		if got[0].Text != example {
			t.Errorf("after %q: the example does not look like one", between)
		}
		if got[0].Text == got[len(got)-1].Text {
			t.Errorf("after %q: the key looks like the example", between)
		}
	}
	if got := Redact("a "+header+"\nMIIa\n-----END RSA PRIVATE KEY----- b", nil); got != "a [redacted] b" {
		t.Errorf("Redact = %q", got)
	}
}

func TestScanUTF16(t *testing.T) {
	t.Parallel()
	var wide []byte
	for _, c := range []byte("one\r\n" + secrets()["GitHub token"] + "\r\n") {
		wide = append(wide, c, 0)
	}
	if got := Scan("f", append([]byte{0xff, 0xfe}, wide...), nil); len(got) != 1 || got[0].Line != 2 {
		t.Errorf("matches = %v", got)
	}
}

// TestKeyIsNoExample: a key is never taken for an example, however short it is and however JSON writes it.
func TestKeyIsNoExample(t *testing.T) {
	t.Parallel()
	header := secrets()["private key block"]
	example := Scan("", []byte(header), nil)[0].Text
	random := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		raw := make([]byte, 48) // as long as an Ed25519 key
		for i := range raw {
			raw[i] = byte(random.Uint32())
		}
		line := base64.StdEncoding.EncodeToString(raw)
		key := header + "\n" + line + "\n-----END PRIVATE KEY-----\n"
		inJSON, err := json.Marshal(key)
		if err != nil {
			t.Fatal(err)
		}
		want := Scan("", []byte(key), nil)[0].Text
		// As grep, diff and quotes write it.
		for _, before := range []string{"2-", "2:", "1.", "certs/key.pem-", "certs/key.pem:", "certs/key.pem-2-", "sha/x.y.", "+", "-", "> ", "    ", "\"", "a.b/"} {
			text := strings.ReplaceAll("\n"+key, "\n", "\n"+before)
			asJSON, err := json.Marshal(text)
			if err != nil {
				t.Fatal(err)
			}
			for _, text := range []string{text, string(asJSON), strings.ReplaceAll(string(asJSON), "/", `\/`)} {
				if Scan("", []byte(text), nil)[0].Text == example {
					t.Fatalf("the key after %q looks like an example", before)
				}
			}
		}
		for _, text := range []string{
			key, strings.ReplaceAll(key, "\n", "\r\n"), string(inJSON), strings.ReplaceAll(string(inJSON), "/", `\/`),
			strings.ReplaceAll(string(inJSON), "+", `\u002B`), "see https://example.com/a.b\n" + key,
		} {
			if got := Scan("", []byte(text), nil)[0].Text; string(got) != string(want) || got == example {
				t.Fatalf("%.30q...: the key has another text, or that of an example", text)
			}
		}
	}
}
