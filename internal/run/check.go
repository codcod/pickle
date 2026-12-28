package run

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/codcod/pickle/internal/board"
	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/ticket"
)

// Where a session's result is fetched to. Nothing below refs/heads/ changes
// before the result is accepted.
const (
	sessionBase   = "refs/pickle/session/base"
	sessionBranch = "refs/pickle/session/branch/"
)

const (
	planSection   = "Implementation Plan"
	amendedPrefix = "plan amended inline:"
)

// ends is the state in which each outcome of an action leaves its ticket. A
// held ticket may be anywhere.
var ends = map[string]map[string]string{
	Refine:    {outcomeDone: "ready"},
	Implement: {outcomeDone: "in-review", outcomeSentBack: "to-do"},
	Rework:    {outcomeDone: "in-review"},
	Validate:  {outcomeClean: "in-review", outcomeBlocking: "rework"},
	Certify:   {outcomeClean: "in-review", outcomeBlocking: "rework"},
}

// branch is a ticket's feature branch as a session left it.
type branch struct{ name, sha string }

// fetchSession brings the work clone's base and t's branches into the trusted
// clone. It is the only git command that may read the work clone once a session
// ran there: a fetch runs no hook and no command configured in it.
func (l *loop) fetchSession(t *ticket.Ticket) error {
	_, err := git(l.trusted, "-c", "transfer.fsckObjects=true", "fetch", "--quiet", "--prune", "--no-tags",
		"--no-recurse-submodules", "--no-write-fetch-head", l.work,
		"+refs/heads/"+l.base+":"+sessionBase, "+refs/heads/"+l.branchPrefix(t)+"*:"+sessionBranch+"*")
	return err
}

// fetched lists t's branches that were fetched to the refs below dir.
func (l *loop) fetched(t *ticket.Ticket, dir string) ([]branch, error) {
	out, err := git(l.trusted, "for-each-ref", "--format=%(objectname) %(refname)", dir)
	var all []branch
	for line := range strings.Lines(out) {
		sha, ref, _ := strings.Cut(strings.TrimSpace(line), " ")
		all = append(all, branch{l.branchPrefix(t) + strings.TrimPrefix(ref, dir), sha})
	}
	return all, err
}

// checkBranch returns t's fetched branch, or nil when there is none. The branch
// may hold no bookkeeping of its own, and there may be only one.
func (l *loop) checkBranch(t *ticket.Ticket) (*branch, error) {
	found, err := l.fetched(t, sessionBranch)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	if len(found) > 1 {
		return nil, fmt.Errorf("left %d branches for the ticket instead of one", len(found))
	}
	b := &found[0]
	// --full-history, or git would skip a side branch whose changes were undone.
	touching, err := git(l.trusted, "log", "--full-history", "--no-merges", "--format=%h", l.head+".."+b.sha, "--", "tickets")
	if err != nil {
		return nil, err
	}
	if related, err := l.yes("merge-base", l.head, b.sha); err != nil {
		return nil, err
	} else if !related {
		return nil, fmt.Errorf("left a branch without the history of %s", l.base)
	}
	// Merging the base is no bookkeeping, unless the merge keeps an older tickets/.
	changed, err := git(l.trusted, "diff", "--name-only", l.head+"..."+b.sha, "--", "tickets")
	if err != nil {
		return nil, err
	}
	if touching == "" && changed != "" {
		touching = b.sha[:7]
	}
	if touching != "" {
		return nil, fmt.Errorf("committed tickets/ on the feature branch (%s)", strings.Join(strings.Fields(touching), ", "))
	}
	return b, nil
}

// check judges the fetched result of a session that worked on t and reported
// outcome. The error is the reason to reject it. filed lists the ids of the
// tickets the session created. It leaves the trusted clone on the session's
// result, so prepare must run next.
func (l *loop) check(t *ticket.Ticket, action, outcome string) (b *branch, filed []string, err error) {
	if err := l.checkPaths(); err != nil {
		return nil, nil, err
	}
	if b, err = l.checkBranch(t); err != nil {
		return nil, nil, err
	}
	if b == nil && action != Refine && slices.Contains([]string{outcomeDone, outcomeClean, outcomeBlocking}, outcome) {
		return nil, nil, fmt.Errorf("left no branch %s*", l.branchPrefix(t))
	}
	if action == Certify && b != nil {
		// for-each-ref, because a branch under a new name is no git error.
		tip, err := git(l.trusted, "for-each-ref", "--format=%(objectname)", "refs/heads/"+b.name)
		if err != nil {
			return nil, nil, err
		}
		if tip != b.sha {
			return nil, nil, errors.New("moved the branch, which a certifying review must leave as it is")
		}
	}

	before, _ := ticket.LoadAll(l.def, l.trusted)
	// Safe to check out: checkPaths found only regular files below tickets/.
	if _, err := git(l.trusted, "reset", "--quiet", "--hard", sessionBase); err != nil {
		return nil, nil, err
	}
	if err := board.Regenerate(l.def, l.trusted, l.cfg); err != nil {
		return nil, nil, err
	}
	if err := auditErr(l.trusted, l.cfg); err != nil {
		return nil, nil, err
	}
	after, _ := ticket.LoadAll(l.def, l.trusted)
	filed, err = checkTickets(l.def, l.cfg, before, after, t.ID, action, outcome)
	return b, filed, err
}

// checkPaths refuses a result that changes anything but regular files below
// tickets/. A symlink there would make the loop write outside its clone.
func (l *loop) checkPaths() error {
	out, err := gitIn(l.trusted, nil, "diff-tree", "-r", "-z", "--no-renames", l.head, sessionBase)
	if err != nil {
		return err
	}
	fields := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		meta, path := strings.Fields(fields[i]), fields[i+1] // ":<old mode> <new mode> …"
		if !strings.HasPrefix(path, "tickets/") {
			return fmt.Errorf("changed %s on %s, where only tickets/ may change", path, l.base)
		}
		if !slices.Contains([]string{"000000", "100644", "100755"}, meta[1]) {
			return fmt.Errorf("made %s something other than a regular file", path)
		}
	}
	return nil
}

// checkTickets compares the tickets before and after a session on ticket id.
func checkTickets(def *flow.Definition, cfg *config.Config, before, after []*ticket.Ticket, id, action, outcome string) (filed []string, err error) {
	now := make(map[string]*ticket.Ticket, len(after))
	for _, t := range after {
		now[t.ID] = t
	}
	for _, old := range before {
		t, ok := now[old.ID]
		if !ok {
			return nil, fmt.Errorf("removed %s", old.ID)
		}
		delete(now, old.ID)
		if t.Dir != old.Dir && t.ID != id {
			return nil, fmt.Errorf("moved %s, which it was not working on", t.ID)
		}
		if was, is := old.Front["process"], t.Front["process"]; was != is {
			// Pickup writes down the process the ticket already had.
			pickup := t.ID == id && was == "" && is == old.Process(def, cfg.ProcessName())
			if !pickup {
				return nil, fmt.Errorf("changed the process of %s", t.ID)
			}
		}
		if old.Hold() != "" && t.Hold() != old.Hold() {
			return nil, fmt.Errorf("changed or cleared the hold of %s", t.ID)
		}
		if !slices.Equal(reserved(def, old), reserved(def, t)) {
			return nil, fmt.Errorf("changed the %q or %q lines of %s", strings.TrimSpace(runPrefix), answeredPrefix, t.ID)
		}
		if t.ID != id {
			continue
		}
		if err := checkEnd(def, t, action, outcome); err != nil {
			return nil, err
		}
		wasPlan, _ := ticket.SectionBody(old.Text, planSection)
		isPlan, _ := ticket.SectionBody(t.Text, planSection)
		if action != Refine && wasPlan != isPlan && amendments(def, t) <= amendments(def, old) {
			return nil, fmt.Errorf("changed the %s without a %q line", planSection, amendedPrefix)
		}
	}
	for _, t := range after { // what is left in now is new; keep the file order
		if now[t.ID] == nil {
			continue
		}
		if len(reserved(def, t)) > 0 {
			return nil, fmt.Errorf("filed %s with a %q or %q line", t.ID, strings.TrimSpace(runPrefix), answeredPrefix)
		}
		if st, _ := def.ByDir(t.Dir); st.Terminal {
			return nil, fmt.Errorf("filed %s as %s", t.ID, st.Name)
		}
		filed = append(filed, t.ID)
	}
	return filed, nil
}

// checkEnd compares where the ticket is with what the session reported.
func checkEnd(def *flow.Definition, t *ticket.Ticket, action, outcome string) error {
	st, _ := def.ByDir(t.Dir)
	if outcome == outcomeHeld {
		if t.Hold() == "" {
			return fmt.Errorf("reported %q, but the ticket has no hold", outcome)
		}
		return nil
	}
	token, ok := ends[action][outcome]
	if !ok {
		return fmt.Errorf("reported %q, which %s cannot end in", outcome, phase(action))
	}
	if want, _ := def.ByToken(token); want.Dir != t.Dir {
		return fmt.Errorf("reported %q, but the ticket is in %s", outcome, st.Name)
	}
	if t.Hold() != "" {
		return fmt.Errorf("reported %q, but the ticket is held", outcome)
	}
	return nil
}

// reserved lists the History lines only the loop and `ticket answer` write.
func reserved(def *flow.Definition, t *ticket.Ticket) []string {
	return historyLines(def, t, runPrefix, answeredPrefix)
}

func amendments(def *flow.Definition, t *ticket.Ticket) int {
	return len(historyLines(def, t, amendedPrefix))
}

func historyLines(def *flow.Definition, t *ticket.Ticket, prefixes ...string) []string {
	var out []string
	for _, e := range ticket.HistoryEntries(def, t.Text) {
		if slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(e.Text, p) }) {
			out = append(out, e.Date+" "+e.Text)
		}
	}
	return out
}
