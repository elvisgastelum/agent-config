package serve

import (
	"errors"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestBrowserCommand(t *testing.T) {
	const address = "http://127.0.0.1:1234/"
	cmd, err := browserCommand(address)
	if err != nil {
		t.Fatal(err)
	}
	if got := cmd.Args[len(cmd.Args)-1]; got != address {
		t.Errorf("last argument = %q, want the address", got)
	}
	want := map[string]string{"darwin": "open", "windows": "rundll32.exe"}[runtime.GOOS]
	if want == "" {
		want = "xdg-open"
	}
	if got := filepath.Base(cmd.Args[0]); got != want {
		t.Errorf("program = %q, want %q", got, want)
	}
}

func TestAwait(t *testing.T) {
	failed := errors.New("exit status 3")
	tests := []struct {
		name  string
		ended bool
		err   error
		limit time.Duration
	}{
		{"error in time", true, failed, time.Minute},
		{"nil in time", true, nil, time.Minute},
		{"still running", false, nil, time.Millisecond},
	}
	for _, test := range tests {
		done := make(chan error, 1)
		if test.ended {
			done <- test.err
		}
		if got := await(done, test.limit); got != test.err {
			t.Errorf("%s: await = %v, want %v", test.name, got, test.err)
		}
	}
}
