package run

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/ticket"
)

// at is a project whose T-001 is in review on a branch that origin has, with one
// run: line for each of lines; SHA in them stands for the branch's commit.
// setup is shell text that runs on main first.
func at(t *testing.T, setup string, lines ...string) (p *project, sha string) {
	t.Helper()
	p = newProject(t, `end clean`, map[string]string{"4-in-review/T-001-x.md": ticketText("T-001", "IN REVIEW", unattended, "")})
	if setup != "" {
		p.byHand(setup)
	}
	script := `git switch -qc feat/T-001-x; echo x > code; git add code; git commit -qm "feat: x (T-001)"; git push -q origin feat/T-001-x; git rev-parse HEAD; git switch -q main
`
	for _, line := range lines {
		script += `echo "- 2026-01-01 — run: ` + strings.ReplaceAll(line, "SHA", "$(git rev-parse feat/T-001-x)") + `" >> tickets/4-in-review/T-001-x.md
`
	}
	return p, p.byHand(script + "echo > seeded")
}

const (
	cleanReview  = "review 1 clean, leaves SHA"
	cleanCertify = "certify 1 clean, leaves SHA"
)

// verifiedOnce is a project whose T-001 only has to be published. Main has no
// code that the branch lacks.
func verifiedOnce(t *testing.T, ciText string) (*project, string) {
	t.Helper()
	p, _ := at(t, "", cleanReview)
	write(t, filepath.Join(p.dir, "ci.sh"), ciText)
	sha := p.byHand(`git switch -qc feat/T-001-x origin/feat/T-001-x; git merge -q --no-edit origin/main; git push -q origin feat/T-001-x; git rev-parse HEAD; git switch -q main
echo "- 2026-01-01 — run: review 2 clean, leaves $(git rev-parse feat/T-001-x)
- 2026-01-01 — run: certify 1 clean, leaves $(git rev-parse feat/T-001-x)" >> tickets/4-in-review/T-001-x.md`)
	return p, sha
}

func (p *project) mustRun() *Report {
	p.t.Helper()
	r, err := p.run(nil)
	if err != nil {
		p.t.Fatalf("%v\nstdout:\n%s", err, p.out.String())
	}
	return r
}

func (p *project) text() string { p.t.Helper(); return p.tickets()["T-001"].Text }

func (p *project) lacks(what, text string, wants ...string) {
	p.t.Helper()
	for _, w := range wants {
		if strings.Contains(text, w) {
			p.t.Errorf("%s has %q:\n%s", what, w, text)
		}
	}
}

func (p *project) session(text string) { write(p.t, filepath.Join(p.dir, "session.sh"), text) }

// ownCommits adds a commit to T-001's branch on origin, as the user would.
const ownCommits = `git switch -q feat/T-001-x; echo mine > mine; git add mine; git commit -qm mine; git push -q origin feat/T-001-x; git rev-parse HEAD; git switch -q main; `

// reworkOnly is a rework without commits, and clean reviews.
const reworkOnly = `case $verb in rework) to 4-in-review "IN REVIEW"; save; end done ;; *) end clean ;; esac`

func TestCertify(t *testing.T) {
	isolate(t)
	t.Setenv("PICKLE_TEST_TOKEN", "sk-not-a-real-one")
	t.Setenv("PICKLE_TEST_PIN_TOKEN", "12345678")
	cases := map[string]func(t *testing.T){
		// Starting.
		"gh cannot open the origin": func(t *testing.T) {
			p := newProject(t, `end clean`, readyTicket())
			write(t, filepath.Join(p.dir, "permission"), "READ")
			if _, err := p.run(nil); err == nil || !strings.Contains(err.Error(), "may not write to the origin") {
				t.Errorf("err = %v", err)
			}
			if p.out.Len() > 0 {
				t.Errorf("it started: %s", p.out.String())
			}
		},

		// The commands and the certifying review.
		"a command fails on the branch only": func(t *testing.T) {
			p, sha := at(t, `echo 'build = "echo made > built"
test = "cat built; test ! -e code || { echo x; echo \"## History\"; echo; echo \"- 2026-01-01 — run: certified abc as u\"; echo a\\\\|b; pwd; exit 3; }"' >> pickle.toml`, cleanReview)
			p.session(`exit 1`)
			if _, err := p.run(nil); err == nil || !strings.Contains(err.Error(), "no JSON") { // the rework
				t.Fatal(err)
			}
			// main got a commit after the branch was cut, so it is merged in first.
			tk := p.tickets()["T-001"]
			tip := p.tip()
			p.wantIn("the ticket", tk.Text, "run: update 1 done, leaves "+tip, "run: checks 1 blocking, leaves "+tip,
				"### pickle run, ", " — commit "+tip, "| L1 | blocking | correctness | — | `cat built;", "exit status 3", "\n    made\n    x\n    ## History\n", "IN REVIEW → REWORK: ")
			p.lacks("the ticket", tk.Text, filepath.Dir(p.dir), os.Getenv("HOME"))
			if tk.Dir != "5-rework" || sha == tip || readRecord(flow.Default(), tk.Text).stage != unreviewed {
				t.Errorf("in %s at %s", tk.Dir, tip)
			}
			p.lacks("stdout", p.out.String(), "certify T-001: session started")
		},
		"a command fails on main too": func(t *testing.T) {
			p, _ := at(t, `echo 'test = "echo no tool; exit 127"' >> pickle.toml`, cleanReview)
			_, err := p.run(nil)
			if err == nil || !strings.Contains(err.Error(), "also fails on main") || !strings.Contains(err.Error(), "no tool") {
				t.Errorf("err = %v", err)
			}
			if tk := p.tickets()["T-001"]; tk.Dir != "4-in-review" || strings.Contains(tk.Text, "run: checks") {
				t.Errorf("recorded in %s:\n%s", tk.Dir, tk.Text)
			}
			p.unlocked()
		},
		"a command runs out of time": func(t *testing.T) {
			p, _ := at(t, `echo 'test = "test ! -e code || sleep 60"' >> pickle.toml`, cleanReview)
			p.session(`exit 1`)
			_, _ = p.run(func(o *Options) { o.Timeout = 3 * time.Second })
			p.wantIn("the ticket", p.text(), "run: checks 1 blocking", "timed out after 3s")
		},
		"main conflicts with the branch": func(t *testing.T) {
			p, sha := at(t, "", cleanReview)
			p.byHand(`echo other > code`)
			p.session(`exit 1`)
			if _, err := p.run(nil); err == nil {
				t.Fatal("want an error")
			}
			tk := p.tickets()["T-001"]
			p.wantIn("the ticket", tk.Text, "run: update 1 blocking, leaves "+sha, "| L1 | blocking | other | — | main has new code that conflicts", "conflicts in code |")
			if tk.Dir != "5-rework" || p.tip() != sha {
				t.Errorf("in %s at %s, want %s", tk.Dir, p.tip(), sha)
			}
		},
		"the certifying review moves the branch": func(t *testing.T) {
			p, _ := verifiedOnce(t, "")
			p.byHand(`echo "- 2026-01-01 — run: review 3 clean, leaves $(git rev-parse origin/feat/T-001-x)" >> tickets/4-in-review/T-001-x.md`)
			tip := p.git("rev-parse", "feat/T-001-x")
			p.session(`git switch -q feat/T-001-x; echo y > y; git add y; git commit -qm y; git switch -q main; end clean`)
			p.mustRun()
			tk := p.tickets()["T-001"]
			p.wantIn("the ticket", tk.Text, "run: certify failed, attempt 1: moved the branch", "run: certify failed, attempt 2: moved the branch")
			p.wantIn("the hold", tk.Hold(), "2 certify attempts failed")
			if p.tip() != tip {
				t.Error("the commit was kept")
			}
		},
		"a certifying review that breaks off keeps nothing": func(t *testing.T) {
			p, sha := at(t, "", cleanReview, "update 1 done, leaves SHA")
			p.session(`[ $verb = certify ] || exit 1
once="$(dirname "$origin")/once"; [ -e "$once" ] && end clean && exit; touch "$once"
git switch -q feat/T-001-x; echo y > y; git add y; git commit -qm y; git switch -q main; end stopped`)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certify failed, attempt 1: stopped", "run: certify 1 clean, leaves "+p.tip(), "run: certified "+p.tip())
			p.lacks("the ticket", p.text(), "run: review 2")
			if names := p.git("ls-tree", "--name-only", p.tip()); strings.Contains(names, "y\n") || p.tip() == sha {
				t.Errorf("kept: %s", names)
			}
		},
		"the certifying review blocks": func(t *testing.T) {
			p, _ := at(t, "", cleanReview)
			p.session(`case $verb in certify) to 5-rework REWORK; save; end blocking ;; *) exit 1 ;; esac`)
			if _, err := p.run(nil); err == nil {
				t.Fatal("want an error")
			}
			tk := p.tickets()["T-001"]
			p.wantIn("the ticket", tk.Text, "run: certify 1 blocking, leaves "+p.tip())
			if tk.Dir != "5-rework" || len(readPulls(p.dir)) > 0 {
				t.Errorf("in %s, pull requests %v", tk.Dir, readPulls(p.dir))
			}
		},

		// CI.
		"CI fails once": func(t *testing.T) {
			p, sha := verifiedOnce(t, `runs() { [ -e reruns ] && run ci completed success || run ci completed failure; }`)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified "+sha+" as ")
			p.lacks("the ticket", p.text(), "no checks")
			if b, _ := os.ReadFile(filepath.Join(p.dir, "reruns")); string(b) != "x\n" {
				t.Errorf("re-runs: %q", b)
			}
		},
		"GitHub reports the first attempt for a while": func(t *testing.T) {
			p, sha := verifiedOnce(t, `attempt() { echo 1; }; runs() { [ $look -gt 4 ] && run ci completed success || run ci completed failure; }`)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified "+sha+" as ")
			if b, _ := os.ReadFile(filepath.Join(p.dir, "reruns")); string(b) != "x\n" {
				t.Errorf("re-runs: %q", b)
			}
		},
		"CI fails twice": func(t *testing.T) {
			p, sha := verifiedOnce(t, `runs() { run ci completed failure; }`)
			p.session(`exit 1`)
			if _, err := p.run(nil); err == nil {
				t.Fatal("want an error")
			}
			p.wantIn("the ticket", p.text(), "run: checks 1 blocking, leaves "+sha, "CI fails: `ci`", "actions/runs/5/job/7", "\n    ci    step    boom in CI\n")
			if dir := p.tickets()["T-001"].Dir; dir != "5-rework" {
				t.Errorf("in %s", dir)
			}
		},
		"a status that is not from Actions fails": func(t *testing.T) {
			p, _ := verifiedOnce(t, `statuses() { status lint error; }`)
			p.session(`exit 1`)
			_, _ = p.run(nil)
			p.wantIn("the ticket", p.text(), "run: checks 1 blocking", "CI fails: `lint`", "https://ci.example/1")
			if _, err := os.Stat(filepath.Join(p.dir, "reruns")); err == nil {
				t.Error("it was re-run")
			}
		},
		"a workflow file is broken": func(t *testing.T) {
			p, _ := verifiedOnce(t, `none; suites() { suite completed failure 0 github-actions; }`)
			p.session(`exit 1`)
			_, _ = p.run(nil)
			p.wantIn("the ticket", p.text(), "CI fails: `a workflow that did not start`", "/pull/1 |")
		},
		"the failure is on the second page": func(t *testing.T) {
			p, _ := verifiedOnce(t, `runs() { run ci completed success; run late completed failure https://x.example/9 other; }`)
			p.session(`exit 1`)
			_, _ = p.run(nil)
			p.wantIn("the ticket", p.text(), "CI fails: `late`", "https://x.example/9")
		},
		"a cancelled workflow has a twin": func(t *testing.T) {
			p, sha := verifiedOnce(t, `suites() { suite completed success 1 github-actions; printf '{"check_suites":[{"id":8,"status":"completed","conclusion":"cancelled","latest_check_runs_count":0,"app":{"slug":"github-actions"}}]}'; }
twins() { echo '{"workflow_runs":[{"check_suite_id":7,"workflow_id":3,"conclusion":"success"},{"check_suite_id":8,"workflow_id":3,"conclusion":"cancelled"}]}'; }`)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified "+sha)
		},
		"a workflow times out before its first job": func(t *testing.T) {
			p, _ := verifiedOnce(t, `none; suites() { suite completed timed_out 0 github-actions; }`)
			p.session(`exit 1`)
			_, _ = p.run(nil)
			p.wantIn("the ticket", p.text(), "run: checks 1 blocking", "CI fails: `a workflow that did not start`")
		},
		"no checks at all": func(t *testing.T) {
			p, sha := verifiedOnce(t, `none; suites() { suite queued "" 0 dependabot; }`)
			report := p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified "+sha+" as https://github.com/o/demo/pull/1, no checks\n")
			if c := report.Plan.Certified; len(c) != 1 || !c[0].NoChecks {
				t.Errorf("certified: %+v", c)
			}
		},
		"an app that never reports is no check to wait for": func(t *testing.T) {
			p, sha := verifiedOnce(t, `suites() { suite completed success 1 github-actions; suite queued "" 0 dependabot; }`)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified "+sha+" as https://github.com/o/demo/pull/1\n")
		},
		"rules that the plan does not offer": func(t *testing.T) {
			p, sha := verifiedOnce(t, `rules() { echo '{"message":"Upgrade"}'; fail "Upgrade to GitHub Pro (HTTP 403)"; }; protection() { echo '{}'; fail "Branch not protected (HTTP 404)"; }`)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified "+sha)
		},
		"a rate limit is not an answer": func(t *testing.T) {
			p, _ := verifiedOnce(t, `rules() { fail "API rate limit exceeded (HTTP 403)"; }`)
			if _, err := p.run(nil); err == nil || !strings.Contains(err.Error(), "rate limit") {
				t.Errorf("err = %v", err)
			}
			p.lacks("the ticket", p.text(), "run: certified", "run: checks")
			p.unlocked()
		},
		"two failed questions are forgiven": func(t *testing.T) {
			p, sha := verifiedOnce(t, `runs() { case $look in 1|2|4|5) fail "HTTP 502" ;; 3) run ci in_progress "" ;; *) run ci completed success ;; esac; }`)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified "+sha)
		},
		"three failed questions end the run": func(t *testing.T) {
			p, _ := verifiedOnce(t, `runs() { fail "HTTP 502"; }`)
			if _, err := p.run(nil); err == nil || !strings.Contains(err.Error(), "HTTP 502") {
				t.Errorf("err = %v", err)
			}
			if b, _ := os.ReadFile(filepath.Join(p.dir, "looks")); string(b) != "3\n" {
				t.Errorf("asked %s times", b)
			}
		},

		// Main moves on.
		"main gains code after the certificate": func(t *testing.T) {
			p, sha := verifiedOnce(t, "")
			p.mustRun()
			p.byHand(`echo x >> tickets/NOTES.md`)
			p.mustRun() // bookkeeping is no code
			p.lacks("the ticket", p.text(), "run: update")
			p.byHand(`echo > other`)
			p.mustRun()
			tip := p.git("rev-parse", "feat/T-001-x")
			p.wantIn("the ticket", p.text(), "run: update 1 done, leaves "+tip, "run: certify 2 clean, leaves "+tip, "run: certified "+tip+" as https://github.com/o/demo/pull/1")
			if got := p.git("rev-parse", tip+"^1"); got != sha || len(readPulls(p.dir)) != 1 {
				t.Errorf("first parent %s, want %s; %d pull requests", got, sha, len(readPulls(p.dir)))
			}
		},
		"main gains code while CI runs": func(t *testing.T) {
			p, sha := verifiedOnce(t, "")
			write(t, filepath.Join(p.dir, "ci.sh"), `runs() { [ $look = 1 ] && { d=$(mktemp -d); git clone -q origin.git "$d/c"; (cd "$d/c"; echo > other; git add other; git commit -qm other; git push -q origin main); rm -rf "$d"; }; run ci completed success; }`)
			p.mustRun()
			p.lacks("the ticket", p.text(), "run: certified "+sha)
			p.wantIn("the ticket", p.text(), "run: certified "+p.git("rev-parse", "feat/T-001-x"))
		},

		// What the user does on GitHub.
		"merged at the certificate": func(t *testing.T) {
			p, sha := verifiedOnce(t, "")
			p.mustRun()
			p.settle(1, "MERGED")
			p.mustRun()
			tk := p.tickets()["T-001"]
			p.wantIn("the ticket", tk.Text, "IN REVIEW → DONE: PR #1 was merged", " — merged to main (PR #1, "+p.pull(1).MergeCommit["oid"][:7]+")", "run: merged "+sha+" as https://github.com/o/demo/pull/1")
			if tk.Dir != "6-done" {
				t.Errorf("in %s", tk.Dir)
			}
		},
		"merged with more commits, and no branch is left": func(t *testing.T) {
			p, _ := verifiedOnce(t, "")
			p.mustRun()
			mine := p.byHand(ownCommits + `echo > note`)
			p.settle(1, "MERGED")
			p.git("update-ref", "-d", "refs/heads/feat/T-001-x")
			trusted, _ := p.clones()
			if err := os.RemoveAll(filepath.Dir(trusted)); err != nil { // another machine
				t.Fatal(err)
			}
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: merged "+mine, "merged to main (PR #1, ")
		},
		"merged while the certifying review runs": func(t *testing.T) {
			p, _ := verifiedOnce(t, "")
			p.mustRun()
			p.byHand(`echo > other`)
			p.session(`touch "$(dirname "$origin")/running"; while [ ! -e "$(dirname "$origin")/go" ]; do sleep 0.05; done; end clean`)
			ended := make(chan error, 1)
			go func() { _, err := p.run(nil); ended <- err }()
			for {
				if _, err := os.Stat(filepath.Join(p.dir, "running")); err == nil {
					break
				}
				select {
				case err := <-ended:
					t.Fatalf("the run ended: %v", err)
				case <-time.After(20 * time.Millisecond):
				}
			}
			// What is on GitHub lacks the update the loop just made.
			p.settle(1, "MERGED")
			write(t, filepath.Join(p.dir, "go"), "")
			if err := <-ended; err != nil {
				t.Fatal(err)
			}
			tk := p.tickets()["T-001"]
			if len(readPulls(p.dir)) != 1 || tk.Dir != "6-done" {
				t.Errorf("%d pull requests, ticket in %s\n%s", len(readPulls(p.dir)), tk.Dir, tk.Text)
			}
			p.wantIn("the ticket", tk.Text, "run: merged "+p.pull(1).Head)
		},
		"squash-merged without the loop's last update": func(t *testing.T) {
			p, _ := verifiedOnce(t, "")
			p.mustRun()
			p.byHand(`echo > other`)
			p.session(`exit 1`)
			if _, err := p.run(nil); err == nil { // it made the update and stopped at the review
				t.Fatal("want an error")
			}
			p.wantIn("the ticket", p.text(), "run: update 1 done")
			p.squash(1, "")
			p.mustRun()
			if dir := p.tickets()["T-001"].Dir; dir != "6-done" || len(readPulls(p.dir)) != 1 {
				t.Errorf("in %s, pull requests %+v", dir, readPulls(p.dir))
			}
		},
		"the merge is taken back": func(t *testing.T) {
			p, _ := verifiedOnce(t, "")
			p.mustRun()
			before := p.git("rev-parse", "main")
			p.settle(1, "MERGED")
			p.git("update-ref", "refs/heads/main", before)
			p.mustRun()
			p.wantIn("the hold", p.tickets()["T-001"].Hold(), "main does not contain that commit")
			p.answer()
			p.session(reworkOnly)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified "+p.tip()+" as https://github.com/o/demo/pull/2")
		},
		"merged at an older commit": func(t *testing.T) {
			p, _ := verifiedOnce(t, "")
			p.mustRun()
			p.settle(1, "MERGED")
			sha := p.byHand(`git switch -q feat/T-001-x; echo more > more; git add more; git commit -qm more; git push -q origin feat/T-001-x; git rev-parse HEAD; git switch -q main
echo "- 2026-01-01 — run: review 3 clean, leaves $(git rev-parse feat/T-001-x)" >> tickets/4-in-review/T-001-x.md`)
			p.mustRun()
			tk := p.tickets()["T-001"]
			if tk.Dir != "4-in-review" || len(readPulls(p.dir)) != 2 || p.pull(2).Head != p.tip() {
				t.Errorf("in %s, pull requests %+v", tk.Dir, readPulls(p.dir))
			}
			if ok, err := func() (bool, error) { tr, _ := p.clones(); l := &loop{trusted: tr}; return l.contains(p.tip(), sha) }(); !ok || err != nil {
				t.Errorf("the new commit is not in the pull request: %v", err)
			}
		},
		"merged after a rewrite": func(t *testing.T) {
			p, sha := verifiedOnce(t, "")
			p.mustRun()
			p.byHand(`git switch -q feat/T-001-x; git reset -q --hard origin/main; echo rewritten > code; git add code; git commit -qm rewritten; git push -qf origin feat/T-001-x; git switch -q main; echo > note`)
			p.settle(1, "MERGED")
			p.mustRun()
			hold := p.tickets()["T-001"].Hold()
			p.wantIn("the hold", hold, "PR #1 was merged at ", sha[:7])
			// The answer settles it.
			p.answer()
			p.session(`case $verb in rework) git switch -q feat/T-001-x; echo z > z; git add z; git commit -qm z; git switch -q main; to 4-in-review "IN REVIEW"; save; end done ;; *) end clean ;; esac`)
			p.mustRun()
			if tk := p.tickets()["T-001"]; tk.Hold() != "" || len(readPulls(p.dir)) != 2 {
				t.Errorf("hold %q, pull requests %+v", tk.Hold(), readPulls(p.dir))
			}
		},
		"main fails after the merge": func(t *testing.T) {
			p, _ := at(t, `echo 'test = "test ! -e broken || { echo it broke; exit 5; }"' >> pickle.toml`, cleanReview)
			p.mustRun()
			p.settle(1, "MERGED")
			p.byHand(`echo > broken`)
			_, err := p.run(nil)
			if err == nil || !strings.Contains(err.Error(), "fails on main after PR #1 was merged: exit status 5") || !strings.Contains(err.Error(), "it broke") {
				t.Errorf("err = %v", err)
			}
			tk := p.tickets()["T-001"]
			p.wantIn("the ticket", tk.Text, "run: merged "+p.pull(1).Head)
			p.wantIn("the hold", tk.Hold(), "after PR #1 was merged")
			if tk.Dir != "5-rework" {
				t.Errorf("in %s", tk.Dir)
			}
			p.unlocked()
		},
		"closed, answered and opened again": func(t *testing.T) {
			p, _ := verifiedOnce(t, "")
			p.mustRun()
			p.settle(1, "CLOSED")
			p.mustRun()
			p.wantIn("the hold", p.tickets()["T-001"].Hold(), "PR #1 was closed without a merge, at ")
			p.answer()
			p.session(`case $verb in rework) to 4-in-review "IN REVIEW"; save; end done ;; *) end clean ;; esac`)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified "+p.tip()+" as https://github.com/o/demo/pull/2")
		},
		"an answer about PR #1 does not settle PR #12": func(t *testing.T) {
			p, sha := verifiedOnce(t, "")
			p.byHand(`echo '- 2026-01-01 — hold answered: "PR #1 was closed without a merge, at ` + sha[:7] + `." — yes' >> tickets/4-in-review/T-001-x.md`)
			prs := make([]fakePull, 12)
			for i := range prs {
				prs[i] = fakePull{Number: i + 1, State: "CLOSED", Branch: "feat/other", Head: sha, URL: "u"}
			}
			prs[0].Branch, prs[11].Branch = "feat/T-001-x", "feat/T-001-x"
			writePulls(p.dir, prs)
			p.mustRun()
			p.wantIn("the hold", p.tickets()["T-001"].Hold(), "PR #12 was closed without a merge, at ")
		},
		"a fork uses the same branch name": func(t *testing.T) {
			p, sha := verifiedOnce(t, "")
			writePulls(p.dir, []fakePull{{Number: 1, State: "CLOSED", Branch: "feat/T-001-x", Head: sha, Fork: true, URL: "u"}})
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified "+sha+" as https://github.com/o/demo/pull/2")
		},
		"your commits after the certificate": func(t *testing.T) {
			p, _ := verifiedOnce(t, "")
			p.mustRun()
			mine := p.byHand(ownCommits + `echo x >> tickets/NOTES.md`)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: review 3 clean, leaves "+mine, "run: certified "+mine+" as https://github.com/o/demo/pull/1")
		},
		"a rework rebases what was pushed": func(t *testing.T) {
			p, _ := verifiedOnce(t, `runs() { [ -e fixed ] && run ci completed success || run ci completed failure; }`)
			p.session(`case $verb in rework) git switch -q feat/T-001-x; git reset -q --hard origin/main; echo again > code; git add code; git commit -qm "feat: again (T-001)"
git switch -q main; to 4-in-review "IN REVIEW"; save; touch "$(dirname "$origin")/fixed"; end done ;; *) end clean ;; esac`)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: checks 1 blocking", "run: rework 1 done", "run: certified "+p.tip()+" as https://github.com/o/demo/pull/1")
			if p.pull(1).Head != p.tip() {
				t.Error("the rebased branch was not pushed")
			}
		},
		"the lock is lost before the branch is pushed": func(t *testing.T) {
			p := newProject(t, cleanRun, readyTicket())
			// After the loop compared the lock, so only --atomic keeps the branch out.
			write(t, filepath.Join(p.dir, "origin.git/hooks/pre-receive"), `#!/bin/sh
grep -q refs/heads/feat || exit 0
unset GIT_QUARANTINE_PATH GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES
git update-ref refs/pickle/loop "$(git commit-tree -m thief 'main^{tree}')"
`)
			if _, err := p.run(nil); err == nil || !strings.Contains(err.Error(), "git push") {
				t.Errorf("err = %v", err)
			}
			if p.git("log", "-1", "--format=%s", lockRef) != "thief" {
				t.Error("the other loop's lock was removed")
			}
			if refs := p.git("for-each-ref", "refs/heads/feat"); refs != "" || len(readPulls(p.dir)) > 0 {
				t.Errorf("pushed: %s", refs)
			}
		},
		"closed, answered and reopened": func(t *testing.T) {
			p, _ := verifiedOnce(t, "")
			p.mustRun()
			p.settle(1, "CLOSED")
			p.mustRun()
			p.answer()
			p.settle(1, "OPEN")
			p.session(reworkOnly)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified "+p.tip()+" as https://github.com/o/demo/pull/1")
		},
		"closed, reopened, certified and closed again": func(t *testing.T) {
			p, _ := verifiedOnce(t, "")
			p.mustRun()
			p.settle(1, "CLOSED")
			p.mustRun()
			p.answer()
			p.settle(1, "OPEN")
			p.session(reworkOnly)
			p.mustRun()
			p.settle(1, "CLOSED")
			if r := p.mustRun(); len(r.Plan.Certified) > 0 {
				t.Errorf("certified: %+v", r.Plan.Certified)
			}
			p.wantIn("the hold", p.tickets()["T-001"].Hold(), "PR #1 was closed without a merge, at ")
		},
		"a repair removes what a squash merge brought": func(t *testing.T) {
			p, _ := at(t, `echo 'test = "test ! -e y || test ! -e note"' >> pickle.toml`, cleanReview)
			p.byHand(`git switch -q feat/T-001-x; echo y > y; git add y; git commit -qm y; git push -q origin feat/T-001-x; git switch -q main; echo x >> tickets/NOTES.md`)
			p.mustRun()
			p.squash(1, "")
			if _, err := p.run(nil); err == nil || !strings.Contains(err.Error(), "after PR #1 was merged") {
				t.Fatal(err)
			}
			p.answer()
			p.session(`case $verb in rework) git switch -q feat/T-001-x; git rm -q y; git commit -qm "fix: drop y"; git switch -q main; to 4-in-review "IN REVIEW"; save; end done ;; *) end clean ;; esac`)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified "+p.tip()+" as https://github.com/o/demo/pull/2")
			if names := strings.Fields(p.git("ls-tree", "--name-only", p.tip())); slices.Contains(names, "y") || !slices.Contains(names, "note") || !slices.Contains(names, "code") {
				t.Errorf("the branch has %q", names)
			}
		},
		"a repair after main changed other squashed code": func(t *testing.T) {
			p, _ := at(t, `echo z > z; echo 'test = "test ! -e y || test ! -e note"' >> pickle.toml`, cleanReview)
			p.byHand(`git switch -q feat/T-001-x; echo y > y; git add y; git commit -qm y; git push -q origin feat/T-001-x; git switch -q main; echo x >> tickets/NOTES.md`)
			p.mustRun()
			// GitHub's "rebase and merge": every commit again, none of them the same.
			p.land(1, `for c in $(git rev-list --reverse --no-merges HEAD..origin/feat/T-001-x); do git cherry-pick "$c" >&2; git commit -q --amend -m "again $c"; done`,
				`git rm -q z; echo changed > code; git commit -qam later`)
			if _, err := p.run(nil); err == nil || !strings.Contains(err.Error(), "after PR #1 was merged") {
				t.Fatal(err)
			}
			p.answer()
			p.session(`case $verb in rework) git switch -q feat/T-001-x; git rm -q y; git commit -qm "fix: drop y"; git switch -q main; to 4-in-review "IN REVIEW"; save; end done ;; *) end clean ;; esac`)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified "+p.tip()+" as https://github.com/o/demo/pull/2")
			if diff := p.git("diff", "--name-status", "main", p.tip(), "--", ".", ":(exclude)tickets"); diff != "D\ty" {
				t.Errorf("the pull request changes %q", diff)
			}
		},
		"squash-merged, and main edits the same lines": func(t *testing.T) {
			p, _ := verifiedOnce(t, "")
			p.mustRun()
			p.byHand(`echo 1 > other`)
			p.session(`exit 1`)
			_, _ = p.run(nil) // makes the update and stops at the review
			p.wantIn("the ticket", p.text(), "run: update 1 done")
			p.squash(1, `echo 2 > other; echo 2 > code; git commit -qam later`)
			p.mustRun()
			if tk := p.tickets()["T-001"]; tk.Dir != "6-done" {
				t.Errorf("in %s:\n%s", tk.Dir, tk.Text)
			}
		},
		"a reverted merge still counts as one": func(t *testing.T) {
			p, _ := verifiedOnce(t, "")
			p.mustRun()
			p.squash(1, `git revert --no-edit HEAD >&2`)
			p.mustRun()
			if tk := p.tickets()["T-001"]; tk.Dir != "6-done" {
				t.Errorf("in %s, hold %q", tk.Dir, tk.Hold())
			}
		},
		"a third commit after a merge replaced the first": func(t *testing.T) {
			p, _ := verifiedOnce(t, "")
			p.mustRun()
			more := func(n int, change string) {
				t.Helper()
				p.settle(n, "MERGED")
				p.byHand(`git switch -q feat/T-001-x; ` + change + `; git add --all; git commit -qm more; git push -q origin feat/T-001-x; git switch -q main
echo "- 2026-01-01 — run: review 9 clean, leaves $(git rev-parse feat/T-001-x)" >> tickets/4-in-review/T-001-x.md`)
				p.mustRun()
			}
			// The second pull request begins by reverting the first, as a rework may.
			more(1, `git merge -q --no-ff --no-edit origin/main; git revert --no-edit -m 1 "$(cat "$(dirname "$0")/oid")" >&2; echo 2 > code2`)
			more(2, `echo 3 > code3`)
			p.wantIn("the ticket", p.text(), "run: certified "+p.tip()+" as https://github.com/o/demo/pull/3")
		},
		"the branch is moved back after a failed review": func(t *testing.T) {
			p, sha := verifiedOnce(t, "")
			p.mustRun()
			mine := p.byHand(ownCommits + `echo x >> tickets/NOTES.md`)
			p.session(`once="$(dirname "$origin")/once"; [ -e "$once" ] && exit 1; touch "$once"; end stopped`)
			if _, err := p.run(nil); err == nil {
				t.Fatal("want an error")
			}
			p.git("update-ref", "refs/heads/feat/T-001-x", sha)
			p.session(`end clean`)
			p.mustRun()
			p.wantIn("the hold", p.tickets()["T-001"].Hold(), movedBack(mine))
		},
		"an answer names the open pull request": func(t *testing.T) {
			p, _ := verifiedOnce(t, "")
			p.mustRun()
			p.byHand(`git mv tickets/4-in-review/T-001-x.md tickets/5-rework/; echo '- 2026-01-01 — IN REVIEW → REWORK: held: What now?
- 2026-01-01 — hold answered: "What now?" — see my comments on PR #1' >> tickets/5-rework/T-001-x.md`)
			p.session(reworkOnly)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: rework 1 done")
			if len(readPulls(p.dir)) != 1 || p.pull(1).Head != p.tip() {
				t.Errorf("pull requests %+v", readPulls(p.dir))
			}
		},
		"the branch is moved back": func(t *testing.T) {
			p, sha := verifiedOnce(t, "")
			p.mustRun()
			p.git("update-ref", "refs/heads/feat/T-001-x", sha+"^")
			report := p.mustRun()
			p.wantIn("the hold", p.tickets()["T-001"].Hold(), movedBack(sha))
			if len(report.Plan.Certified) > 0 {
				t.Errorf("certified: %+v", report.Plan.Certified)
			}
			// The answer lets the ticket go on.
			p.answer()
			p.session(reworkOnly)
			p.mustRun()
			if tk := p.tickets()["T-001"]; tk.Hold() != "" || p.pull(1).Head != p.tip() {
				t.Errorf("hold %q, pull request at %s, want %s", tk.Hold(), p.pull(1).Head, p.tip())
			}
			// It counts for one time only.
			p.git("update-ref", "refs/heads/feat/T-001-x", sha+"^")
			p.mustRun()
			p.wantIn("the hold", p.tickets()["T-001"].Hold(), movedBack(sha))
		},
		"the branch is moved back, seen from another machine": func(t *testing.T) {
			p, sha := verifiedOnce(t, "")
			p.mustRun()
			trusted, _ := p.clones()
			if _, err := git(trusted, "update-ref", takenRef+"T-001", sha+"^"); err != nil { // from before
				t.Fatal(err)
			}
			p.git("update-ref", "refs/heads/feat/T-001-x", sha+"^")
			p.mustRun()
			p.wantIn("the hold", p.tickets()["T-001"].Hold(), movedBack(sha))
		},
		"the branch is moved back under an update": func(t *testing.T) {
			p, sha := verifiedOnce(t, "")
			p.mustRun()
			p.byHand(`echo > other`)
			p.session(`exit 1`)
			_, _ = p.run(nil) // makes the update and stops at the review
			p.wantIn("the ticket", p.text(), "run: update 1 done")
			p.git("update-ref", "refs/heads/feat/T-001-x", sha+"^")
			p.mustRun()
			p.wantIn("the hold", p.tickets()["T-001"].Hold(), movedBack(sha))
		},
		"the branch is moved back during a rework": func(t *testing.T) {
			p, sha := verifiedOnce(t, `runs() { run ci completed failure; }`)
			p.session(`exit 1`)
			_, _ = p.run(nil)
			p.git("update-ref", "refs/heads/feat/T-001-x", sha+"^")
			p.mustRun()
			p.wantIn("the hold", p.tickets()["T-001"].Hold(), movedBack(sha))
		},
		"merged after the loop fetched main": func(t *testing.T) {
			p, _ := at(t, `echo 'test = "test ! -e broken"' >> pickle.toml`, cleanReview)
			p.mustRun()
			write(t, filepath.Join(p.dir, "on-list.sh"), `d=$(mktemp -d); git clone -q origin.git "$d/c"
(cd "$d/c"; git config user.name u; git config user.email u@localhost; git merge -q --no-ff --no-edit origin/feat/T-001-x; echo > broken; git add broken; git commit -qm broken; git push -q origin main)
sed "s/\"OPEN\"/\"MERGED\"/; s/\"mergeCommit\":null/\"mergeCommit\":{\"oid\":\"$(git -C origin.git rev-parse main)\"}/" prs.json > new; mv new prs.json; rm -rf "$d"`)
			if _, err := p.run(nil); err == nil || !strings.Contains(err.Error(), "fails on main after PR #1 was merged") {
				t.Errorf("err = %v", err)
			}
			if dir := p.tickets()["T-001"].Dir; dir != "5-rework" {
				t.Errorf("in %s", dir)
			}
		},
		"the sandbox stops working after the merge": func(t *testing.T) {
			p, _ := at(t, `echo 'test = "test -e code"' >> pickle.toml`, cleanReview)
			sandbox := filepath.Join(p.dir, "sandbox")
			write(t, sandbox, "#!/bin/sh\ncase \"$*\" in *'-c test -e code'|*'-c true') [ -e '"+p.dir+"/down' ] && { echo 'no daemon' >&2; exit 125; } ;; esac\nexec \"$@\"\n")
			p.byHand(`sed -i.bak 's#^sandbox = .*#sandbox = ["` + sandbox + `"]#' pickle.toml; rm pickle.toml.bak`)
			p.mustRun()
			p.settle(1, "MERGED")
			write(t, filepath.Join(p.dir, "down"), "")
			before := p.text()
			if _, err := p.run(nil); err == nil || !strings.Contains(err.Error(), "the sandbox does not work any more") || !strings.Contains(err.Error(), "no daemon") {
				t.Errorf("err = %v", err)
			}
			if p.text() != before {
				t.Errorf("recorded:\n%s", p.text())
			}
			if err := os.Remove(filepath.Join(p.dir, "down")); err != nil {
				t.Fatal(err)
			}
			p.mustRun()
			if dir := p.tickets()["T-001"].Dir; dir != "6-done" {
				t.Errorf("in %s", dir)
			}
		},
		"a failing command prints a credential": func(t *testing.T) {
			p, _ := at(t, `echo 'test = "test ! -e code || { env | grep PICKLE_TEST_; exit 1; }"' >> pickle.toml`, cleanReview)
			p.session(`exit 1`)
			_, _ = p.run(nil)
			p.wantIn("the ticket", p.text(), "PICKLE_TEST_TOKEN=***")
			p.lacks("the ticket", p.text(), "sk-not-a-real-one")
		},
		"a session that breaks prints a credential": func(t *testing.T) {
			p, _ := at(t, "", cleanReview)
			p.session(`echo "token sk-not-a-real-one"; exit 1`)
			if _, err := p.run(nil); err == nil || !strings.Contains(err.Error(), "token ***") {
				t.Errorf("err = %v", err)
			}
		},
		"a reply has a credential's digits in a number": func(t *testing.T) {
			p, sha := verifiedOnce(t, "")
			p.byHand(`echo "- 2026-01-01 — run: review 3 clean, leaves $(git rev-parse origin/feat/T-001-x)" >> tickets/4-in-review/T-001-x.md`)
			p.session(`echo '{"subtype":"success","cost":12345678,"structured_output":{"outcome":"clean","summary":"s"}}'`)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified "+sha)
		},
		"two tickets in review keep their own branches": func(t *testing.T) {
			p, sha := at(t, "", cleanReview)
			p.byHand(`echo 'wip_in_review = 2' >> pickle.toml
sed "s/T-001/T-002/g; s/` + sha + `/$(git rev-parse main)/" tickets/4-in-review/T-001-x.md > tickets/4-in-review/T-002-x.md
git switch -qc feat/T-002-x; echo two > two; git add two; git commit -qm "feat: two (T-002)"; git push -q origin feat/T-002-x; git switch -q main`)
			trusted, _ := p.clones()
			// What the certifying review left there, before the push replaces it.
			write(t, filepath.Join(p.dir, "origin.git/hooks/pre-receive"), `#!/bin/sh
grep -q refs/heads/feat/T-001 || exit 0
unset $(git rev-parse --local-env-vars) GIT_QUARANTINE_PATH
git -C "`+trusted+`" rev-parse refs/pickle/taken/T-001 > "`+p.dir+`/taken"
`)
			p.mustRun()
			if b, _ := os.ReadFile(filepath.Join(p.dir, "taken")); strings.TrimSpace(string(b)) != sha {
				t.Errorf("taken for T-001: %q, want %s", b, sha)
			}
		},

		// Who pushes.
		"a rework rewrites a branch that is yours to push": func(t *testing.T) {
			p := newProject(t, `case $verb in
implement) git switch -qc feat/T-001-x origin/main; echo b > .github/b; git add --all; git commit -qm "feat: x (T-001)"; git switch -q main; to 4-in-review "IN REVIEW"; save; end done ;;
rework) git switch -q feat/T-001-x; git reset -q --hard origin/main; echo c > .github/b; git add --all; git commit -qm "feat: again (T-001)"; git switch -q main; to 4-in-review "IN REVIEW"; save; end done ;;
*) end clean ;; esac`, readyTicket())
			p.byHand(`mkdir .github; echo a > .github/a`)
			push := func() {
				t.Helper()
				lines := p.mustRun().Push["T-001"]
				if len(lines) != 2 {
					t.Fatalf("push = %q\nstdout:\n%s", lines, p.out.String())
				}
				p.byHand(strings.Join(lines, "\n") + "\necho x >> tickets/NOTES.md")
			}
			push()
			write(t, filepath.Join(p.dir, "ci.sh"), `runs() { [ "$(git -C origin.git show feat/T-001-x:.github/b)" = c ] && run ci completed success || run ci completed failure; }`)
			push()
			// The same commands work in the round after a rewrite.
			write(t, filepath.Join(p.dir, "ci.sh"), `runs() { [ "$(git -C origin.git show feat/T-001-x:.github/b)" = d ] && run ci completed success || run ci completed failure; }`)
			p.session(`case $verb in rework) git switch -q feat/T-001-x; echo d > .github/b; git commit -qam "feat: more (T-001)"; git switch -q main; to 4-in-review "IN REVIEW"; save; end done ;; *) end clean ;; esac`)
			push()
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: rework 2 done", "run: certified "+p.tip()+" as https://github.com/o/demo/pull/1")
		},
		"a rework drops the last commit of a branch that is yours to push": func(t *testing.T) {
			p := newProject(t, `case $verb in
implement) git switch -qc feat/T-001-x origin/main; echo b > .github/b; git add --all; git commit -qm "feat: x (T-001)"; echo c > .github/b; git commit -qam c; git switch -q main; to 4-in-review "IN REVIEW"; save; end done ;;
rework) git switch -q feat/T-001-x; git reset -q --hard HEAD^; git switch -q main; to 4-in-review "IN REVIEW"; save; end done ;;
*) end clean ;; esac`, readyTicket())
			p.byHand(`mkdir .github; echo a > .github/a`)
			write(t, filepath.Join(p.dir, "ci.sh"), `runs() { [ "$(git -C origin.git show feat/T-001-x:.github/b)" = c ] && run ci completed failure || run ci completed success; }`)
			for _, then := range []string{"echo x >> tickets/NOTES.md", "echo > other"} { // main gains code after the second push
				lines := p.mustRun().Push["T-001"]
				if len(lines) != 2 {
					t.Fatalf("push = %q\nstdout:\n%s", lines, p.out.String())
				}
				p.byHand(strings.Join(lines, "\n") + "\n" + then)
			}
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: rework 1 done", "run: certified "+p.tip()+" as https://github.com/o/demo/pull/1")
		},
		"a new branch in a project with workflows": func(t *testing.T) {
			p := newProject(t, cleanRun, readyTicket())
			p.byHand(`mkdir .github; echo a > .github/a`)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified "+p.tip())
		},
		"a merge brings main's workflow": func(t *testing.T) {
			p, _ := verifiedOnce(t, "")
			p.mustRun()
			p.byHand(`mkdir .github; echo a > .github/a`)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified "+p.tip()+" as")
			if p.pull(1).Head != p.tip() {
				t.Error("the merge was not pushed")
			}
		},
	}
	for name, change := range map[string]string{"new": `echo b > .github/b`, "deleted": `git rm -q .github/a`} {
		cases["a "+name+" workflow is yours to push"] = func(t *testing.T) {
			p := newProject(t, `case $verb in implement) git switch -qc feat/T-001-x origin/main; echo x > code; `+change+`; git add --all; git commit -qm "feat: x (T-001)"; git switch -q main
to 4-in-review "IN REVIEW"; save; end done ;; *) end clean ;; esac`, readyTicket())
			p.byHand(`mkdir .github; echo a > .github/a; echo k > .github/keep`)
			report := p.mustRun()
			trusted, _ := p.clones()
			want := "git fetch " + trusted + " feat/T-001-x:feat/T-001-x\ngit push origin feat/T-001-x"
			if got := strings.Join(report.Push["T-001"], "\n"); got != want || len(report.Plan.Unpushed) != 1 {
				t.Errorf("push = %q, want %q", got, want)
			}
			if refs := p.git("for-each-ref", "refs/heads/feat"); refs != "" {
				t.Errorf("pushed: %s", refs)
			}
			p.byHand(`git fetch -q "` + trusted + `" feat/T-001-x:feat/T-001-x; git push -q origin feat/T-001-x; echo x >> tickets/NOTES.md`)
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified "+p.tip())
			p.lacks("the ticket", p.text(), "run: certify 2")
			// Once it is there, the loop keeps the pull request up to date.
			p.byHand(`echo > other`)
			p.mustRun()
			if p.pull(1).Head != p.tip() {
				t.Error("the update was not pushed")
			}
		}
	}
	for name, c := range map[string]struct{ ci, want string }{
		"a required check never appears": {`runs() { run other completed success; }`, ": ci (required, not reported yet)"},
		"a check does not finish":        {`runs() { run ci in_progress ""; }`, ": ci"},
		"a suite does not finish":        {`suites() { suite queued "" 0 github-actions; }`, ": the checks of github-actions"},
		"a workflow needs approval":      {`none; suites() { suite completed action_required 0 github-actions; }`, ": a workflow without a job (action_required), which you have to approve or start again"},
		"a workflow was cancelled":       {`none; suites() { suite completed cancelled 0 github-actions; }`, ": a workflow without a job (cancelled), which you have to approve or start again"},
		"a skipped run is no twin": {`suites() { suite completed success 1 github-actions; printf '{"check_suites":[{"id":8,"status":"completed","conclusion":"cancelled","latest_check_runs_count":0,"app":{"slug":"github-actions"}}]}'; }
twins() { echo '{"workflow_runs":[{"check_suite_id":7,"workflow_id":3,"conclusion":"skipped"},{"check_suite_id":8,"workflow_id":3,"conclusion":"cancelled"}]}'; }`, ": a workflow without a job (cancelled), which you have to approve or start again"},
		"another workflow is no twin": {`suites() { suite completed success 1 github-actions; printf '{"check_suites":[{"id":8,"status":"completed","conclusion":"cancelled","latest_check_runs_count":0,"app":{"slug":"github-actions"}}]}'; }
twins() { echo '{"workflow_runs":[{"check_suite_id":7,"workflow_id":3,"conclusion":"success"},{"check_suite_id":8,"workflow_id":4,"conclusion":"cancelled"}]}'; }`, ": a workflow without a job (cancelled), which you have to approve or start again"},
	} {
		cases[name] = func(t *testing.T) {
			p, _ := verifiedOnce(t, c.ci)
			before := p.text()
			report, err := p.run(func(o *Options) { o.Timeout = time.Second })
			if err != nil {
				t.Fatal(err)
			}
			if w := report.Plan.Waiting; len(w) != 1 || !strings.HasPrefix(w[0].Reason, "CI did not finish within 1s on https://") || !strings.HasSuffix(w[0].Reason, c.want) {
				t.Errorf("waiting: %+v", w)
			}
			if p.text() != before {
				t.Errorf("recorded:\n%s", p.text())
			}
			write(t, filepath.Join(p.dir, "ci.sh"), "")
			p.mustRun()
			p.wantIn("the ticket", p.text(), "run: certified ")
		}
	}
	for name, fn := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fn(t)
		})
	}
}

func TestFitToCommit(t *testing.T) {
	t.Setenv("A_TOKEN", "abcd1234")
	t.Setenv("STRIPE_KEY", "abcd1234-prod")
	t.Setenv("SIGNING_KEY", "first line\nsecond line")
	t.Setenv("DB_PASSWORD", "short")
	l := &loop{work: "/w", trusted: "/t"}
	for in, want := range map[string]string{
		"abcd1234-prod abcd1234":                "*** ***",
		"first line\nsecond line":               "***",
		"first line second line":                "***",
		"a short text":                          "a short text",
		"postgres://me:pa55@db/x http://h:80/y": "postgres://***@db/x http://h:80/y",
		"postgres://me:pa<5\"5@db/x":            "postgres://***@db/x",
		"postgres://me:12/ab@db/x":              "postgres://***@db/x",
		"postgres://me@corp:pa/ss@db/x":         "postgres://***@db/x",
		"abcd\x1b[31m1234\x1b[0m":               "***",
		"redis://:p@ss/w@db":                    "redis://***@db",
		"https://ghp_abc@github.com/o/r a@b":    "https://***@github.com/o/r a@b",
		"http://h:80/list https://h/x@v1":       "http://h:80/list https://h/x@v1",
	} {
		if got := l.fitToCommit(in); got != want {
			t.Errorf("fitToCommit(%q) = %q, want %q", in, got, want)
		}
	}
}

// The text of a reply is masked, but not its JSON, which would no longer parse.
func TestReplyIsMasked(t *testing.T) {
	t.Setenv("PIN_TOKEN", "12345678")
	l := &loop{work: "/w", trusted: "/t"}
	r, err := readReply([]byte(`{"subtype":"success","cost":12345678,"structured_output":{"outcome":"clean","summary":"pin 12345678"}}`), "", nil, l.fitToCommit)
	if err != nil || r.outcome != "clean" || r.summary != "pin ***" {
		t.Errorf("reply %+v, err %v", r, err)
	}
}

func TestClip(t *testing.T) {
	for in, want := range map[string]string{
		"":                                     "",
		" \n\n":                                "",
		"a\r\nb\rc\n":                          "    a\n    b\n    c",
		"\x1b[31mred\x1b[0m\x07\t|":            "    red    |",
		"\xff":                                 "    ?",
		strings.Repeat("x\n", outputLines+5):   strings.TrimSuffix(strings.Repeat("    x\n", outputLines), "\n"),
		strings.Repeat("é", outputRunes) + "z": "    " + strings.Repeat("é", outputRunes-1) + "z",
	} {
		if got := clip(plain(in)); got != want {
			t.Errorf("clip(%.20q) = %q, want %q", in, got, want)
		}
	}
	text := (&loop{work: "/w", trusted: "/t"}).render(&ticket.Ticket{ID: "T-001"}, finding{sha: "abc", class: classOther, description: "a|b\nc", output: "```` x"})
	if !strings.Contains(text, `| a\|b c |`) || !strings.HasSuffix(text, "\n`````\n    ```` x\n`````") {
		t.Errorf("finding:\n%s", text)
	}
}
