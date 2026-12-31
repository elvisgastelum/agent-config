// Package serve shows a file system as a website on this computer only. It listens on 127.0.0.1, answers only
// requests that name this computer, and only reads the files.
package serve

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"time"
)

// DefaultPort is the port Run tries when Options names none.
const DefaultPort = 4747

// Options says what Run serves and how it tells the person about it.
type Options struct {
	Files    fs.FS                  // the files to serve; index.html answers for its folder
	Path     string                 // where the person starts, such as "es-MX/"; "" is the root
	Port     int                    // the exact port, or 0 for DefaultPort with a free one as fallback
	Out      io.Writer              // gets the address and the notes
	Terminal bool                   // whether standard output is a terminal: only then the browser opens
	Open     func(url string) error // opens the browser; nil is the browser of the system
}

// Run serves o.Files until ctx is cancelled, which is the normal end and gives no error.
func Run(ctx context.Context, o Options) error {
	if ctx.Err() != nil {
		return nil
	}
	listener, err := listen(o.Port, DefaultPort)
	if err != nil {
		return err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if _, err := io.WriteString(o.Out, greeting(o.Port, port, o.Path)); err != nil {
		_ = listener.Close()
		return err
	}

	server := &http.Server{
		Handler:           newHandler(o.Files, port),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// Otherwise net/http itself answers "OPTIONS *" with 200, past the handler and its checks.
		DisableGeneralOptionsHandler: true,
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()

	// The browser opens aside, so that a slow one holds nothing up. Only this function writes to o.Out.
	var opened chan error
	if o.Terminal {
		open := o.Open
		if open == nil {
			open = openBrowser
		}
		opened = make(chan error, 1)
		go func() { opened <- open(addressOf(port) + o.Path) }()
	}
	for {
		select {
		case err := <-opened:
			if err != nil {
				// A note that cannot be written is no reason to stop serving.
				_, _ = fmt.Fprintf(o.Out, "note: the browser did not open (%v); open the address yourself\n", err)
			}
			opened = nil
		case err := <-served:
			return fmt.Errorf("cannot serve: %w", err)
		case <-ctx.Done():
			limit, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if errors.Is(server.Shutdown(limit), context.DeadlineExceeded) {
				_ = server.Close()
			}
			<-served
			return nil
		}
	}
}

// greeting is the text Run writes first: a note when the default port was taken, then the address.
func greeting(asked, port int, path string) string {
	text := fmt.Sprintf("Serving on %s\nPress Ctrl+C to stop.\n", addressOf(port)+path)
	if asked == 0 && port != DefaultPort {
		text = fmt.Sprintf("note: port %d is not free, using %d\n", DefaultPort, port) + text
	}
	return text
}

// addressOf is the address of the site on port, the one format that people and the browser see.
func addressOf(port int) string {
	return fmt.Sprintf("http://127.0.0.1:%d/", port)
}

// listen listens on port of 127.0.0.1. Port 0 asks for wanted, and for any free port when that one fails.
func listen(port, wanted int) (net.Listener, error) {
	at := func(port int) (net.Listener, error) {
		return net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	}
	if port == 0 {
		// Any error counts: on Windows syscall.EADDRINUSE never matches the real error, and a port in a
		// reserved range fails with an access error.
		if listener, err := at(wanted); err == nil {
			return listener, nil
		}
		return at(0)
	}
	listener, err := at(port)
	if err != nil {
		return nil, fmt.Errorf("cannot listen on port %d: %w", port, err)
	}
	return listener, nil
}
