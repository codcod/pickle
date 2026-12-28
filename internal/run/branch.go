package run

import (
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/ticket"
)

// Where a ticket's branches on origin, the head of one pull request and the base
// at that moment are fetched to, and, per ticket, the commit on origin that is no news: the last
// recorded session started from it, or the loop pushed it.
const (
	originBranch = "refs/pickle/origin/branch/"
	pullHead     = "refs/pickle/origin/pull"
	baseNow      = "refs/pickle/origin/base"
	takenRef     = "refs/pickle/taken/"
)

// originBranches is where t's branches are fetched to. Each ticket has its own
// place, because a fetch prunes what it does not find.
func originBranches(t *ticket.Ticket) string { return originBranch + t.ID + "/" }

// look finds out what happened outside the tickets to those in review that have
// a recorded commit.
func (l *loop) look() (map[string]*outside, error) {
	found := map[string]*outside{}
	review, _ := l.def.ByToken("in-review")
	tickets, _ := ticket.LoadAll(l.def, l.trusted) // prepare audited them
	for _, t := range tickets {
		if t.Dir != review.Dir || t.Process(l.def, l.cfg.ProcessName()) != config.ProcessUnattended || t.Hold() != "" {
			continue
		}
		rec := readRecord(l.def, t.Text)
		if rec.leaves == "" {
			continue
		}
		o, err := l.lookAt(t, rec)
		if err != nil {
			return nil, err
		}
		found[t.ID] = o
	}
	return found, nil
}

func (l *loop) lookAt(t *ticket.Ticket, rec record) (*outside, error) {
	o := &outside{}
	if err := l.fetchBranches(t); err != nil {
		return nil, err
	}
	if err := l.lookAtPulls(t, rec, o); err != nil || o.merged != nil || o.question != "" {
		return o, err
	}
	var err error
	if o.question, err = l.syncBranch(t, Validate, rec); err != nil || o.question != "" {
		return o, err
	}
	names, err := l.branches(t)
	if err != nil || len(names) == 0 {
		return o, err
	}
	tip, err := git(l.trusted, "rev-parse", "refs/heads/"+names[0])
	if err != nil {
		return nil, err
	}
	o.branch = branch{names[0], tip}
	onOrigin, err := l.fetched(t, originBranches(t))
	if err != nil {
		return nil, err
	}
	for _, b := range onOrigin {
		if b.name == names[0] {
			o.pushed = b.sha
		}
	}
	if o.behind, err = l.behind(tip); err != nil {
		return nil, err
	}
	if p := l.waiting[t.ID]; p.sha == tip {
		o.ci = p.reason
	}

	// A changed workflow can run with the repository's secrets once it is pushed.
	want, err := l.workflows(tip)
	if err != nil {
		return nil, err
	}
	o.yours = true
	for _, known := range []string{l.head, o.pushed} {
		if known == "" {
			continue
		}
		if have, err := l.workflows(known); err != nil {
			return nil, err
		} else if have == want {
			o.yours = false
		}
	}
	return o, nil
}

// movedBack begins the question about a branch whose later commits were removed on
// origin. The answer repeats it.
func movedBack(sha string) string {
	return fmt.Sprintf("The branch on origin was moved back from %.7s", sha)
}

// workflows identifies the content of .github in a commit; "" when it has none.
func (l *loop) workflows(sha string) (string, error) {
	return git(l.trusted, "ls-tree", "--full-tree", sha, "--", ".github")
}

// behind reports whether the base has commits that tip lacks and that touch
// anything but bookkeeping.
func (l *loop) behind(tip string) (bool, error) {
	n, err := git(l.trusted, "rev-list", "--count", tip+".."+l.head, "--", ".", ":(exclude)tickets")
	return n != "0", err
}

// lookAtPulls settles what became of t's pull requests: it sets o.merged,
// o.open or o.question.
func (l *loop) lookAtPulls(t *ticket.Ticket, rec record, o *outside) error {
	names, err := l.branches(t)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		found, err := l.fetched(t, originBranches(t))
		if err != nil {
			return err
		}
		for _, b := range found {
			names = append(names, b.name)
		}
	}
	var all []pull
	if len(names) > 0 {
		all, err = l.pulls(names[0])
	} else if rec.url != "" {
		all, err = ghJSON[pull](l, "pr", "view", rec.url, "--json", pullFields)
	}
	if err != nil {
		return err
	}

	var newest *pull
	for i := range all {
		p := &all[i]
		if p.IsCrossRepository {
			continue
		}
		number := strconv.Itoa(p.Number)
		settled := rec.hasAnswer(mergedPull(p.Number))
		if p.State == "MERGED" {
			if _, err := git(l.trusted, "fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head",
				"origin", fmt.Sprintf("+refs/pull/%d/head:%s", p.Number, pullHead), "+refs/heads/"+l.base+":"+baseNow); err != nil {
				return err
			}
			done, err := l.contains(pullHead, rec.leaves)
			if err == nil && !done {
				done, err = l.addsNothing(t, rec, p)
			}
			if err == nil && done && settled { // the base may have lost the merge commit, for example by a forced push
				done, err = l.contains(baseNow, p.MergeCommit.Oid)
			}
			if err != nil {
				return err
			}
			if done {
				o.merged, o.question = p, ""
				return nil
			}
			o.landed = append(o.landed, p)
			if known, err := l.has(rec.leaves); err != nil {
				return err
			} else if known && !settled && o.question == "" {
				if older, err := l.contains(rec.leaves, pullHead); err != nil {
					return err
				} else if !older {
					o.question = fmt.Sprintf("%s at %.7s, which does not contain the last recorded commit, %.7s, nor the reverse. "+
						"What should change before the loop opens a new one?", mergedPull(p.Number), p.HeadRefOid, rec.leaves)
				}
			}
		}
		// An open one is never settled: GitHub refuses a second for the branch.
		if settled && p.State == "MERGED" || p.State == "CLOSED" && rec.hasAnswer(closedPull(number, p.HeadRefOid)) {
			continue
		}
		if newest == nil {
			newest = p
		}
		if p.State == "OPEN" && o.open == nil {
			o.open = p
		}
	}
	if o.question == "" && o.open == nil && newest != nil && newest.State == "CLOSED" {
		o.question = closedPull(strconv.Itoa(newest.Number), newest.HeadRefOid) + ". What should change before the loop opens a new one?"
	}
	return nil
}

// addsNothing reports whether the base already has all that t's branch would
// bring after the merge of p, bookkeeping aside: the last recorded commit and what
// is on origin.
func (l *loop) addsNothing(t *ticket.Ticket, rec record, p *pull) (bool, error) {
	found, err := l.fetched(t, originBranches(t))
	if err != nil {
		return false, err
	}
	for _, b := range append(found, branch{sha: rec.leaves}) {
		if known, err := l.has(b.sha); err != nil || !known {
			return false, err
		}
		tip, conflicts, err := l.joined(b.sha, p)
		if err != nil || slices.ContainsFunc(conflicts, isCode) {
			return false, err
		}
		tree, conflicts, err := l.mergeTree("", baseNow, tip)
		if err != nil || slices.ContainsFunc(conflicts, isCode) {
			return false, err
		}
		if same, err := l.yes("diff", "--quiet", baseNow, tree, "--", ".", ":(exclude)tickets"); err != nil || !same {
			return false, err
		}
	}
	return true, nil
}

// joined is tip, or, when tip builds on p's head and p was squashed or rebased
// into the base, a merge of tip with that commit. Git cannot tell that the base has
// p's changes: it would bring back what tip has removed since, and see conflicts
// where there are none. The merge records it, so that every later one is right.
func (l *loop) joined(tip string, p *pull) (sha string, conflicts []string, err error) {
	merge := p.MergeCommit.Oid
	for _, c := range []struct {
		in, commit string
		want       bool
	}{{baseNow, merge, true}, {tip, merge, false}, {tip, p.HeadRefOid, true}, {merge, p.HeadRefOid, false}} {
		if has, err := l.contains(c.in, c.commit); err != nil || has != c.want {
			return tip, nil, err
		}
	}
	// What both sides have: p's changes and the base as tip last saw it.
	seen, err := git(l.trusted, "merge-base", tip, merge)
	if err != nil {
		return "", nil, err
	}
	common, _, err := l.merge("", p.HeadRefOid, seen, "common") // conflicts in it matter only where the two sides differ
	if err != nil {
		return "", nil, err
	}
	return l.merge(common, tip, merge, fmt.Sprintf("Record the merge of PR #%d into %s", p.Number, l.base))
}

func isCode(file string) bool { return !strings.HasPrefix(file, "tickets/") }

// mergeTree merges two commits without a checkout and returns the tree and the
// files that conflict. from is the commit to compare with, "" for the one git finds.
func (l *loop) mergeTree(from, ours, theirs string) (tree string, conflicts []string, err error) {
	args := []string{"merge-tree", "--write-tree", "-z", "--name-only", "--no-messages"}
	if from != "" {
		args = append(args, "--merge-base="+from)
	}
	out, err := gitIn(l.trusted, nil, append(args, ours, theirs)...)
	names := strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
	if exit := new(exec.ExitError); errors.As(err, &exit) && exit.ExitCode() == 1 && len(names) > 1 {
		err = nil
	}
	return names[0], names[1:], err
}

// merge is mergeTree with a commit for the result, which no ref names yet.
func (l *loop) merge(from, ours, theirs, message string) (sha string, conflicts []string, err error) {
	tree, conflicts, err := l.mergeTree(from, ours, theirs)
	if err != nil {
		return "", nil, err
	}
	sha, err = git(l.trusted, "commit-tree", tree, "-p", ours, "-p", theirs, "-m", message)
	return sha, conflicts, err
}

// fetchBranches fetches t's branches on origin.
func (l *loop) fetchBranches(t *ticket.Ticket) error {
	_, err := git(l.trusted, "fetch", "--quiet", "--prune", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head",
		"origin", "+refs/heads/"+l.branchPrefix(t)+"*:"+originBranches(t)+"*")
	return err
}

// syncBranch brings t's branch in the trusted clone up to what fetchBranches
// found on origin. What the loop pushed there itself is in takenRef, so anything
// else is a human's. When it cannot tell which code is current it returns the
// question to hold t on: a review of an old copy would be worse than none.
func (l *loop) syncBranch(t *ticket.Ticket, action string, rec record) (question string, err error) {
	prefix := l.branchPrefix(t)
	found, err := l.fetched(t, originBranches(t))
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
		if known, err = l.has(rec.leaves); err != nil {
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

	had := l.taken(t)
	if rec.stage == certified { // another machine may have pushed since
		had = rec.at
	}
	if here, err := l.has(had); err != nil {
		return "", err
	} else if here && len(found) > 0 && found[0].sha != had && found[0].sha != local && !rec.hasAnswer(movedBack(had)) {
		if back, err := l.contains(had, found[0].sha); err != nil {
			return "", err
		} else if back {
			return fmt.Sprintf("%s to %.7s. What should the rework do with the commits that are missing there? "+
				"The loop still has them and pushes them again unless the rework removes them.", movedBack(had), found[0].sha), nil
		}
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

// taken is the commit on origin that is no news for t, or "".
func (l *loop) taken(t *ticket.Ticket) string {
	sha, _ := git(l.trusted, "rev-parse", "--verify", "--quiet", takenRef+t.ID)
	return sha
}

// markTaken remembers what syncBranch found on origin. It runs only after the
// session was recorded, so a run that broke off looks at the same commits again.
func (l *loop) markTaken(t *ticket.Ticket) error {
	found, err := l.fetched(t, originBranches(t))
	if err != nil || len(found) != 1 {
		return err
	}
	return l.take(t, found[0].sha)
}

func (l *loop) take(t *ticket.Ticket, sha string) error {
	_, err := git(l.trusted, "update-ref", takenRef+t.ID, sha)
	return err
}

// has reports whether this clone has commit.
func (l *loop) has(commit string) (bool, error) {
	return l.yes("rev-parse", "--verify", "--quiet", "--end-of-options", commit+"^{commit}")
}

// contains reports whether commit is in the history of tip. A commit that this
// clone does not have is not.
func (l *loop) contains(tip, commit string) (bool, error) {
	if has, err := l.has(commit); err != nil || !has {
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
