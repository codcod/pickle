package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/codcod/pickle/internal/changelog"
	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/move"
	"github.com/codcod/pickle/internal/ticket"
)

// How often the loop asks for the state of CI, and how long nothing must appear
// before it takes a project to have no checks. Vars, so that a test can shrink
// them.
var (
	ciInterval    = 30 * time.Second
	noChecksAfter = 2 * time.Minute
)

// ciErrors is how many failed questions in a row end the wait for CI.
const ciErrors = 3

// How much of a failed command's output goes into the ticket.
const (
	outputLines = 40
	outputRunes = 4000
)

// The class of a finding, from the review protocol's vocabulary.
const (
	classCorrectness = "correctness"
	classOther       = "other"
)

// errNewCode is errDropped for a certificate that main has overtaken.
var errNewCode = fmt.Errorf("%w: the base has new code", errDropped)

// pending is a commit whose CI did not finish in this run.
type pending struct{ sha, reason string }

// certify takes t's reviewed commit one step on: it merges the base in when that
// has new code, and otherwise runs the project's commands and the certifying
// review on that commit.
func (l *loop) certify(ctx context.Context, t *ticket.Ticket, o *outside) error {
	if o.behind {
		return l.update(t, o)
	}
	if !l.passed[o.branch.sha] {
		commands := l.projectCommands(t)
		l.say(t, Certify, "running the project's commands on %.7s", o.branch.sha)
		failed, err := l.tryCommands(ctx, o.branch.sha, commands)
		if err != nil {
			return err
		}
		if failed != nil {
			// It counts against the ticket only when the base passes: a missing tool
			// would send every ticket to rework. Commands build on earlier ones.
			base, err := l.tryCommands(ctx, l.head, commands[:failed.index+1])
			if err != nil {
				return err
			}
			if base != nil {
				return fmt.Errorf("%q also fails on %s in the sandbox, so nothing is recorded: %s: %s", OneLine(base.command), l.base, base.reason, tail(base.output))
			}
			return l.block(t, phaseChecks, finding{
				sha: o.branch.sha, class: classCorrectness, output: failed.output,
				description: fmt.Sprintf("`%s` fails, and passes on %s", failed.command, l.base),
				evidence:    failed.reason + "; the end of its output is below",
				suggestion:  "Make it pass on the branch",
			})
		}
		l.passed[o.branch.sha] = true
	}
	return l.runPhase(ctx, Certify, t)
}

// update merges the base into t's branch, without a checkout.
func (l *loop) update(t *ticket.Ticket, o *outside) error {
	b := o.branch
	sha := b.sha
	if o.pushed == sha { // or it would look moved back once the loop's copy is ahead
		if err := l.take(t, sha); err != nil {
			return err
		}
	}
	conflict := func(files []string) error {
		return l.block(t, phaseUpdate, finding{
			sha: b.sha, class: classOther,
			description: fmt.Sprintf("%s has new code that conflicts with the branch", l.base),
			evidence:    "conflicts in " + shorten(strings.Join(files, ", "), 500),
			suggestion:  fmt.Sprintf("Merge origin/%s into the branch and resolve the conflicts", l.base),
		})
	}
	for _, p := range o.landed {
		next, conflicts, err := l.joined(sha, p)
		if err != nil {
			return err
		}
		if len(conflicts) > 0 {
			return conflict(conflicts)
		}
		sha = next
	}
	if has, err := l.contains(sha, l.head); err != nil {
		return err
	} else if !has {
		next, conflicts, err := l.merge("", sha, l.head, fmt.Sprintf("Merge branch '%s' into %s", l.base, b.name))
		if err != nil {
			return err
		}
		if len(conflicts) > 0 {
			return conflict(conflicts)
		}
		sha = next
	}
	if err := l.keepBranch(t, &branch{b.name, sha}); err != nil {
		return err
	}
	l.say(t, Certify, "merged the new code on %s into the branch, now %.7s", l.base, sha)
	return l.note(t, phaseUpdate, readRecord(l.def, t.Text).result(phaseUpdate, outcomeDone, sha))
}

// note publishes one History line.
func (l *loop) note(t *ticket.Ticket, what, line string) error {
	return l.publish(t, what, func() error {
		_, err := move.Note(l.trusted, l.cfg, t.ID, line)
		return err
	})
}

// projectCommands are the commands of t's child, in the order they run.
func (l *loop) projectCommands(t *ticket.Ticket) []string {
	if child, ok := l.cfg.Project(t.Project()); ok {
		return commandsOf(*child)
	}
	return nil
}

func commandsOf(child config.Project) []string {
	return slices.DeleteFunc([]string{child.Build, child.Test, child.Lint, child.Docs}, func(c string) bool {
		return strings.TrimSpace(c) == ""
	})
}

// failure is a project command that did not pass.
type failure struct {
	index                   int
	command, reason, output string
}

// tryCommands runs commands one after the other in a fresh checkout of sha, each
// in a sandbox of its own, and returns the first that fails. An error means that
// nothing was learned about sha.
func (l *loop) tryCommands(ctx context.Context, sha string, commands []string) (*failure, error) {
	if len(commands) == 0 {
		return nil, nil
	}
	if err := l.freshWork(nil); err != nil {
		return nil, err
	}
	if _, err := git(l.work, "checkout", "--quiet", "--detach", sha); err != nil {
		return nil, err
	}
	for i, command := range commands {
		reason, output, err := l.runCommand(ctx, command)
		if err != nil {
			return nil, err
		}
		if reason != "" {
			return &failure{i, command, reason, output}, nil
		}
	}
	return nil, nil
}

// runCommand runs one project command behind the sandbox. reason says why it
// failed, "" when it passed.
func (l *loop) runCommand(ctx context.Context, command string) (reason, output string, err error) {
	cctx, cancel := ctx, context.CancelFunc(func() {})
	if l.Timeout > 0 {
		cctx, cancel = context.WithTimeout(ctx, l.Timeout)
	}
	defer cancel()
	permit, err := l.newPermit()
	if err != nil {
		return "", "", err
	}
	cmd := l.command(cctx, "pickle", "supervise", permit, "sh", "-c", command)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = finish(cctx, cmd, permit)
	switch exit := new(exec.ExitError); {
	case errors.Is(err, errKilled):
		return "", "", err
	case ctx.Err() != nil:
		return "", "", errInterrupted
	case cctx.Err() != nil:
		return fmt.Sprintf("timed out after %s", l.Timeout), l.fitToCommit(out.String()), nil
	case errors.As(err, &exit):
		return exit.Error(), l.fitToCommit(out.String()), nil
	case err != nil && !errors.Is(err, exec.ErrWaitDelay): // that one passed, but left something running
		return "", "", err
	}
	return "", "", nil
}

// finding is a blocking finding of the loop's own.
type finding struct {
	sha, class                        string
	description, evidence, suggestion string
	output                            string
}

var (
	ownFindingRE = regexp.MustCompile(`(?m)^\| L\d+ \|`)
	ansiRE       = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")
	backticksRE  = regexp.MustCompile("`+")
)

// block sends t to rework with f, which phase found.
func (l *loop) block(t *ticket.Ticket, phase string, f finding) error {
	line := readRecord(l.def, t.Text).result(phase, outcomeBlocking, f.sha)
	text := l.render(t, f)
	reason := shorten(l.fitToCommit(f.description), 300)
	l.say(t, phase, "blocking — %s", reason)
	return l.publish(t, phase, func() error {
		if _, err := move.Block(l.trusted, l.cfg, t.ID, reason, text); err != nil {
			return err
		}
		_, err := move.Note(l.trusted, l.cfg, t.ID, line)
		return err
	})
}

// render is f as the review protocol records findings.
func (l *loop) render(t *ticket.Ticket, f finding) string {
	id := "L" + strconv.Itoa(len(ownFindingRE.FindAllString(t.Text, -1))+1)
	cells := []string{id, outcomeBlocking, f.class, "—", f.description, f.evidence, f.suggestion}
	for i, c := range cells {
		cells[i] = strings.ReplaceAll(OneLine(l.fitToCommit(c)), "|", `\|`)
	}
	text := fmt.Sprintf("### pickle run, %s — commit %s\n\n", time.Now().Format("2006-01-02"), f.sha) +
		"| id | severity | class | disposition | description | evidence | suggestion |\n|---|---|---|---|---|---|---|\n" +
		"| " + strings.Join(cells, " | ") + " |"
	if out := clip(l.fitToCommit(f.output)); out != "" {
		fence := "```"
		for _, run := range backticksRE.FindAllString(out, -1) {
			if len(run) >= len(fence) {
				fence = run + "`"
			}
		}
		text += "\n\n" + fence + "\n" + out + "\n" + fence
	}
	return text
}

// plain is s without colours and other control characters.
func plain(s string) string {
	s = ansiRE.ReplaceAllString(strings.ToValidUTF8(s, "?"), "")
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\t", "    ").Replace(s)
	return strings.Map(func(c rune) rune {
		if c != '\n' && unicode.IsControl(c) {
			return -1
		}
		return c
	}, s)
}

// clip is the end of a command's output, fit for a ticket. The indentation
// matters: ticket files are read line by line, fences or not, so output that
// starts a line with "## History" could otherwise forge the loop's own record.
func clip(s string) string {
	lines := strings.Split(strings.TrimRight(s, " \n"), "\n")
	r := []rune(strings.Join(lines[max(0, len(lines)-outputLines):], "\n"))
	s = string(r[max(0, len(r)-outputRunes):])
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return "    " + strings.ReplaceAll(s, "\n", "\n    ")
}

// publishPull pushes t's verified commit, opens its pull request unless one is
// open, and records the certificate once CI has passed.
func (l *loop) publishPull(ctx context.Context, t *ticket.Ticket, o *outside) error {
	b := o.branch
	if o.pushed != b.sha {
		l.say(t, Publish, "pushing %s at %.7s", b.name, b.sha)
		if err := l.push(b.sha+":refs/heads/"+b.name, "--force-with-lease=refs/heads/"+b.name+":"+o.pushed); err != nil {
			return err
		}
	}
	if err := l.take(t, b.sha); err != nil {
		return err
	}
	url := ""
	if o.open != nil {
		url = o.open.URL
	} else {
		title, err := l.pullTitle(t, b.sha)
		if err != nil {
			return err
		}
		if url, err = l.createPull(b.name, title, l.pullBody(t)); err != nil {
			return err
		}
	}
	l.say(t, Publish, "waiting for CI on %s", url)
	c, err := l.waitForCI(ctx, b.sha)
	switch {
	case err != nil:
		return err
	case len(c.failed) > 0:
		return l.block(t, phaseChecks, l.ciFinding(b.sha, url, c.failed))
	case len(c.open) > 0:
		l.waiting[t.ID] = pending{b.sha, fmt.Sprintf("CI did not finish within %s on %s: %s", l.Timeout, url, strings.Join(c.open, ", "))}
		l.say(t, Publish, "%s", l.waiting[t.ID].reason)
		return nil
	}
	line := runPrefix + "certified " + b.sha + " as " + url
	if c.none {
		line += ", no checks"
	}
	err = l.publish(t, "certificate", func() error {
		if behind, err := l.behind(b.sha); err != nil {
			return err
		} else if behind {
			return errNewCode
		}
		_, err := move.Note(l.trusted, l.cfg, t.ID, line)
		return err
	})
	if err == nil {
		l.say(t, Publish, "certified at %.7s — %s", b.sha, url)
	}
	return err
}

// pullTitle is the subject of the branch's oldest commit that names the ticket the
// way Conventional Commits do in this flow, or the ticket's title.
func (l *loop) pullTitle(t *ticket.Ticket, sha string) (string, error) {
	const limit = 256 // GitHub's
	out, err := git(l.trusted, "log", "--reverse", "--format=%s", l.head+".."+sha)
	if err != nil {
		return "", err
	}
	id := "(" + t.ID + ")"
	for subject := range strings.Lines(out) {
		if subject = OneLine(subject); strings.HasSuffix(subject, id) {
			return shorten(subject, limit), nil
		}
	}
	return shorten(t.Front["title"], limit-len(id)-1) + " " + id, nil
}

var commentRE = regexp.MustCompile(`(?s)<!--.*?-->`)

func (l *loop) pullBody(t *ticket.Ticket) string {
	outcome, _ := ticket.SectionBody(t.Text, "Outcome")
	body := strings.TrimSpace(commentRE.ReplaceAllString(outcome, "")) + "\n\nTicket: `" + ticketPath(t) + "`\n"
	if commands := l.projectCommands(t); len(commands) > 0 {
		body += "\nPassed on this commit:\n\n"
		for _, c := range commands {
			body += "- `" + OneLine(c) + "`\n"
		}
	}
	return body
}

// waitForCI waits until every check of sha has completed, one has failed for
// good, or the time limit is reached, which leaves c.open filled.
func (l *loop) waitForCI(ctx context.Context, sha string) (c ci, err error) {
	began, rerun, failures := time.Now(), map[string]bool{}, 0
	for {
		select {
		case <-ctx.Done():
			return ci{}, errInterrupted
		case <-time.After(ciInterval):
		}
		c, err = l.readCI(sha, rerun)
		took := time.Since(began)
		switch {
		case ctx.Err() != nil: // Ctrl-C also reaches gh
			return ci{}, errInterrupted
		case err != nil:
			if failures++; failures == ciErrors {
				return ci{}, err
			}
			continue
		case len(c.failed) > 0, len(c.open) == 0 && (!c.none || took >= noChecksAfter):
			return c, nil
		}
		failures = 0
		if l.Timeout > 0 && took >= l.Timeout {
			if c.none {
				c.open = []string{"no check has appeared yet"}
			}
			return c, nil
		}
	}
}

// ciFinding is the finding for failed checks, with the end of the first log
// there is.
func (l *loop) ciFinding(sha, url string, failed []check) finding {
	var names, links []string
	output := ""
	for _, c := range failed {
		names = append(names, "`"+c.name+"`")
		if c.link != "" {
			links = append(links, c.link)
		}
		if c.run != "" && output == "" {
			if out, err := l.gh(nil, "run", "view", c.run, "-R", l.origin, "--log-failed"); err == nil {
				output = string(out)
			}
		}
	}
	if len(links) == 0 {
		links = []string{url}
	}
	return finding{
		sha: sha, class: classCorrectness, output: output,
		description: "CI fails: " + strings.Join(names, ", "),
		evidence:    strings.Join(links, " "),
		suggestion:  "Make it pass on the branch",
	}
}

// finishTicket records that the user merged p, once the project's commands pass
// on the base with it. When they fail, the run ends: every other ticket would be
// built on a broken base.
func (l *loop) finishTicket(ctx context.Context, t *ticket.Ticket, p *pull) error {
	if oid := p.MergeCommit.Oid; oid != "" {
		has, err := l.contains(l.head, oid)
		if err != nil {
			return err
		}
		if !has { // merged after this turn fetched the base
			was := l.head
			if err := l.prepare(); err != nil || l.head != was {
				return err // the next turn sees it
			}
			return l.hold(t, fmt.Sprintf("%s as %.7s, but %s does not contain that commit. What should change before the loop opens a new one?",
				mergedPull(p.Number), oid, shorten(l.base, 80)))
		}
	}
	l.say(t, Finish, "PR #%d was merged, running the project's commands on %s", p.Number, l.base)
	failed, err := l.tryCommands(ctx, l.head, l.projectCommands(t))
	if err != nil {
		return err
	}
	merged := runPrefix + "merged " + p.HeadRefOid + " as " + p.URL
	if failed != nil {
		// A sandbox that is down fails every command, which says nothing about the base.
		if reason, output, err := l.runCommand(ctx, "true"); err != nil {
			return err
		} else if reason != "" {
			return fmt.Errorf("the sandbox does not work any more, so nothing is recorded: %s: %s", reason, tail(output))
		}
		// The question may have 300 characters.
		what := fmt.Sprintf("%s fails on %s after %s: %s", shorten(failed.command, 80), shorten(l.base, 40), mergedPull(p.Number), shorten(failed.reason, 40))
		l.say(t, Hold, "%s", what)
		if err := l.publish(t, Hold, func() error {
			if _, err := move.Note(l.trusted, l.cfg, t.ID, merged); err != nil {
				return err
			}
			_, err := move.Hold(l.trusted, l.cfg, t.ID, what+". How should the rework repair it?")
			return err
		}); err != nil {
			return err
		}
		return fmt.Errorf("%s: %s", what, tail(failed.output))
	}

	sha := p.MergeCommit.Oid
	if sha == "" {
		sha = p.HeadRefOid
	}
	short := changelog.ShortSHA(sha)
	line := changelog.MergeLine(changelog.Commit{SHA: sha}, l.base, fmt.Sprintf("PR #%d", p.Number), changelog.CommitURL(l.origin, short))
	_, line, _ = strings.Cut(line, " — ") // Note writes the date
	err = l.publish(t, "merge", func() error {
		if _, err := move.Move(l.trusted, l.cfg, t.ID, "done", fmt.Sprintf("PR #%d was merged", p.Number)); err != nil {
			return err
		}
		for _, body := range []string{line, merged} {
			if _, err := move.Note(l.trusted, l.cfg, t.ID, body); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		l.say(t, Finish, "%s", line)
	}
	return err
}
