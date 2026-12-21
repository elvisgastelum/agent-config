// Command releasetag validates a release tag for release.yml and prints
// tag, create and identity lines ready to append to $GITHUB_OUTPUT.
//
// Usage:
//
//	releasetag -ref refs/heads/next -tag v0.31.0-dev -repo owner/name
//	    [-sha commit] [-attest-only] [-tags-file path|-]
//
// When it numbers a new tag (create=true, on next), -sha names the commit to
// tag and the output also carries a skip line. If a numbered tag on its line
// (same channel, dev or exp) already contains that commit, as
// `git merge-base --is-ancestor` says, the run prints create=false,
// skip=true and latest=<that tag>, explains on stderr and exits 0: an older
// commit never gets a newer tag. If git cannot tell, it fails. Read
// -tags-file from `git ls-remote --tags`, which carries each tag's commit.
// Releasing an existing tag (main, a full next tag, -attest-only) is not
// checked and prints no skip line.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"

	"github.com/elvisgastelum/agent-config/tools/release/releasetag"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, gitIsAncestor))
}

// gitIsAncestor asks git whether a is an ancestor of b or the same commit.
// Exit 1 means no; any other failure (such as a commit missing from the
// clone) is an error.
func gitIsAncestor(a, b string) (bool, error) {
	cmd := exec.Command("git", "merge-base", "--is-ancestor", a, b)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return false, nil
	}
	return false, fmt.Errorf("git merge-base --is-ancestor %s %s: %v: %s", a, b, err, bytes.TrimSpace(stderr.Bytes()))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer, isAncestor releasetag.IsAncestor) int {
	fs := flag.NewFlagSet("releasetag", flag.ContinueOnError)
	fs.SetOutput(stderr)
	ref := fs.String("ref", "", "git ref of the workflow run")
	tag := fs.String("tag", "", "requested release tag")
	attest := fs.Bool("attest-only", false, "only attest an existing release")
	repo := fs.String("repo", "", "owner/name of the repository")
	sha := fs.String("sha", "", "commit a numbered tag goes on")
	tagsFile := fs.String("tags-file", "", "existing tags file, - for stdin")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *repo == "" {
		fmt.Fprintln(stderr, "releasetag: -repo is required")
		return 1
	}
	var list []byte
	switch *tagsFile {
	case "":
	case "-":
		b, err := io.ReadAll(stdin)
		if err != nil {
			fmt.Fprintf(stderr, "releasetag: %v\n", err)
			return 1
		}
		list = b
	default:
		b, err := os.ReadFile(*tagsFile)
		if err != nil {
			fmt.Fprintf(stderr, "releasetag: %v\n", err)
			return 1
		}
		list = b
	}
	existing := releasetag.ParseTagList(bytes.NewReader(list))
	res, err := releasetag.Resolve(*ref, *tag, existing, *attest)
	if err != nil {
		fmt.Fprintf(stderr, "releasetag: %v\n", err)
		return 1
	}
	identity := releasetag.Identity(*repo, *ref)
	if !res.Create {
		fmt.Fprintf(stdout, "tag=%s\ncreate=false\nidentity=%s\n", res.Tag, identity)
		return 0
	}
	if *sha == "" {
		fmt.Fprintln(stderr, "releasetag: -sha is required to number a new tag")
		return 1
	}
	latest, skip, err := releasetag.Stale(res.Tag, *sha, releasetag.ParseTagRefs(bytes.NewReader(list)), isAncestor)
	if err != nil {
		fmt.Fprintf(stderr, "releasetag: %v\n", err)
		return 1
	}
	if skip {
		fmt.Fprintf(stderr, "releasetag: %s is already in %s (%s), a tag on its line; skipping: nothing to publish\n", *sha, latest.Name, latest.Commit)
		fmt.Fprintf(stdout, "tag=%s\ncreate=false\nidentity=%s\nskip=true\nlatest=%s\n", res.Tag, identity, latest.Name)
		return 0
	}
	fmt.Fprintf(stdout, "tag=%s\ncreate=true\nidentity=%s\nskip=false\n", res.Tag, identity)
	return 0
}
