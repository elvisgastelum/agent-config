package planrepo

// fileRemotes lets git reach a file remote, for tests with two clones and a bare repository. No release
// build can set it: only planrepotest calls AllowFileRemotes, only tests import that package, and the
// linker leaves out a function that nothing calls. TestReleaseBuildHasNoFileRemotes checks all of this.
var fileRemotes bool

// AllowFileRemotes makes every clone reach file remotes, and nothing else, until the test ends. The
// remote of a clone must still be an https or ssh URL, which the git config of the test rewrites to
// the file URL with url.<base>.insteadOf.
func AllowFileRemotes(t interface{ Cleanup(func()) }) {
	old := fileRemotes
	fileRemotes = true
	t.Cleanup(func() { fileRemotes = old })
}
