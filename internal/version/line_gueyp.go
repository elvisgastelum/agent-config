package version

// This file exists only on the gueyp branch and is never merged into next or
// main. Its init makes every build of the gueyp branch's code a gueyp-line
// build, whatever -ldflags stamps into Line: goreleaser and make stamp
// "main" unless told otherwise, and a forgotten flag must not turn a gueyp
// build into one that trusts the main line's signing identities.
func init() {
	Line = LineGueyp
}
