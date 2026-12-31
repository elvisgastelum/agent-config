// Command guidesite writes the website of the guide for people, the same files
// that `agi guide --serve` serves for that version and date, to publish them.
//
// Usage:
//
//	guidesite -out dir -version v -date d
//
// -date is RFC 3339, such as the output of `git show -s --format=%cI`. -out
// must not exist or be an empty folder, so that no stale file is published.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"

	"github.com/elvisgastelum/agent-config/internal/cli"
	// The guide has no items without the catalog.
	_ "github.com/elvisgastelum/agent-config/internal/items/all"
)

func main() {
	if err := run(os.Args[1:], os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "guidesite: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stderr io.Writer) error {
	flags := flag.NewFlagSet("guidesite", flag.ContinueOnError)
	flags.SetOutput(stderr)
	out := flags.String("out", "", "folder to write, new or empty")
	agiVersion := flags.String("version", "", "version the guide shows")
	date := flags.String("date", "", "date of the EPUB, RFC 3339")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	for _, name := range []string{"out", "version", "date"} {
		if flags.Lookup(name).Value.String() == "" {
			return fmt.Errorf("-%s is required", name)
		}
	}
	at, err := time.Parse(time.RFC3339, *date)
	if err != nil {
		return fmt.Errorf("-date %q is not RFC 3339, such as the output of `git show -s --format=%%cI`", *date)
	}
	if err := checkOut(*out); err != nil {
		return err
	}
	site, err := cli.GuideSite(*agiVersion, at)
	if err != nil {
		return err
	}
	return os.CopyFS(*out, site)
}

// checkOut refuses a folder that has something in it, and a file.
func checkOut(dir string) error {
	st, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case !st.IsDir():
		return fmt.Errorf("-out %s is a file, not a folder", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("-out %s is not empty", dir)
	}
	return nil
}
