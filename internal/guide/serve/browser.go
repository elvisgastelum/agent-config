package serve

import "time"

// openBrowser shows url in the browser of the system. The browser is not tied to the server: it stays open
// when the server stops.
func openBrowser(url string) error {
	cmd, err := browserCommand(url)
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	return await(done, 3*time.Second)
}

// await gives the error from done, or nil after limit: xdg-open can run as long as the browser it started.
func await(done <-chan error, limit time.Duration) error {
	select {
	case err := <-done:
		return err
	case <-time.After(limit):
		return nil
	}
}
