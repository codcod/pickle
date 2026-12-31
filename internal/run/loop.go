package run

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/codcod/pickle/internal/audit"
	"github.com/codcod/pickle/internal/board"
	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/move"
	"github.com/codcod/pickle/internal/ticket"
)

// Options is one invocation of `pickle run`. A zero limit means none.
type Options struct {
	Root       string // the user's checkout
	Version    string // what this binary's `pickle version` prints after "pickle "
	MaxTickets int
	Budget     float64       // USD per session
	Timeout    time.Duration // per session, project command and wait for CI
	TakeOver   bool
	Out, Err   io.Writer
}

// Report is how a run ended: what is left on the board, and how to push the
// branches that wait for the user's push.
type Report struct {
	Cfg  *config.Config
	Plan Plan
	Push map[string][]string // ticket id → git commands
}

// publishTries is how often one result is put on top of a base that moved.
const publishTries = 3

// errDropped means that a change no longer fits the base: somebody else changed
// the same ticket. It is not the session's fault, so nothing is counted.
var errDropped = errors.New("the board changed meanwhile")

// Run works through the unattended tickets until none can be selected, the
// ticket limit is reached, or ctx is cancelled. Everything it knows between two
// turns is in the repository, so running it again continues. A new check at the
// start also belongs in CheckSetup.
func Run(ctx context.Context, o Options) (*Report, error) {
	l, err := open(o)
	if err != nil {
		return nil, err
	}
	if err := l.checkGitHub(); err != nil {
		return nil, err
	}
	release, err := l.lockLocal()
	if err != nil {
		return nil, err
	}
	defer release()
	if err := l.identity(); err != nil {
		return nil, err
	}
	if err := l.prepare(); err != nil {
		return nil, err
	}
	a := l.agent()
	if err := checkSkill(l.trusted, l.cfg); err != nil {
		return nil, fmt.Errorf("on origin/%s: %w and push it", l.base, err)
	}
	if a.command == config.AgentCopilot && l.Budget > 0 && credits(l.Budget) < minCredits {
		return nil, fmt.Errorf("copilot accepts no --budget below $%.2f", minCredits/100.0)
	}
	if err := l.lockRemote(); err != nil {
		return nil, err
	}
	defer l.unlockRemote()
	if err := l.freshWork(nil); err != nil {
		return nil, err
	}
	if err := l.checkTools(ctx); err != nil {
		return nil, err
	}
	if err := l.probe(ctx); err != nil {
		return nil, err
	}

	worked := map[string]bool{}
	for {
		if ctx.Err() != nil {
			return nil, errInterrupted
		}
		if err := l.prepare(); err != nil {
			return nil, err
		}
		found, err := l.look()
		if err != nil {
			return nil, err
		}
		plan, err := selectNext(l.trusted, l.cfg, found)
		if err != nil {
			return nil, err
		}
		t := plan.Ticket
		starts := verbs[plan.Action] != "" // a session
		if t == nil || starts && l.MaxTickets > 0 && !worked[t.ID] && len(worked) >= l.MaxTickets {
			return l.report(plan, found)
		}
		if starts {
			worked[t.ID] = true
		}
		switch plan.Action {
		case Certify:
			err = l.certify(ctx, t, found[t.ID])
		case Publish:
			err = l.publishPull(ctx, t, found[t.ID])
		case Finish:
			err = l.finishTicket(ctx, t, found[t.ID].merged)
		case Hold:
			err = l.hold(t, plan.Question)
		case Return:
			err = l.giveBack(t)
		default:
			err = l.runPhase(ctx, plan.Action, t)
		}
		if err != nil && !errors.Is(err, errDropped) {
			return nil, err
		}
	}
}

// checkSkill refuses a project at root whose skill the agent would not find, or
// that is too old to know unattended brine. The error ends with the command to run.
func checkSkill(root string, cfg *config.Config) error {
	a := agents[cfg.Unattended.AgentName()]
	if _, err := os.Stat(filepath.Join(root, a.skill)); err != nil {
		return fmt.Errorf("%s is missing, so a session would not know the flow — run %s", a.skill, a.install)
	}
	rules := path.Join(path.Dir(a.skill), "resources/unattended.md")
	if _, err := os.Stat(filepath.Join(root, rules)); err != nil {
		return fmt.Errorf("%s is missing, so the skill is too old for unattended brine — run pickle upgrade", rules)
	}
	return nil
}

func (l *loop) report(plan Plan, found map[string]*outside) (*Report, error) {
	r := &Report{Cfg: l.cfg, Plan: plan, Push: map[string][]string{}}
	for _, t := range plan.Unpushed {
		names, err := l.branches(t)
		if err != nil {
			return nil, err
		}
		r.Push[t.ID] = []string{l.fetchCommand(t), "git push origin " + ShellQuote(names[0])}
		// Later, the user's own copy may be old, and the branch on origin rewritten.
		if o := found[t.ID]; o.pushed != "" {
			r.Push[t.ID] = []string{"git fetch " + ShellQuote(l.trusted) + " " + ShellQuote(names[0]),
				"git push " + ShellQuote("--force-with-lease="+names[0]+":"+o.pushed) + " origin " + ShellQuote("FETCH_HEAD:refs/heads/"+names[0])}
		}
	}
	return r, nil
}

func (l *loop) say(t *ticket.Ticket, action, format string, a ...any) {
	fmt.Fprintf(l.Out, "%s %s: %s\n", action, t.ID, OneLine(fmt.Sprintf(format, a...)))
}

func (l *loop) giveBack(t *ticket.Ticket) error {
	l.say(t, Return, "back to READY, no session is working on it")
	return l.publish(t, Return, func() error {
		_, err := move.Move(l.trusted, l.cfg, t.ID, "ready", "left in development with no session working on it")
		return err
	})
}

func (l *loop) hold(t *ticket.Ticket, question string) error {
	l.say(t, Hold, "%s", question)
	return l.publish(t, Hold, func() error {
		_, err := move.Hold(l.trusted, l.cfg, t.ID, question)
		return err
	})
}

// secretRE matches the names of environment variables that hold credentials, and
// urlLoginRE the user name and password in a URL; it rather matches too much. The
// manual lists both.
var (
	secretRE   = regexp.MustCompile(`(?i)(TOKEN|SECRET|PASSWORD|PASSWD|PASSPHRASE|CREDENTIAL|API_?KEY|ACCESS_KEY|PRIVATE_KEY|(_KEY|_PAT|_PWD)$)`)
	urlLoginRE = regexp.MustCompile(`://(?:[^/\s:]*:\S*|[^/\s]+)@`)
)

// fitToCommit replaces what must not be committed in a session's or a command's
// text: the values of credentials in the environment, which the sandbox may pass
// on, and this machine's paths.
func (l *loop) fitToCommit(s string) string {
	s = plain(s) // a colour inside a value would hide it
	var secrets, pairs []string
	for _, kv := range os.Environ() {
		// A short value is no credential, and would match ordinary text.
		if name, value, _ := strings.Cut(kv, "="); len(value) >= 8 && secretRE.MatchString(name) {
			for _, form := range []string{value, plain(value), OneLine(value)} { // some text was put on one line already
				if form != "" {
					secrets = append(secrets, form)
				}
			}
		}
	}
	// The longest first, since one may begin with another.
	slices.SortFunc(secrets, func(a, b string) int { return len(b) - len(a) })
	for _, value := range secrets {
		pairs = append(pairs, value, "***")
	}
	pairs = append(pairs, l.work, "{work}", l.trusted, "{trusted}")
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		pairs = append(pairs, home, "~")
	}
	return urlLoginRE.ReplaceAllString(strings.NewReplacer(pairs...).Replace(s), "://***@")
}

// runPhase runs one session on t, judges its result and publishes it.
func (l *loop) runPhase(ctx context.Context, action string, t *ticket.Ticket) (err error) {
	rec, ph := readRecord(l.def, t.Text), phase(action)
	if action != Refine && action != Certify { // which is about the commit whose commands passed
		if err := l.fetchBranches(t); err != nil {
			return err
		}
		if question, err := l.syncBranch(t, action, rec); err != nil {
			return err
		} else if question != "" {
			return l.hold(t, question)
		}
	}
	names, err := l.branches(t)
	if err != nil {
		return err
	}
	if len(names) == 0 && (action == Rework || action == Validate) {
		return l.hold(t, fmt.Sprintf("Neither origin nor the clone of this pickle run has a branch %s* to %s. "+
			"Push it to origin, or a new one if it is lost, then answer. Is it there?", l.branchPrefix(t), verbs[action]))
	}
	if err := l.freshWork(names); err != nil {
		return err
	}
	l.say(t, action, "session started")
	r, err := l.session(ctx, action, t.ID)
	if err != nil {
		return err
	}
	if r.stuck != nil {
		defer func() { // whatever else goes wrong, say this too
			if errors.Is(err, errDropped) {
				err = nil // or the run would go on
			}
			err = errors.Join(r.stuck, err)
		}()
	}

	var b *branch
	var filed []string
	if err := l.fetchSession(t); err != nil {
		var exit *exec.ExitError
		if ctx.Err() != nil {
			return errInterrupted
		} else if !errors.As(err, &exit) || !exit.Exited() {
			return err // git was stopped, which says nothing about the session
		}
		if r.failed == "" {
			r.failed = "its commits could not be fetched: " + err.Error()
		}
	} else if r.failed != "" {
		// The attempt broke off, but what it committed is worth continuing from,
		// unless it had to leave the branch alone.
		if action != Certify {
			b, _ = l.checkBranch(t)
		}
	} else if b, filed, err = l.check(t, action, r.outcome); err != nil {
		if ctx.Err() != nil {
			return errInterrupted
		} else if errors.As(err, new(gitError)) {
			return err
		}
		b, r.failed = nil, err.Error()
	}
	if err := l.keepBranch(t, b); err != nil {
		return err
	}

	start, sha := l.head, ""
	if b != nil {
		sha = b.sha
	}
	change := func() error {
		if err := l.applySession(start); err != nil {
			return err
		}
		for _, id := range filed {
			if err := l.holdFiled(id, fmt.Sprintf("Filed by the %s session of %s. Work on it?", ph, t.ID)); err != nil {
				return err
			}
		}
		var line string
		switch r.outcome {
		case outcomeSentBack:
			line = rec.result(ph, "sent back", "")
		case outcomeHeld:
			line = rec.result(ph, outcomeHeld, "")
		default:
			line = rec.result(ph, r.outcome, sha)
		}
		_, err := move.Note(l.trusted, l.cfg, t.ID, line)
		return err
	}
	if r.failed != "" {
		r.failed = l.fitToCommit(r.failed)
		l.say(t, action, "failed, attempt %d — %s", rec.failed[ph]+1, r.failed)
		change = func() error {
			_, err := move.Note(l.trusted, l.cfg, t.ID, rec.failure(ph, r.failed))
			return err
		}
	} else {
		l.say(t, action, "%s — %s", r.outcome, r.summary)
	}
	err = l.publish(t, ph, change)
	if err == nil && action != Refine { // which synced no branch
		err = l.markTaken(t)
	}
	return err
}

// keepBranch makes b the ticket's only branch in the trusted clone; nil keeps
// what is there.
func (l *loop) keepBranch(t *ticket.Ticket, b *branch) error {
	if b == nil {
		return nil
	}
	names, err := l.branches(t)
	if err != nil {
		return err
	}
	for _, name := range names {
		if name != b.name {
			if _, err := git(l.trusted, "update-ref", "-d", "refs/heads/"+name); err != nil {
				return err
			}
		}
	}
	_, err = git(l.trusted, "update-ref", "refs/heads/"+b.name, b.sha)
	return err
}

// applySession puts the net change the session made to tickets/ since start on
// the base as it is now. The board is not merged but rendered again.
func (l *loop) applySession(start string) error {
	patch, err := gitIn(l.trusted, nil, "diff-tree", "-p", "--binary", "--full-index", "--no-renames", "--no-ext-diff",
		start, sessionBase, "--", "tickets", ":(exclude)tickets/BOARD.md")
	if err != nil {
		return err
	}
	if len(patch) > 0 {
		if _, err := gitIn(l.trusted, patch, "apply", "--3way", "--whitespace=nowarn", "-"); err != nil {
			return fmt.Errorf("%w: %v", errDropped, err)
		}
	}
	if err := board.Regenerate(l.def, l.trusted, l.cfg); err != nil {
		return err
	}
	// The session's own result passed the audit, so an error comes from the
	// combination, for example two tickets filed under one id.
	if a := audit.Audit(l.trusted, l.cfg); len(a.Errors) > 0 {
		return fmt.Errorf("%w: %s", errDropped, a.Errors[0])
	}
	return nil
}

// holdFiled holds a ticket a session filed, unless the session already did.
func (l *loop) holdFiled(id, question string) error {
	tickets, _ := ticket.LoadAll(l.def, l.trusted)
	for _, t := range tickets {
		if t.ID == id && t.Hold() != "" {
			return nil
		}
	}
	_, err := move.Hold(l.trusted, l.cfg, id, question)
	return err
}

// publish commits what change does to the trusted clone's tickets/ and pushes
// it, renewing the lock in the same push. When the base moved it starts again on
// the new one. When t itself changed there, for example because the user took it
// over, the change is dropped, which it returns as errDropped.
func (l *loop) publish(t *ticket.Ticket, what string, change func() error) error {
	was, err := git(l.trusted, "rev-parse", l.head+":"+ticketPath(t))
	if err != nil {
		return err
	}
	var pushErr error
	var commit, onto string // what the failed push tried to add, and to which base
	for range publishTries {
		if err := l.prepare(); err != nil {
			return err
		}
		if pushErr != nil {
			if _, err := git(l.trusted, "merge-base", "--is-ancestor", commit, l.head); err == nil {
				return nil // the push arrived; only its answer got lost
			}
			if l.head == onto {
				return pushErr // the base did not move, so trying again is no use
			}
		}
		if is, err := git(l.trusted, "rev-parse", "--verify", "--quiet", l.head+":"+ticketPath(t)); err != nil || is != was {
			return l.drop(t, errDropped)
		}
		if err := change(); errors.Is(err, errDropped) {
			return l.drop(t, err)
		} else if err != nil {
			return err
		}
		if commit, err = l.commit(fmt.Sprintf("board: %s record %s", t.ID, what)); err != nil {
			return err
		}
		onto = l.head
		if pushErr = l.push(commit + ":refs/heads/" + l.base); pushErr == nil {
			return nil
		}
	}
	return fmt.Errorf("origin/%s kept moving: %w", l.base, pushErr)
}

func ticketPath(t *ticket.Ticket) string {
	return "tickets/" + t.Dir + "/" + t.Base() + ".md"
}

func (l *loop) commit(message string) (string, error) {
	if _, err := git(l.trusted, "add", "--all", "--", "tickets"); err != nil {
		return "", err
	}
	if _, err := git(l.trusted, "commit", "--quiet", "-m", message); err != nil {
		return "", err
	}
	return git(l.trusted, "rev-parse", "HEAD")
}

// push pushes refspec and renews the lock, both or neither. leases are further
// --force-with-lease options.
func (l *loop) push(refspec string, leases ...string) error {
	id, err := l.ownLock()
	if err != nil {
		return err
	}
	next, err := l.newLock(id)
	if err != nil {
		return err
	}
	args := append([]string{"push", "--quiet", "--atomic", "--no-follow-tags", "--force-with-lease=" + lockRef + ":" + id}, leases...)
	_, err = git(l.trusted, append(args, "origin", refspec, next+":"+lockRef)...)
	return err
}

// drop reports a result that was not published and returns why. The branch
// stays, so that who took the ticket over can continue from it.
func (l *loop) drop(t *ticket.Ticket, why error) error {
	l.say(t, "dropped", "%v, so nothing was recorded", why)
	if cmd := l.fetchCommand(t); cmd != "" {
		fmt.Fprintf(l.Out, "  its branch: %s\n", cmd)
	}
	return why
}
