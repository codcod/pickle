package run

import (
	"errors"
	"fmt"
	"os/exec"

	"github.com/codcod/pickle/internal/ticket"
)

// Where a ticket's branches on origin are fetched to, and, per ticket, the
// commit on origin that the last recorded session already started from.
const (
	originBranch = "refs/pickle/origin/branch/"
	takenRef     = "refs/pickle/taken/"
)

// syncBranch brings t's branch in the trusted clone up to what somebody pushed
// to origin. The loop itself never pushes a branch, so anything there is a
// human's. When it cannot tell which code is current it returns the question to
// hold t on: a review of an old copy would be worse than none.
func (l *loop) syncBranch(t *ticket.Ticket, action string, rec record) (question string, err error) {
	prefix := l.branchPrefix(t)
	if _, err := git(l.trusted, "fetch", "--quiet", "--prune", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head",
		"origin", "+refs/heads/"+prefix+"*:"+originBranch+"*"); err != nil {
		return "", err
	}
	found, err := l.fetched(t, originBranch)
	if err != nil {
		return "", err
	}
	if len(found) > 1 {
		return fmt.Sprintf("Origin has %d branches %s*. Delete all but the one to continue from, then answer. Is one left?", len(found), prefix), nil
	}
	names, err := l.branches(t)
	if err != nil {
		return "", err
	}
	// The last recorded commit comes before every choice between two copies:
	// without it, the newest one here may still be an old one.
	known := false
	if rec.leaves != "" {
		if known, err = l.yes("rev-parse", "--verify", "--quiet", "--end-of-options", rec.leaves+"^{commit}"); err != nil {
			return "", err
		}
		if !known && !rec.givenUp && len(names)+len(found) == 0 && action != Implement { // which can start anew
			return fmt.Sprintf("%s is on the machine that ran the loop before, and neither origin nor this clone has a branch %s*. "+
				"Push it from there to origin, or a new one if it is lost, then answer. Is it there?", lastRecorded(rec.leaves), prefix), nil
		}
		if !known && !rec.givenUp {
			return fmt.Sprintf("%s is not in the clone of this pickle run; the machine that ran the loop before has it. "+
				"Push %s* from there to origin, then answer. An answer without a push continues without that commit. Continue?",
				lastRecorded(rec.leaves), prefix), nil
		}
	}
	if len(names) == 0 {
		if len(found) == 0 {
			return "", nil
		}
		if err := l.keepBranch(t, &found[0]); err != nil {
			return "", err
		}
		names = []string{found[0].name}
	}
	local, err := git(l.trusted, "rev-parse", "refs/heads/"+names[0])
	if err != nil {
		return "", err
	}

	news := len(found) > 0 && found[0].sha != l.taken(t)
	if news {
		pushed := &found[0]
		newer, ok, err := l.newer(t, rec, local, pushed.sha)
		if err != nil {
			return "", err
		}
		if !ok {
			return fmt.Sprintf("The branch %s* on origin and the loop's copy, %.7s, both have commits that the other lacks. "+
				"Push one that contains both, or delete the one on origin, then answer. Done?", prefix, local), nil
		}
		if newer {
			if err := l.keepBranch(t, pushed); err != nil {
				return "", err
			}
			local = pushed.sha
		}
		if known { // what the loop recorded itself is no news from a human
			old, err := l.contains(rec.leaves, pushed.sha)
			if err != nil {
				return "", err
			}
			news = !old
		}
	}
	if rec.byHand && !news {
		return fmt.Sprintf("Somebody moved this ticket to IN REVIEW by hand, but origin has no new commits on %s*. "+
			"Push them, then answer. An answer without a push continues from the loop's copy, %.7s. Continue?", prefix, local), nil
	}
	return "", nil
}

// newer reports whether the pushed commit replaces the loop's copy, local. It is
// not ok when both have commits that the other lacks.
func (l *loop) newer(t *ticket.Ticket, rec record, local, pushed string) (newer, ok bool, err error) {
	if ahead, err := l.contains(local, pushed); err != nil || ahead {
		return false, true, err
	}
	// Origin is newer when it builds on our copy, when we added nothing to what
	// was there before, or when only origin has the last recorded commit.
	if behind, err := l.contains(pushed, local); err != nil || behind || local == l.taken(t) {
		return true, true, err
	}
	if rec.leaves == "" {
		return false, false, nil
	}
	theirs, err := l.contains(pushed, rec.leaves)
	if err != nil {
		return false, false, err
	}
	ours, err := l.contains(local, rec.leaves)
	return true, theirs && !ours, err
}

// taken is the commit on origin that t's last recorded session knew, or "".
func (l *loop) taken(t *ticket.Ticket) string {
	sha, _ := git(l.trusted, "rev-parse", "--verify", "--quiet", takenRef+t.ID)
	return sha
}

// markTaken remembers what syncBranch found on origin. It runs only after the
// session was recorded, so a run that broke off looks at the same commits again.
func (l *loop) markTaken(t *ticket.Ticket) error {
	found, err := l.fetched(t, originBranch)
	if err != nil || len(found) != 1 {
		return err
	}
	_, err = git(l.trusted, "update-ref", takenRef+t.ID, found[0].sha)
	return err
}

// contains reports whether commit is in the history of tip. A commit that this
// clone does not have is not.
func (l *loop) contains(tip, commit string) (bool, error) {
	if has, err := l.yes("rev-parse", "--verify", "--quiet", "--end-of-options", commit+"^{commit}"); err != nil || !has {
		return false, err
	}
	return l.yes("merge-base", "--is-ancestor", commit, tip)
}

// yes runs a git command that answers no with exit code 1.
func (l *loop) yes(args ...string) (bool, error) {
	_, err := git(l.trusted, args...)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}
