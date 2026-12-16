// Command testcosign is a test-only stand-in for cosign v3, for installer
// tests that verify bundles signed in a virtual Sigstore. Build it as "cosign"
// and put it on PATH; see package testcosign.
package main

import (
	"os"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/tools/releaseserver/testcosign"
)

func main() {
	os.Exit(testcosign.Run(os.Args[1:], paths.FromOS().Var, os.Stdout, os.Stderr))
}
