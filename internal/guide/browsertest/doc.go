// Package browsertest checks the built website of the guide in headless Chrome: behavior, and accessibility
// with axe-core. It has only tests, so neither chromedp nor axe is in the release binary or in the site.
//
// Run it with
//
//	AGI_TEST_CHROME=/path/to/chrome go test -count=1 ./internal/guide/browsertest
//
// With the variable set, Chrome is required. Without it, the tests use a Chrome on PATH, or skip. The
// sandbox of Chrome is always on.
//
// To test an area of the page, add a test file for it, such as navbar_test.go: open gives a page in the view
// that a test asks for, and its methods act on it and check it.
package browsertest
