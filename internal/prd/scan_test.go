package prd

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeScanFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestScanKinds(t *testing.T) {
	for _, c := range []struct {
		name, line, kind string
	}{
		{"rsa", "-----BEGIN " + "RSA PRIVATE KEY-----", "private key"},
		{"ec", "-----BEGIN " + "EC PRIVATE KEY-----", "private key"},
		{"openssh", "-----BEGIN " + "OPENSSH PRIVATE KEY-----", "private key"},
		{"dsa", "-----BEGIN " + "DSA PRIVATE KEY-----", "private key"},
		{"encrypted", "-----BEGIN " + "ENCRYPTED PRIVATE KEY-----", "private key"},
		{"pgp", "-----BEGIN " + "PGP PRIVATE KEY BLOCK-----", "private key"},
		{"akia", "key AKIA" + strings.Repeat("X", 16), "AWS access key"},
		{"asia", "key ASIA" + strings.Repeat("7", 16), "AWS access key"},
		{"ghp", "token ghp_" + strings.Repeat("a", 36), "GitHub token"},
		{"ghs", "token ghs_" + strings.Repeat("B", 40), "GitHub token"},
		{"pat", "token github_pat_" + strings.Repeat("c", 30), "GitHub token"},
		{"xoxb", "token xoxb-" + "1234567890-abcdef", "Slack token"},
		{"hook", "https://hooks." + "slack.com/services/T0123ABC/B0123ABC/" + strings.Repeat("z", 24), "Slack token"},
		{"env", "DB_PASSWORD=hunter2", ".env secret"},
		{"env export quoted", `export my_api_key = "abc123"`, ".env secret"},
		{"env bare name", "API_KEY=abc123", ".env secret"},
		{"env bare secret", "SECRET=s3cr3t", ".env secret"},
	} {
		dir := t.TempDir()
		p := writeScanFile(t, dir, "f.txt", "first line\n"+c.line+"\nlast\n")
		got, err := ScanSecrets([]string{p})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		want := []Finding{{Path: p, Line: 2, Kind: c.kind}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v want %v", c.name, got, want)
		}
	}
}

func TestScanPlaceholders(t *testing.T) {
	dir := t.TempDir()
	body := "API_KEY=<your key>\nDB_PASSWORD=${DB_PASSWORD}\nAUTH_TOKEN=$TOKEN\nSECRET=\nSECRET=\"\"\nSECRET=''\nPASSWORD=\"<x>\"\n"
	p := writeScanFile(t, dir, ".env.example", body)
	got, err := ScanSecrets([]string{p})
	if err != nil || len(got) != 0 {
		t.Errorf("got %v %v", got, err)
	}
}

func TestScanNeverIncludesSecret(t *testing.T) {
	dir := t.TempDir()
	secret := "AKIA" + strings.Repeat("Q", 16)
	p := writeScanFile(t, dir, "f.md", secret+"\n")
	got, _ := ScanSecrets([]string{p})
	if len(got) != 1 || strings.Contains(got[0].Path+got[0].Kind, secret) {
		t.Errorf("%v", got)
	}
}

func TestScanClean(t *testing.T) {
	got, err := ScanSecrets([]string{filepath.Join("testdata", "scan", "clean")})
	if err != nil || len(got) != 0 {
		t.Errorf("got %v %v", got, err)
	}
}

func TestScanDirectoryWalk(t *testing.T) {
	dir := t.TempDir()
	b := writeScanFile(t, dir, "b/x.md", "AKIA"+strings.Repeat("A", 16)+"\n")
	a := writeScanFile(t, dir, "a.md", "ok\nAKIA"+strings.Repeat("B", 16)+"\nAKIA"+strings.Repeat("C", 16)+"\n")
	writeScanFile(t, dir, ".git/config", "AKIA"+strings.Repeat("D", 16)+"\n")
	got, err := ScanSecrets([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	want := []Finding{{a, 2, "AWS access key"}, {a, 3, "AWS access key"}, {b, 1, "AWS access key"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestScanMissingPath(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nope")
	_, err := ScanSecrets([]string{p})
	if err == nil || !strings.Contains(err.Error(), p) {
		t.Errorf("err = %v", err)
	}
}

func TestScanSymlinkedRoot(t *testing.T) {
	real := t.TempDir()
	writeScanFile(t, real, "sub/f.md", "ok\nAKIA"+strings.Repeat("S", 16)+"\n")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	got, err := ScanSecrets([]string{link})
	if err != nil {
		t.Fatal(err)
	}
	want := []Finding{{filepath.Join(link, "sub", "f.md"), 2, "AWS access key"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestScanAWSKeyAfterUnderscore(t *testing.T) {
	p := writeScanFile(t, t.TempDir(), "f.txt", "foo_AKIA"+strings.Repeat("Z", 16)+"\n")
	got, err := ScanSecrets([]string{p})
	want := []Finding{{p, 1, "AWS access key"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %v %v want %v", got, err, want)
	}
}

func TestScanCRLF(t *testing.T) {
	p := writeScanFile(t, t.TempDir(), "f.txt", "API_KEY=<your key>\r\nDB_PASSWORD=hunter2\r\nTOKEN=<x>\r\n")
	got, err := ScanSecrets([]string{p})
	want := []Finding{{p, 2, ".env secret"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %v %v want %v", got, err, want)
	}
}
