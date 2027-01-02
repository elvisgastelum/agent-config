package browsertest

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	cdplog "github.com/chromedp/cdproto/log"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"

	"github.com/elvisgastelum/agent-config/internal/cli"
	"github.com/elvisgastelum/agent-config/internal/guide/book"
	"github.com/elvisgastelum/agent-config/internal/guide/serve"
	"github.com/elvisgastelum/agent-config/internal/guide/web"
	"github.com/elvisgastelum/agent-config/internal/paths"
	// The guide has no items without the catalog.
	_ "github.com/elvisgastelum/agent-config/internal/items/all"
)

// chromeVar names the Chrome to test with, and makes it required.
const chromeVar = "AGI_TEST_CHROME"

// limit bounds the start of Chrome, and the life of each page.
const limit = 30 * time.Second

// findChrome is the Chrome of the variable, or else the first one on PATH, or "".
func findChrome(getenv func(string) string, lookPath func(string) (string, error)) (path string, required bool) {
	if path := getenv(chromeVar); path != "" {
		return path, true
	}
	for _, name := range []string{"google-chrome-stable", "google-chrome", "chromium", "chromium-browser", "chrome"} {
		if path, err := lookPath(name); err == nil {
			return path, false
		}
	}
	return "", false
}

// closers stop what the tests started, last first.
var closers []func()

func TestMain(m *testing.M) {
	code := m.Run()
	for i := len(closers) - 1; i >= 0; i-- {
		closers[i]()
	}
	os.Exit(code)
}

// output keeps what Chrome prints, to show why it did not start.
type output struct {
	mu   sync.Mutex
	text []byte
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.text = append(o.text, p...)
	if extra := len(o.text) - 4096; extra > 0 {
		o.text = o.text[extra:]
	}
	return len(p), nil
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return string(o.text)
}

// startChrome starts the one browser of the tests, at the first call.
var startChrome = sync.OnceValues(func() (context.Context, error) {
	path, _ := findChrome(paths.FromOS().Var, exec.LookPath)
	printed := &output{}
	options := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(path),
		// As root, chromedp adds --no-sandbox by itself unless this flag is set. The sandbox stays on.
		chromedp.Flag("no-sandbox", false),
		chromedp.CombinedOutput(printed),
	)
	// Not a context with a timeout: the browser lives as long as the context of its first run. The timer
	// bounds the whole start, with the first tab.
	life, stop := context.WithCancel(context.Background())
	allocator, cancelAllocator := chromedp.NewExecAllocator(life, options...)
	browser, cancel := chromedp.NewContext(allocator)
	timer := time.AfterFunc(limit, stop)
	err := chromedp.Do(browser)
	if !timer.Stop() {
		err = fmt.Errorf("it did not start within %v", limit)
	}
	if err != nil {
		cancel()
		cancelAllocator() // waits for the output
		stop()
		return nil, fmt.Errorf("cannot start Chrome %s: %w\n%s", path, err, printed)
	}
	closers = append(closers, func() {
		ctx, done := context.WithTimeout(browser, 10*time.Second)
		defer done()
		_ = chromedp.Cancel(ctx)
		cancelAllocator() // kills a Chrome that did not close
		stop()
	})
	return browser, nil
})

// startSite builds the site and serves it with the handler of `agi guide --serve`, at the first call. It
// gives the address.
var startSite = sync.OnceValues(func() (string, error) {
	files, err := cli.GuideSite("0.0.0-test", time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancel(context.Background())
	out, in := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		in.CloseWithError(serve.Run(ctx, serve.Options{Files: files, Out: in}))
	}()
	closers = append(closers, func() {
		cancel()
		<-done
	})
	lines := bufio.NewScanner(out)
	for lines.Scan() {
		if address, found := strings.CutPrefix(lines.Text(), "Serving on "); found {
			go func() { _, _ = io.Copy(io.Discard, out) }()
			return address, nil
		}
	}
	return "", errors.Join(errors.New("the server gave no address"), lines.Err())
})

// chrome is the browser of the tests. Without one, the test fails when Chrome is required, and else skips.
func chrome(t *testing.T) context.Context {
	t.Helper()
	path, required := findChrome(paths.FromOS().Var, exec.LookPath)
	if path == "" {
		t.Skip("no Chrome: set " + chromeVar)
	}
	browser, err := startChrome()
	switch {
	case err != nil && required:
		t.Fatal(err)
	case err != nil:
		t.Skip(err)
	}
	return browser
}

// The widths of a view.
const (
	narrow int64 = 320
	wide   int64 = 1280
)

// view is how a person sees a page.
type view struct {
	Lang  book.Lang // the language of the page; zero is English
	Dark  bool      // the theme of the system, so it works without JavaScript; a person picks with [data-theme-toggle]
	Width int64     // of the window; zero is wide

	NoScript      bool // JavaScript is off
	Print         bool // as on paper
	ReducedMotion bool // the system asks for less motion
}

// page is one tab with a page of the site.
type page struct {
	t        *testing.T
	ctx      context.Context
	noScript bool

	mu       sync.Mutex
	problems []string // errors of the page
}

// set is an action that sends a command of the protocol.
func set[P, R any](command cdp.Command[P, R], params P) chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		_, err := cdp.Call(ctx, t, command, params)
		return err
	})
}

// open shows the page at path, such as "start/why.html", in a new tab that shares nothing with other tabs.
// An error on the page fails the test at its end.
func open(t *testing.T, path string, v view) *page {
	t.Helper()
	browser := chrome(t)
	address, err := startSite()
	if err != nil {
		t.Fatal(err)
	}
	if v.Lang == "" {
		v.Lang = book.English
	}
	if v.Width == 0 {
		v.Width = wide
	}
	p := &page{t: t, noScript: v.NoScript}
	tab, closeTab := chromedp.NewContext(browser, chromedp.WithNewBrowserContext(), chromedp.WithListener(p.listen))
	ctx, cancel := context.WithTimeout(tab, limit)
	p.ctx = ctx
	t.Cleanup(func() {
		p.settle()
		closeTab()
		cancel()
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, problem := range p.problems {
			t.Error(problem)
		}
	})

	media, scheme, motion := "screen", "light", "no-preference"
	if v.Print {
		media = "print"
	}
	if v.Dark {
		scheme = "dark"
	}
	if v.ReducedMotion {
		motion = "reduce"
	}
	p.run(
		set(emulation.SetDeviceMetricsOverride, emulation.SetDeviceMetricsOverrideParams{
			Width: v.Width, Height: 800, DeviceScaleFactor: 1,
		}),
		// Always all of them, so that the settings of this computer do not matter.
		set(emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{Media: media, Features: []*emulation.MediaFeature{
			{Name: "prefers-color-scheme", Value: scheme},
			{Name: "prefers-reduced-motion", Value: motion},
		}}),
		set(emulation.SetScriptExecutionDisabled, emulation.SetScriptExecutionDisabledParams{Value: v.NoScript}),
	)
	url := address + web.Folder(v.Lang) + path
	response, err := chromedp.Run(p.ctx, chromedp.NavigateResponse(url))
	switch {
	case err != nil:
		t.Fatal(err)
	case response == nil || response.Status != http.StatusOK:
		t.Fatalf("%s did not answer 200: %+v", url, response)
	}
	if !v.NoScript {
		// A font that arrives late changes the size of the text, so measures wait for it.
		if _, err := chromedp.Run(p.ctx, chromedp.Evaluate[bool](`document.fonts.ready.then(() => true)`, chromedp.EvalAwaitPromise)); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

// settle lets the pending tasks of the page run, so that late errors arrive before the tab closes.
func (p *page) settle() {
	if p.ctx.Err() != nil {
		return
	}
	js := `new Promise(done => setTimeout(done))`
	if p.noScript {
		js = `0` // timers may not run
	}
	_, _ = chromedp.Run(p.ctx, chromedp.Evaluate[any](js, chromedp.EvalAwaitPromise))
}

// listen notes uncaught exceptions, console.error and logged errors, such as a refusal of the content
// security policy.
func (p *page) listen(event any) {
	var problem string
	switch e := event.(type) {
	case *runtime.EventExceptionThrown:
		d := e.ExceptionDetails
		problem = fmt.Sprintf("uncaught exception: %s (%s)", d.Text, d.URL)
		if d.Exception != nil {
			problem += ": " + d.Exception.Description
		}
	case *runtime.EventConsoleAPICalled:
		if e.Type != runtime.ConsoleAPICalledTypeError {
			return
		}
		problem = "console.error:"
		for _, arg := range e.Args {
			problem += " " + cmp.Or(arg.Description, string(arg.Value), string(arg.UnserializableValue))
		}
	case *cdplog.EventEntryAdded:
		if e.Entry.Level != cdplog.EntryLevelError {
			return
		}
		problem = fmt.Sprintf("logged error: %s (%s)", e.Entry.Text, e.Entry.URL)
	default:
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.problems = append(p.problems, problem)
}

// run does the actions on the page.
func (p *page) run(actions ...chromedp.Action[chromedp.Void]) {
	p.t.Helper()
	if err := chromedp.Do(p.ctx, actions...); err != nil {
		p.t.Fatal(err)
	}
}

// value is what the JavaScript expression js gives on the page, also without JavaScript on the page.
func value[T any](p *page, js string) T {
	p.t.Helper()
	v, err := chromedp.Run(p.ctx, chromedp.Evaluate[T](js))
	if err != nil {
		p.t.Fatalf("%s: %v", js, err)
	}
	return v
}

// noSidewaysScroll checks that the page is not wider than the window.
func (p *page) noSidewaysScroll() {
	p.t.Helper()
	w := value[[2]int](p, `[document.documentElement.scrollWidth, document.documentElement.clientWidth]`)
	if w[0] > w[1] {
		p.t.Errorf("the page scrolls sideways: scrollWidth %d, clientWidth %d", w[0], w[1])
	}
}
