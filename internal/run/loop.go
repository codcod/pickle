package run

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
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
	Timeout    time.Duration // per session
	TakeOver   bool
	Out, Err   io.Writer
}

// Report is how a run ended: what is left on the board, and how to get the
// branches of the reviewed tickets.
type Report struct {
	Cfg   *config.Config
	Plan  Plan
	Fetch map[string]string // ticket id → git command
}

// publishTries is how often one result is put on top of a base that moved.
const publishTries = 3

// errDropped means that a change no longer fits the base: somebody else changed
// the same ticket. It is not the session's fault, so nothing is counted.
var errDropped = errors.New("the board changed meanwhile")

// Run works through the unattended tickets until none can be selected, the
// ticket limit is reached, or ctx is cancelled. Everything it knows between two
// turns is in the repository, so running it again continues.
func Run(ctx context.Context, o Options) (*Report, error) {
	l, err := open(o)
	if err != nil {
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
	skill := filepath.Join(".claude", "skills", "brine", "SKILL.md")
	if _, err := os.Stat(filepath.Join(l.trusted, skill)); err != nil {
		return nil, fmt.Errorf("origin/%s has no %s, so a session would not know the flow — run pickle install --agent claude and push it", l.base, skill)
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
	l.probe(ctx)

	worked := map[string]bool{}
	for {
		if ctx.Err() != nil {
			return nil, errInterrupted
		}
		if err := l.prepare(); err != nil {
			return nil, err
		}
		plan, err := Select(l.trusted, l.cfg)
		if err != nil {
			return nil, err
		}
		t := plan.Ticket
		starts := t != nil && plan.Action != Hold && plan.Action != Return
		if t == nil || starts && l.MaxTickets > 0 && !worked[t.ID] && len(worked) >= l.MaxTickets {
			return l.report(plan)
		}
		if starts {
			worked[t.ID] = true
			err = l.runPhase(ctx, plan.Action, t)
		} else {
			err = l.settle(plan)
		}
		if err != nil && !errors.Is(err, errDropped) {
			return nil, err
		}
	}
}

func (l *loop) report(plan Plan) (*Report, error) {
	r := &Report{Cfg: l.cfg, Plan: plan, Fetch: map[string]string{}}
	for _, v := range plan.Reviewed {
		r.Fetch[v.Ticket.ID] = l.fetchCommand(v.Ticket, v.SHA)
	}
	return r, nil
}

func (l *loop) say(t *ticket.Ticket, action, format string, a ...any) {
	fmt.Fprintf(l.Out, "%s %s: %s\n", action, t.ID, OneLine(fmt.Sprintf(format, a...)))
}

// settle performs the actions that need no session.
func (l *loop) settle(plan Plan) error {
	t := plan.Ticket
	if plan.Action == Hold {
		return l.hold(t, plan.Question)
	}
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

// runPhase runs one session on t, judges its result and publishes it.
func (l *loop) runPhase(ctx context.Context, action string, t *ticket.Ticket) (err error) {
	rec, ph := readRecord(l.def, t.Text), phase(action)
	if action != Refine {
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
		// The attempt broke off, but what it committed is worth continuing from.
		b, _ = l.checkBranch(t)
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
		// The reason is committed, so it must not name this machine's paths.
		r.failed = strings.NewReplacer(l.work, "{work}", l.trusted, "{trusted}").Replace(r.failed)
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
		if pushErr = l.push(commit); pushErr == nil {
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

// push adds commit to the base and renews the lock, both or neither.
func (l *loop) push(commit string) error {
	id, err := l.ownLock()
	if err != nil {
		return err
	}
	next, err := l.newLock(id)
	if err != nil {
		return err
	}
	_, err = git(l.trusted, "push", "--quiet", "--atomic", "--no-follow-tags", "--force-with-lease="+lockRef+":"+id,
		"origin", commit+":refs/heads/"+l.base, next+":"+lockRef)
	return err
}

// drop reports a result that was not published and returns why. The branch
// stays, so that who took the ticket over can continue from it.
func (l *loop) drop(t *ticket.Ticket, why error) error {
	l.say(t, "dropped", "%v, so nothing was recorded", why)
	if cmd := l.fetchCommand(t, ""); cmd != "" {
		fmt.Fprintf(l.Out, "  its branch: %s\n", cmd)
	}
	return why
}
