// Package testcosign is a TEST-ONLY stand-in for the cosign v3 command line,
// built on sigstore-go. Installer tests put it on PATH as "cosign" so
// install.sh and install.ps1 run their real signature check against bundles
// signed in a virtual Sigstore (see internal/verify), which real cosign cannot
// trust. It must never ship or run outside tests: it refuses to start unless
// AGI_TEST_COSIGN_TRUSTED_ROOT names the trusted_root.json to verify against.
//
// It implements only what the installers call:
//
//	cosign version
//	cosign verify-blob --bundle B --certificate-identity-regexp R --certificate-oidc-issuer I FILE
//
// Exit codes: 0 verified, 1 verification failed, 2 usage error or refusal.
package testcosign

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/verify"
)

// EnvTrustedRoot names the trusted_root.json the stand-in verifies against.
const EnvTrustedRoot = "AGI_TEST_COSIGN_TRUSTED_ROOT"

// Version is the line "cosign version" prints, in cosign v3's format.
const Version = "GitVersion:    v3.0.0-test"

// Run executes the stand-in with the arguments after the program name and
// returns the process exit code.
func Run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	rootPath := getenv(EnvTrustedRoot)
	if rootPath == "" {
		fmt.Fprintf(stderr, "testcosign: test-only cosign stand-in; set %s to a trusted_root.json file\n", EnvTrustedRoot)
		return 2
	}
	if len(args) == 0 {
		fmt.Fprintln(stderr, "testcosign: usage: cosign version | verify-blob --bundle B --certificate-identity-regexp R --certificate-oidc-issuer I FILE")
		return 2
	}
	switch args[0] {
	case "version":
		fmt.Fprintln(stdout, Version)
		return 0
	case "verify-blob":
		return verifyBlob(args[1:], rootPath, stderr)
	default:
		fmt.Fprintf(stderr, "testcosign: unsupported subcommand %q\n", args[0])
		return 2
	}
}

func verifyBlob(args []string, rootPath string, stderr io.Writer) int {
	flags, files, err := parseFlags(args)
	if err != nil {
		fmt.Fprintf(stderr, "testcosign: verify-blob: %v\n", err)
		return 2
	}
	if len(files) != 1 {
		fmt.Fprintf(stderr, "testcosign: verify-blob: want one artifact path, got %d\n", len(files))
		return 2
	}
	if err := verifyOne(rootPath, flags["bundle"], flags["certificate-identity-regexp"], flags["certificate-oidc-issuer"], files[0]); err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	fmt.Fprintln(stderr, "Verified OK")
	return 0
}

var wantFlags = []string{"bundle", "certificate-identity-regexp", "certificate-oidc-issuer"}

// parseFlags accepts exactly the three flags, each once, as "--flag value" or
// "--flag=value", and returns the remaining positional arguments.
func parseFlags(args []string) (map[string]string, []string, error) {
	flags := map[string]string{}
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			rest = append(rest, a)
			continue
		}
		name, val, hasVal := strings.Cut(strings.TrimPrefix(a, "--"), "=")
		known := false
		for _, w := range wantFlags {
			known = known || w == name
		}
		if !known {
			return nil, nil, fmt.Errorf("unknown flag --%s", name)
		}
		if _, dup := flags[name]; dup {
			return nil, nil, fmt.Errorf("flag --%s given twice", name)
		}
		if !hasVal {
			if i+1 >= len(args) {
				return nil, nil, fmt.Errorf("flag --%s needs a value", name)
			}
			i++
			val = args[i]
		}
		if val == "" {
			return nil, nil, fmt.Errorf("flag --%s is empty", name)
		}
		flags[name] = val
	}
	for _, w := range wantFlags {
		if _, ok := flags[w]; !ok {
			return nil, nil, fmt.Errorf("missing flag --%s", w)
		}
	}
	return flags, rest, nil
}

// verifyOne mirrors internal/verify.VerifyChecksums (one tlog entry and one
// observer timestamp), minus the SCT requirement: virtual Sigstore
// certificates carry no SCTs.
func verifyOne(rootPath, bundlePath, identityRegexp, issuer, file string) error {
	trusted, err := root.NewTrustedRootFromPath(rootPath)
	if err != nil {
		return fmt.Errorf("load trusted root: %w", err)
	}
	b, err := bundle.LoadJSONFromPath(bundlePath)
	if err != nil {
		return fmt.Errorf("load bundle: %w", err)
	}
	f, err := os.Open(file)
	if err != nil {
		return fmt.Errorf("open artifact: %w", err)
	}
	defer f.Close()
	v, err := verify.NewVerifier(trusted, verify.WithTransparencyLog(1), verify.WithObserverTimestamps(1))
	if err != nil {
		return fmt.Errorf("new verifier: %w", err)
	}
	ci, err := verify.NewShortCertificateIdentity(issuer, "", "", identityRegexp)
	if err != nil {
		return fmt.Errorf("certificate identity: %w", err)
	}
	if _, err := v.Verify(b, verify.NewPolicy(verify.WithArtifact(f), verify.WithCertificateIdentity(ci))); err != nil {
		return errors.New("verifying blob: " + err.Error())
	}
	return nil
}
