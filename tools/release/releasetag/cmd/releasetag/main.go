// Command releasetag validates a release tag for release.yml and prints
// tag, create and identity lines ready to append to $GITHUB_OUTPUT.
//
// Usage:
//
//	releasetag -ref refs/heads/next -tag v0.31.0-dev -repo owner/name
//	    [-attest-only] [-tags-file path|-]
package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/elvisgastelum/agent-config/tools/release/releasetag"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("releasetag", flag.ContinueOnError)
	fs.SetOutput(stderr)
	ref := fs.String("ref", "", "git ref of the workflow run")
	tag := fs.String("tag", "", "requested release tag")
	attest := fs.Bool("attest-only", false, "only attest an existing release")
	repo := fs.String("repo", "", "owner/name of the repository")
	tagsFile := fs.String("tags-file", "", "existing tags file, - for stdin")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *repo == "" {
		fmt.Fprintln(stderr, "releasetag: -repo is required")
		return 1
	}
	var existing []string
	switch *tagsFile {
	case "":
	case "-":
		existing = releasetag.ParseTagList(stdin)
	default:
		f, err := os.Open(*tagsFile)
		if err != nil {
			fmt.Fprintf(stderr, "releasetag: %v\n", err)
			return 1
		}
		defer f.Close()
		existing = releasetag.ParseTagList(f)
	}
	res, err := releasetag.Resolve(*ref, *tag, existing, *attest)
	if err != nil {
		fmt.Fprintf(stderr, "releasetag: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "tag=%s\ncreate=%t\nidentity=%s\n", res.Tag, res.Create, releasetag.Identity(*repo, *ref))
	return 0
}
