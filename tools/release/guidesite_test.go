package release_test

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/paths"
)

const guideSite = "guide-site.yml"

// guideSiteStep is the index and the step of a job of guide-site.yml with this name.
func guideSiteStep(t *testing.T, job, name string) (int, map[string]any) {
	t.Helper()
	for i, step := range releaseJobSteps(t, workflowJobs(t, guideSite), job) {
		if step["name"] == name {
			return i, step
		}
	}
	t.Fatalf("%s job %s has no step %q", guideSite, job, name)
	return 0, nil
}

// TestGuideSiteTriggers pins what starts guide-site.yml: the end of a run of
// release.yml on main, and a run by hand that publishes nothing on its own.
func TestGuideSiteTriggers(t *testing.T) {
	triggers := workflowTriggers(t, guideSite)
	if got, want := slices.Sorted(maps.Keys(triggers)), []string{"workflow_dispatch", "workflow_run"}; !slices.Equal(got, want) {
		t.Errorf("%s triggers must be exactly %v, got %v", guideSite, want, got)
	}
	after := asMap(t, triggers["workflow_run"], "workflow_run")
	releaseName := loadYAML(t, repoPath(".github", "workflows", "release.yml"))["name"]
	for key, want := range map[string]any{"workflows": releaseName, "types": "completed", "branches": "main"} {
		if got, _ := after[key].([]any); len(got) != 1 || got[0] != want {
			t.Errorf("workflow_run.%s must be exactly [%v], got %v", key, want, after[key])
		}
	}
	inputs := asMap(t, asMap(t, triggers["workflow_dispatch"], "workflow_dispatch")["inputs"], "inputs")
	if deploy := asMap(t, inputs["deploy"], "inputs.deploy"); len(inputs) != 1 || deploy["type"] != "boolean" || deploy["default"] != false {
		t.Errorf("the only input must be deploy, a boolean that is off by default, got %v", inputs)
	}

	// A pull request of a fork can start a run that is named release and is on a branch main.
	cond, _ := asMap(t, workflowJobs(t, guideSite)["plan"], "jobs.plan")["if"].(string)
	want := "github.event_name == 'workflow_dispatch' || " +
		"(github.event.workflow_run.event == 'workflow_dispatch' && " +
		"github.event.workflow_run.conclusion == 'success' && " +
		"github.event.workflow_run.head_branch == 'main' && " +
		"github.event.workflow_run.head_repository.full_name == github.repository)"
	if cond != want {
		t.Errorf("jobs.plan.if must be\n%s\ngot\n%s", want, cond)
	}
}

// TestGuideSiteJobs pins the permissions and the runner of each job, and that
// the one that may publish runs no code of the repository.
func TestGuideSiteJobs(t *testing.T) {
	doc := loadYAML(t, repoPath(".github", "workflows", guideSite))
	if p, ok := doc["permissions"].(map[string]any); !ok || len(p) != 0 {
		t.Errorf("the permissions of the workflow must be {}, got %v", doc["permissions"])
	}
	permissions := map[string]map[string]any{
		"plan":   {"contents": "read", "actions": "read"},
		"build":  {"contents": "read"},
		"deploy": {"contents": "read", "pages": "write", "id-token": "write"},
	}
	jobs := workflowJobs(t, guideSite)
	if got, want := slices.Sorted(maps.Keys(jobs)), slices.Sorted(maps.Keys(permissions)); !slices.Equal(got, want) {
		t.Fatalf("%s must have exactly the jobs %v, got %v", guideSite, want, got)
	}
	pinned := regexp.MustCompile(`@[0-9a-f]{40}$`)
	for name, want := range permissions {
		job := asMap(t, jobs[name], "jobs."+name)
		if got := asMap(t, job["permissions"], name+" permissions"); !maps.Equal(got, want) {
			t.Errorf("job %s must have exactly the permissions %v, got %v", name, want, got)
		}
		for _, key := range []string{"continue-on-error", "defaults"} {
			if _, ok := job[key]; ok {
				t.Errorf("job %s must not set %s: an error stops it, under the shell of the workflow", name, key)
			}
		}
		if !onLabel(job, "ubuntu-latest") {
			t.Errorf("job %s must run on ubuntu-latest, got %v", name, job["runs-on"])
		}
		for i, step := range releaseJobSteps(t, jobs, name) {
			if uses, ok := step["uses"].(string); ok && !pinned.MatchString(uses) {
				t.Errorf("job %s steps[%d] must pin its action to a commit, got %s", name, i, uses)
			}
			if run, _ := step["run"].(string); strings.Contains(run, "${{") {
				t.Errorf("job %s steps[%d] must take values from env, not from an expression in its script", name, i)
			}
			for _, key := range []string{"continue-on-error", "shell"} {
				if _, ok := step[key]; ok {
					t.Errorf("job %s steps[%d] must not set %s: an error stops it, under the shell of the workflow", name, i, key)
				}
			}
		}
	}

	deploy := asMap(t, jobs["deploy"], "jobs.deploy")
	if got, want := deploy["if"], "needs.plan.outputs.tag != '' && github.ref == 'refs/heads/main'"; got != want {
		t.Errorf("jobs.deploy.if must be %q, got %v", want, got)
	}
	if needs, _ := deploy["needs"].([]any); !slices.Equal(needs, []any{"plan", "build"}) {
		t.Errorf("jobs.deploy must need plan and build, got %v", deploy["needs"])
	}
	if got := asMap(t, deploy["environment"], "deploy environment")["name"]; got != "github-pages" {
		t.Errorf("jobs.deploy must use the environment github-pages, got %v", got)
	}
	oneAtATime := map[string]any{"group": "guide-site-deploy", "cancel-in-progress": false, "queue": "max"}
	if got := asMap(t, deploy["concurrency"], "deploy concurrency"); !maps.Equal(got, oneAtATime) {
		t.Errorf("deploys must wait for each other and never cancel one: want %v, got %v", oneAtATime, got)
	}
	steps := releaseJobSteps(t, jobs, "deploy")
	step, uses := stepUses(steps, "actions/deploy-pages@")
	if len(steps) != 2 || uses == "" {
		t.Fatalf("jobs.deploy must only check the tag and deploy, got %d steps", len(steps))
	}
	if got := asMap(t, step["with"], "deploy-pages with")["artifact_name"]; got != "${{ needs.build.outputs.artifact }}" {
		t.Errorf("the deploy must take the artifact that build named, got %v", got)
	}
}

// alwaysRuns fails when a step can be left out. A step without `if` runs only
// after the ones before it passed.
func alwaysRuns(t *testing.T, step map[string]any) {
	t.Helper()
	if cond, ok := step["if"]; ok {
		t.Errorf("the step %q must have no if, got %v", step["name"], cond)
	}
}

// runsExactly fails unless the script of a step is these lines, so that no
// error in it is ignored.
func runsExactly(t *testing.T, step map[string]any, lines ...string) {
	t.Helper()
	run, _ := step["run"].(string)
	if want := strings.Join(lines, "\n"); strings.TrimSpace(run) != want {
		t.Errorf("the step %q must run\n%s\ngot\n%s", step["name"], want, run)
	}
}

// TestGuideSiteBuild pins that the site of the chosen ref is built and that
// EPUBCheck passes before anything is uploaded.
func TestGuideSiteBuild(t *testing.T) {
	steps := releaseJobSteps(t, workflowJobs(t, guideSite), "build")
	checkout, _ := stepUses(steps, "actions/checkout@")
	with := asMap(t, checkout["with"], "checkout with")
	if with["ref"] != "${{ needs.plan.outputs.ref }}" || with["persist-credentials"] != false {
		t.Errorf("the checkout must take the ref of plan and keep no token, got %v", with)
	}
	build, step := guideSiteStep(t, "build", "Build the site")
	runsExactly(t, step,
		`date="$(git show -s --format=%cI HEAD)"`,
		`go run ./tools/guidesite -out "$RUNNER_TEMP/site" -version "$VERSION" -date "$date"`)
	if got := asMap(t, step["env"], "build env")["VERSION"]; got != "${{ needs.plan.outputs.version }}" {
		t.Errorf("the site must show the version of plan, got %v", got)
	}
	alwaysRuns(t, step)
	check, step := guideSiteStep(t, "build", "Check the EPUBs")
	env := asMap(t, step["env"], "EPUBCheck env")
	sum, _ := env["EPUBCHECK_SHA256"].(string)
	if env["EPUBCHECK_VERSION"] != "5.4.0" || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(sum) {
		t.Errorf("EPUBCheck must be pinned by version and checksum, got %v", env)
	}
	runsExactly(t, step,
		`archive="epubcheck-${EPUBCHECK_VERSION}.zip"`,
		`curl -fsSL -o "$RUNNER_TEMP/$archive" "https://github.com/w3c/epubcheck/releases/download/v${EPUBCHECK_VERSION}/$archive"`,
		`echo "$EPUBCHECK_SHA256  $RUNNER_TEMP/$archive" | sha256sum --check --strict`,
		`unzip -q "$RUNNER_TEMP/$archive" -d "$RUNNER_TEMP"`,
		`for epub in "$RUNNER_TEMP"/site/*.epub; do`,
		`  java -jar "$RUNNER_TEMP/epubcheck-${EPUBCHECK_VERSION}/epubcheck.jar" "$epub"`,
		`done`)
	alwaysRuns(t, step)
	upload := slices.IndexFunc(steps, func(step map[string]any) bool {
		uses, _ := step["uses"].(string)
		return strings.HasPrefix(uses, "actions/upload-pages-artifact@")
	})
	if !(build < check && check < upload) {
		t.Fatalf("the order must be build (%d), check (%d), upload (%d)", build, check, upload)
	}
	if got, want := steps[upload]["if"], "needs.plan.outputs.tag != ''"; got != want {
		t.Errorf("a run that publishes nothing must upload nothing: if must be %q, got %v", want, got)
	}
	// A run that is started again must not have two artifacts of one name.
	_, step = guideSiteStep(t, "build", "Name the artifact")
	if got, want := step["run"], `echo "name=github-pages-$GITHUB_RUN_ATTEMPT" >> "$GITHUB_OUTPUT"`; got != want {
		t.Errorf("the name of the artifact must have the attempt: want %q, got %v", want, got)
	}
	if got := asMap(t, steps[upload]["with"], "upload with")["name"]; got != "${{ steps.artifact.outputs.name }}" {
		t.Errorf("the upload must use that name, got %v", got)
	}
}

// guideSiteRelease is a release as the API of GitHub lists it.
func guideSiteRelease(tag string, flags ...string) string {
	return `{"tag_name":"` + tag + `","draft":` + strconv.FormatBool(slices.Contains(flags, "draft")) +
		`,"prerelease":` + strconv.FormatBool(slices.Contains(flags, "prerelease")) + `}`
}

// runGuideSiteStep runs the script of a step as GitHub does, with a gh that
// answers `gh api` from the answers by path. It returns what the step wrote
// to GITHUB_OUTPUT and to the log.
func runGuideSiteStep(t *testing.T, step map[string]any, answers map[string]string, env ...string) (output, log string, err error) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the steps run under bash on Linux")
	}
	for _, tool := range []string{"bash", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
	doc := loadYAML(t, repoPath(".github", "workflows", guideSite))
	if shell := asMap(t, asMap(t, doc["defaults"], "defaults")["run"], "defaults.run")["shell"]; shell != "bash" {
		t.Fatalf("the steps must run with the shell bash, which sets pipefail, got %v", shell)
	}
	stable, _ := asMap(t, doc["env"], "env")["STABLE_TAGS"].(string)
	dir := t.TempDir()
	write := func(name, data string, mode os.FileMode) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), mode); err != nil {
			t.Fatal(err)
		}
	}
	asFile := strings.NewReplacer("/", "_", "?", "_", "=", "_", "&", "_")
	for path, answer := range answers {
		write(asFile.Replace(path), answer, 0o644)
	}
	write("output", "", 0o644)
	write("gh", `#!/usr/bin/env bash
shift
[ "$1" = --paginate ] && shift
file="$FAKE_GH/$(printf %s "$1" | tr '/?=&' '____')"
[ -f "$file" ] || { echo "gh: Not Found (HTTP 404): $1" >&2; exit 1; }
exec jq -r "$3" "$file"
`, 0o755)
	script, _ := step["run"].(string)
	cmd := exec.Command("bash", "-eo", "pipefail", "-c", "PATH=\"$FAKE_GH:$PATH\"\n"+script)
	cmd.Dir = dir
	cmd.Env = append(paths.FromOS().Environ(), "FAKE_GH="+dir, "STABLE_TAGS="+stable, "GITHUB_REPOSITORY=o/r",
		"GITHUB_SHA=0123456789abcdef0123456789abcdef01234567", "GITHUB_OUTPUT="+filepath.Join(dir, "output"))
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	written, readErr := os.ReadFile(filepath.Join(dir, "output"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	return string(written), string(out), err
}

const (
	guideSiteReleases = "repos/o/r/releases?per_page=100"
	guideSiteTools    = "repos/o/r/contents/tools?ref=refs/tags/"
	guideSiteRunJobs  = "repos/o/r/actions/runs/7/jobs"
)

// TestGuideSitePlan runs the step that decides what is built and published.
func TestGuideSitePlan(t *testing.T) {
	_, step := guideSiteStep(t, "plan", "Choose what to build")
	const (
		withGuide = `[{"name":"golden"},{"name":"guidesite"},{"name":"release"}]`
		noGuide   = `[{"name":"golden"},{"name":"guidesite-old"},{"name":"release"}]`
		released  = `{"jobs":[{"name":"goreleaser","conclusion":"success"},{"name":"attest-existing","conclusion":"skipped"}]}`
		attested  = `{"jobs":[{"name":"goreleaser","conclusion":"skipped"},{"name":"attest-existing","conclusion":"success"}]}`
		publishes = "ref=refs/tags/v0.40.0\ntag=v0.40.0\nversion=0.40.0\n"
	)
	// Newest first, as GitHub lists them: 0.39.1 is a later repair of an older line.
	releases := "[" + strings.Join([]string{
		guideSiteRelease("v0.42.0", "draft"),
		guideSiteRelease("v0.41.0-dev.1", "prerelease"),
		guideSiteRelease("v0.41.0-exp.2"),
		guideSiteRelease("v0.40.0-gueyp.1"),
		guideSiteRelease("v0.39.1"),
		guideSiteRelease("v0.40.0"),
		guideSiteRelease("v0.9.0"),
		guideSiteRelease("v1.0.0", "prerelease"),
	}, ",") + "]"
	tools := guideSiteTools + "v0.40.0"
	byHand := []string{"GITHUB_EVENT_NAME=workflow_dispatch", "RELEASE_RUN="}
	afterRelease := []string{"GITHUB_EVENT_NAME=workflow_run", "GITHUB_REF=refs/heads/main", "DEPLOY=", "RELEASE_RUN=7"}
	for _, tt := range []struct {
		name    string
		env     []string
		answers map[string]string
		output  string
		log     string
		fails   bool
	}{
		{
			name:   "by hand on a branch it builds that commit and asks GitHub nothing",
			env:    append(byHand, "GITHUB_REF=refs/heads/x", "DEPLOY=false"),
			output: "ref=0123456789abcdef0123456789abcdef01234567\nversion=0123456789ab\n",
		},
		{
			name:   "by hand on main without deploy it builds that commit",
			env:    append(byHand, "GITHUB_REF=refs/heads/main", "DEPLOY=false"),
			output: "ref=0123456789abcdef0123456789abcdef01234567\nversion=0123456789ab\n",
		},
		{
			name: "by hand with deploy on another branch",
			env:  append(byHand, "GITHUB_REF=refs/heads/next", "DEPLOY=true"),
			log:  "only from main", fails: true,
		},
		{
			name: "by hand with deploy on a tag named main",
			env:  append(byHand, "GITHUB_REF=refs/tags/main", "DEPLOY=true"),
			log:  "only from main", fails: true,
		},
		{
			name:    "by hand with deploy on main",
			env:     append(byHand, "GITHUB_REF=refs/heads/main", "DEPLOY=true"),
			answers: map[string]string{guideSiteReleases: releases, tools: withGuide},
			output:  publishes,
		},
		{
			name:    "by hand before a stable release has the guide",
			env:     append(byHand, "GITHUB_REF=refs/heads/main", "DEPLOY=true"),
			answers: map[string]string{guideSiteReleases: releases, tools: noGuide},
			log:     "::error title=Nothing published::v0.40.0 is the latest stable release and has no tools/guidesite", fails: true,
		},
		{
			name:    "by hand without a stable release",
			env:     append(byHand, "GITHUB_REF=refs/heads/main", "DEPLOY=true"),
			answers: map[string]string{guideSiteReleases: "[" + guideSiteRelease("v0.41.0-dev.1", "prerelease") + "]"},
			log:     "there is no stable release", fails: true,
		},
		{
			name:    "after a release",
			env:     afterRelease,
			answers: map[string]string{guideSiteRunJobs: released, guideSiteReleases: releases, tools: withGuide},
			output:  publishes,
		},
		{
			name:    "after a run that only attested",
			env:     afterRelease,
			answers: map[string]string{guideSiteRunJobs: attested, guideSiteReleases: releases, tools: withGuide},
			log:     "::notice title=Nothing published::the run of release.yml made no release",
		},
		{
			name:    "after a release without the guide",
			env:     afterRelease,
			answers: map[string]string{guideSiteRunJobs: released, guideSiteReleases: releases, tools: noGuide},
			log:     "::notice title=Nothing published::v0.40.0 is the latest stable release and has no tools/guidesite",
		},
		{
			name:    "GitHub does not answer for the jobs",
			env:     afterRelease,
			answers: map[string]string{guideSiteReleases: releases, tools: withGuide},
			log:     "HTTP 404", fails: true,
		},
		{
			name:    "GitHub does not answer for the releases",
			env:     afterRelease,
			answers: map[string]string{guideSiteRunJobs: released, tools: withGuide},
			log:     "HTTP 404", fails: true,
		},
		{
			name:    "GitHub does not answer for the files of the tag",
			env:     afterRelease,
			answers: map[string]string{guideSiteRunJobs: released, guideSiteReleases: releases},
			log:     "HTTP 404", fails: true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			output, log, err := runGuideSiteStep(t, step, tt.answers, tt.env...)
			if (err != nil) != tt.fails || output != tt.output || !strings.Contains(log, tt.log) {
				t.Errorf("err=%v output=%q log=%q, want fails=%v output=%q and a log with %q", err, output, log, tt.fails, tt.output, tt.log)
			}
		})
	}
	// The step above tells a release by the job of this name.
	job := asMap(t, workflowJobs(t, "release.yml")["goreleaser"], "release.yml jobs.goreleaser")
	if name, ok := job["name"]; ok {
		t.Errorf("release.yml job goreleaser must keep its id as its name for %s, got %v", guideSite, name)
	}
}

// TestGuideSiteDeployCheck runs the step that keeps an old build from
// replacing a newer site.
func TestGuideSiteDeployCheck(t *testing.T) {
	i, step := guideSiteStep(t, "deploy", "Require the latest stable release")
	if i != 0 {
		t.Errorf("the check must be the first step of deploy, got %d", i)
	}
	alwaysRuns(t, step)
	if got := asMap(t, step["env"], "check env")["TAG"]; got != "${{ needs.plan.outputs.tag }}" {
		t.Errorf("the check must take the tag that was built, got %v", got)
	}
	for _, tt := range []struct {
		name, releases, log string
		fails               bool
	}{
		{name: "still the latest", releases: "[" + guideSiteRelease("v0.40.0") + "," + guideSiteRelease("v0.41.0-dev.1") + "]"},
		{name: "a newer one came", releases: "[" + guideSiteRelease("v0.40.0") + "," + guideSiteRelease("v0.40.1") + "]", log: "this run built v0.40.0, but the latest stable release is v0.40.1", fails: true},
		{name: "the release is gone", releases: "[]", log: "the latest stable release is none", fails: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, log, err := runGuideSiteStep(t, step, map[string]string{guideSiteReleases: tt.releases}, "TAG=v0.40.0")
			if (err != nil) != tt.fails || !strings.Contains(log, tt.log) {
				t.Errorf("err=%v log=%q, want fails=%v and a log with %q", err, log, tt.fails, tt.log)
			}
		})
	}
}
