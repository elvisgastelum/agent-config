package browsertest

import (
	"context"
	_ "embed"
	"strings"

	"github.com/chromedp/cdproto/cdp"
	cdppage "github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

//go:embed testdata/axe/axe.min.js
var axeSource string

// axeCheck runs the rules of WCAG 2.2 AA. target-size is off by default.
const axeCheck = `axe.run(document, {
	runOnly: {type: 'tag', values: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa']},
	rules: {'target-size': {enabled: true}},
	resultTypes: ['violations', 'incomplete'],
}).then((results) => {
	const short = (list) => list.map((r) => ({
		id: r.id, impact: r.impact, helpUrl: r.helpUrl,
		nodes: r.nodes.map((n) => ({target: String(n.target), failureSummary: n.failureSummary})),
	}));
	return {violations: short(results.violations), incomplete: short(results.incomplete)};
})`

// finding is one rule of axe with the elements it is about.
type finding struct {
	ID      string `json:"id"`
	Impact  string `json:"impact"`
	HelpURL string `json:"helpUrl"`
	Nodes   []struct {
		Target         string `json:"target"`
		FailureSummary string `json:"failureSummary"`
	} `json:"nodes"`
}

type findings struct {
	Violations []finding `json:"violations"`
	Incomplete []finding `json:"incomplete"`
}

// restPage brings the page to how it stays. A part of the home page fades in when it comes into the window,
// also by a late change of the layout or by a scroll of axe. After a jump to the end no part waits for that.
// The scroll position comes back, and what animates ends. Two frames let the page follow each step.
const restPage = `(async () => {
	const frames = () => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done)));
	if (document.body.classList.contains('home')) {
		const y = scrollY;
		scrollTo(0, document.documentElement.scrollHeight);
		await frames();
		scrollTo(0, y);
	}
	await frames();
	document.getAnimations().forEach(a => a.finish());
	await frames();
	return true;
})()`

// runAxe lets the page rest, so that it reads no color in the middle of an animation, and runs axe in an
// isolated world: the content security policy of the page stays on, and the page does not see axe.
func (p *page) runAxe() findings {
	p.t.Helper()
	if p.noScript {
		p.t.Fatal("axe cannot check a page with NoScript")
	}
	await[bool](p, restPage)
	var world runtime.ExecutionContextID
	p.run(chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		tree, err := cdp.Call(ctx, t, cdppage.GetFrameTree, cdp.Empty{})
		if err != nil {
			return err
		}
		created, err := cdp.Call(ctx, t, cdppage.CreateIsolatedWorld,
			cdppage.CreateIsolatedWorldParams{FrameID: tree.FrameTree.Frame.ID})
		world = created.ExecutionContextID
		return err
	}))
	inWorld := func(params *runtime.EvaluateParams) { params.ContextID = world }
	if _, err := chromedp.Run(p.ctx, chromedp.Evaluate[chromedp.Void](axeSource, inWorld)); err != nil {
		p.t.Fatal(err)
	}
	found, err := chromedp.Run(p.ctx, chromedp.Evaluate[findings](axeCheck, inWorld, chromedp.EvalAwaitPromise))
	if err != nil {
		p.t.Fatal(err)
	}
	return found
}

// axe gives the accessibility violations of the page.
func (p *page) axe() []finding {
	p.t.Helper()
	return p.runAxe().Violations
}

// checkAxe fails the test for each violation. It only logs what axe cannot decide, such as contrast over a
// gradient.
func (p *page) checkAxe() {
	p.t.Helper()
	found := p.runAxe()
	for _, v := range found.Violations {
		for _, n := range v.Nodes {
			p.t.Errorf("axe %s (%s) %s\n%s\n%s", v.ID, v.Impact, v.HelpURL, n.Target, n.FailureSummary)
		}
	}
	for _, v := range found.Incomplete {
		targets := make([]string, len(v.Nodes))
		for i, n := range v.Nodes {
			targets[i] = n.Target
		}
		p.t.Logf("axe cannot decide %s: %s", v.ID, strings.Join(targets, "; "))
	}
}
