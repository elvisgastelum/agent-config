//go:build !windows

package cli

import (
	"bufio"
	"bytes"
	"io"
	"net/http"
	"os"
	"regexp"
	"syscall"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
	"github.com/elvisgastelum/agent-config/internal/guide/web"
)

// The real server answers until Ctrl+C, which ends the command with exit 0.
func TestGuideServeUntilInterrupted(t *testing.T) {
	contentEnv(t)
	want := epubBytes(t, book.English)
	reader, writer := io.Pipe()
	t.Cleanup(func() { _ = reader.Close() })
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		code := executeWith([]string{"guide", "--serve"}, nil, writer, &stderr)
		_ = writer.Close()
		done <- code
	}()

	// The pipe is read to its end, so the command cannot block on it.
	found := make(chan string, 1)
	go func() {
		serving := regexp.MustCompile(`^Serving on (http://127\.0\.0\.1:\d+/)$`)
		for lines := bufio.NewScanner(reader); lines.Scan(); {
			if m := serving.FindStringSubmatch(lines.Text()); m != nil {
				found <- m[1]
			}
		}
	}()
	var address string
	select {
	case address = <-found:
	case code := <-done:
		t.Fatalf("the command ended with %d: %s", code, stderr.String())
	case <-time.After(10 * time.Second):
		t.Fatal("no address")
	}

	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	get := func(url string) string {
		response, err := client.Get(url)
		if err != nil {
			t.Error(err)
			return ""
		}
		defer func() { _ = response.Body.Close() }()
		body, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != http.StatusOK {
			t.Errorf("%s: %d, %v", url, response.StatusCode, err)
		}
		return string(body)
	}
	if body := get(address); body == "" {
		t.Error("the site is empty")
	}
	if get(address+web.EPUBName(book.English)) != want {
		t.Error("the site has not the bytes of the EPUB")
	}

	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-done:
		if code != ExitOK {
			t.Errorf("code %d: %s", code, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the command did not stop")
	}
}
