package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// actionsApp is the slug of the app behind GitHub Actions.
const actionsApp = "github-actions"

var actionsRunRE = regexp.MustCompile(`/actions/runs/(\d+)`)

// gh runs GitHub's CLI on the host, never in the sandbox. GH_REPO stands for -R
// in `gh api`; without either, gh would pick the parent repository of a fork.
func (l *loop) gh(stdin []byte, args ...string) ([]byte, error) {
	env := []string{"GH_REPO=" + l.origin, "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "NO_COLOR=1"}
	if l.ghHost != "" { // which gh api takes from neither
		env = append(env, "GH_HOST="+l.ghHost)
	}
	out, err := hostCommand(env, stdin, "gh", args...)
	if err != nil {
		err = fmt.Errorf("gh %s: %w", strings.Join(args[:min(2, len(args))], " "), err)
	}
	return out, err
}

// ghJSON reads what gh prints for args. With --paginate that is one document per
// page, so it returns all of them.
func ghJSON[T any](l *loop, args ...string) ([]T, error) {
	out, err := l.gh(nil, args...)
	if err != nil {
		return nil, err
	}
	var docs []T
	for d := json.NewDecoder(bytes.NewReader(out)); ; {
		var doc T
		if err := d.Decode(&doc); errors.Is(err, io.EOF) {
			return docs, nil
		} else if err != nil {
			return nil, fmt.Errorf("gh %s printed no valid JSON: %w", args[0], err)
		}
		docs = append(docs, doc)
	}
}

func rateLimited(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "rate limit")
}

// checkGitHub refuses to start without the access that publishing needs.
func (l *loop) checkGitHub() error {
	repos, err := ghJSON[struct{ ViewerPermission, URL string }](l, "repo", "view", l.origin, "--json", "nameWithOwner,viewerPermission,url")
	if err != nil {
		return fmt.Errorf("the loop opens pull requests with GitHub's CLI, which cannot open the origin — install gh and sign in with gh auth login: %w", err)
	}
	if len(repos) != 1 || !slices.Contains([]string{"ADMIN", "MAINTAIN", "WRITE"}, repos[0].ViewerPermission) {
		return errors.New("your GitHub sign-in (gh) may not write to the origin, so the loop could not open pull requests")
	}
	if u, err := url.Parse(repos[0].URL); err == nil {
		l.ghHost = u.Host
	}
	return nil
}

// pull is a pull request, with the fields pullFields asks for.
type pull struct {
	Number            int
	State             string // OPEN, CLOSED or MERGED
	HeadRefOid        string
	MergeCommit       struct{ Oid string }
	IsCrossRepository bool // from a fork
	URL               string
}

const pullFields = "number,state,headRefOid,mergeCommit,isCrossRepository,url"

// pulls lists the pull requests of a branch, newest first.
func (l *loop) pulls(branch string) ([]pull, error) {
	lists, err := ghJSON[[]pull](l, "pr", "list", "-R", l.origin, "--head", branch, "--base", l.base,
		"--state", "all", "--limit", "100", "--json", pullFields)
	all := slices.Concat(lists...)
	slices.SortFunc(all, func(a, b pull) int { return b.Number - a.Number })
	return all, err
}

// createPull opens a pull request and returns its URL.
func (l *loop) createPull(branch, title, body string) (string, error) {
	out, err := l.gh([]byte(body), "pr", "create", "-R", l.origin, "--base", l.base, "--head", branch, "--title", title, "--body-file", "-")
	if err != nil {
		return "", err
	}
	words := strings.Fields(string(out))
	if len(words) == 0 {
		return "", errors.New("gh pr create printed no URL")
	}
	return words[len(words)-1], nil
}

// check is a CI check that failed. run is its GitHub Actions run, or "".
type check struct{ name, link, run string }

// ci is the state of every check of one commit.
type ci struct {
	open   []string // what is still to come
	failed []check
	none   bool // nothing is required and nothing has appeared
}

func passes(conclusion string) bool {
	return slices.Contains([]string{"success", "neutral", "skipped"}, conclusion)
}

// readCI asks GitHub about commit sha, not about a pull request, so that a later
// push cannot pass for it. It re-runs a GitHub Actions run that failed the first
// time; rerun holds the ids of those it asked for.
func (l *loop) readCI(sha string, rerun map[string]bool) (ci, error) {
	var c ci
	at := "repos/{owner}/{repo}/commits/" + sha
	type app struct{ Slug string }
	runs, err := ghJSON[struct {
		Runs []struct {
			Name, Status, Conclusion string
			DetailsURL               string `json:"details_url"`
			App                      app
		} `json:"check_runs"`
	}](l, "api", "--paginate", at+"/check-runs?per_page=100")
	if err != nil {
		return c, err
	}
	suites, err := ghJSON[struct {
		Suites []struct {
			ID                 int64
			Status, Conclusion string
			Runs               int `json:"latest_check_runs_count"`
			App                app
		} `json:"check_suites"`
	}](l, "api", "--paginate", at+"/check-suites?per_page=100")
	if err != nil {
		return c, err
	}
	statuses, err := ghJSON[struct {
		Statuses []struct {
			Context, State string
			TargetURL      string `json:"target_url"`
		}
	}](l, "api", "--paginate", at+"/status?per_page=100")
	if err != nil {
		return c, err
	}
	required, err := l.requiredChecks()
	if err != nil {
		return c, err
	}

	present := map[string]bool{}
	for _, page := range runs {
		for _, r := range page.Runs {
			present[r.Name] = true
			failed := check{name: r.Name, link: r.DetailsURL}
			if m := actionsRunRE.FindStringSubmatch(r.DetailsURL); m != nil && r.App.Slug == actionsApp {
				failed.run = m[1]
			}
			open := r.Status != "completed"
			if !open && passes(r.Conclusion) {
				continue
			}
			if !open && failed.run != "" {
				if open, err = l.runAgain(failed.run, rerun); err != nil {
					return c, err
				}
			}
			if open {
				c.open = append(c.open, r.Name)
			} else {
				c.failed = append(c.failed, failed)
			}
		}
	}
	for _, page := range statuses {
		for _, s := range page.Statuses {
			present[s.Context] = true
			switch s.State {
			case "success":
			case "pending":
				c.open = append(c.open, s.Context)
			default:
				c.failed = append(c.failed, check{name: s.Context, link: s.TargetURL})
			}
		}
	}
	for _, page := range suites {
		for _, s := range page.Suites {
			switch {
			case s.App.Slug != actionsApp && s.Runs == 0:
				// The suite of an app that never reports stays queued for good.
			case s.Status != "completed":
				c.open = append(c.open, "the checks of "+s.App.Slug)
			case s.Runs > 0 || passes(s.Conclusion): // its checks were judged above
			case s.Conclusion == "action_required" || s.Conclusion == "cancelled":
				if s.Conclusion == "cancelled" {
					if twin, err := l.hasTwin(sha, s.ID); err != nil {
						return c, err
					} else if twin {
						continue
					}
				}
				c.open = append(c.open, "a workflow without a job ("+s.Conclusion+"), which you have to approve or start again")
			default:
				// A broken workflow file fails without a check to show for it.
				c.failed = append(c.failed, check{name: "a workflow that did not start"})
			}
		}
	}
	for _, name := range required {
		if !present[name] {
			c.open = append(c.open, name+" (required, not reported yet)")
		}
	}
	slices.Sort(c.open)
	c.open = slices.Compact(c.open)
	c.none = len(present)+len(c.open)+len(c.failed) == 0
	return c, nil
}

// hasTwin reports whether the workflow of a cancelled suite has another run for
// sha in which jobs ran or will. A concurrency group leaves such a pair behind when a
// workflow runs for the push and for the pull request; the twin's checks count.
func (l *loop) hasTwin(sha string, suite int64) (bool, error) {
	pages, err := ghJSON[struct {
		Runs []struct {
			Suite      int64 `json:"check_suite_id"`
			Workflow   int64 `json:"workflow_id"`
			Conclusion string
		} `json:"workflow_runs"`
	}](l, "api", "--paginate", "repos/{owner}/{repo}/actions/runs?per_page=100&head_sha="+sha)
	if err != nil {
		return false, err
	}
	workflow, others := int64(0), map[int64]bool{}
	for _, page := range pages {
		for _, r := range page.Runs {
			if r.Suite == suite {
				workflow = r.Workflow
			} else if r.Conclusion != "cancelled" && r.Conclusion != "skipped" {
				others[r.Workflow] = true
			}
		}
	}
	return others[workflow], nil
}

// requiredChecks names the checks that the rules for the base demand, from
// rulesets and from classic branch protection. GitHub answers 404 where there are
// none, and 403 where the plan has no such rules.
func (l *loop) requiredChecks() ([]string, error) {
	base := url.PathEscape(l.base)
	absent := func(err error) bool {
		return strings.Contains(err.Error(), "(HTTP 404)") || strings.Contains(err.Error(), "(HTTP 403)") && !rateLimited(err)
	}
	var names []string
	rules, err := ghJSON[[]struct {
		Parameters struct {
			Checks []struct{ Context string } `json:"required_status_checks"`
		}
	}](l, "api", "--paginate", "repos/{owner}/{repo}/rules/branches/"+base+"?per_page=100")
	if err != nil && !absent(err) {
		return nil, err
	}
	for _, r := range slices.Concat(rules...) {
		for _, c := range r.Parameters.Checks {
			names = append(names, c.Context)
		}
	}
	branches, err := ghJSON[struct {
		Protection struct {
			Checks struct{ Contexts []string } `json:"required_status_checks"`
		}
	}](l, "api", "repos/{owner}/{repo}/branches/"+base)
	if err != nil && !absent(err) {
		return nil, err
	}
	for _, b := range branches {
		names = append(names, b.Protection.Checks.Contexts...)
	}
	return names, nil
}

// runAgain re-runs a failed GitHub Actions run once and reports whether there is
// still something to wait for. GitHub counts the attempts, so a loop that was
// started again does not ask twice.
func (l *loop) runAgain(id string, rerun map[string]bool) (open bool, err error) {
	runs, err := ghJSON[struct {
		Status  string
		Attempt int `json:"run_attempt"`
	}](l, "api", "repos/{owner}/{repo}/actions/runs/"+id)
	if err != nil {
		return false, err
	}
	switch {
	case len(runs) != 1:
		return false, errors.New("gh api printed " + strconv.Itoa(len(runs)) + " runs instead of one")
	case runs[0].Status != "completed":
		return true, nil
	case runs[0].Attempt > 1:
		return false, nil
	case !rerun[id]:
		_, err := l.gh(nil, "run", "rerun", id, "-R", l.origin)
		if err != nil && strings.Contains(err.Error(), "cannot be rerun") && !rateLimited(err) {
			return false, nil // too old, for example
		} else if err != nil {
			return false, err
		}
		rerun[id] = true
	}
	return true, nil // also while GitHub still reports the first attempt
}
