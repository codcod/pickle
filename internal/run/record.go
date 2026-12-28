package run

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/ticket"
)

// The limits of one ticket, counted from its run: lines since its last answered
// hold. Reaching one holds the ticket.
const (
	maxFailed   = 2 // failed attempts in one phase
	maxSentBack = 2 // plans the applicability gate returned to TO DO
	maxRework   = 3
	maxReview   = 10
)

// The prefixes of the History lines that sessions may not touch.
const (
	runPrefix      = "run: "
	answeredPrefix = "hold answered:"
)

var (
	resultRE    = regexp.MustCompile(`^run: (\S+) \d+ (done|sent back|clean|blocking|held)(?:, leaves (\S+))?$`)
	failedRE    = regexp.MustCompile(`^run: (\S+) failed, attempt \d+: (.*)$`)
	certifiedRE = regexp.MustCompile(`^run: certified (\S+) as (\S+?)(, no checks)?$`)
)

// What the loop does itself is counted in run: lines too, beside the sessions.
const (
	phaseUpdate = "update" // merging the base into the branch
	phaseChecks = "checks" // the project's commands and CI
)

// stage is how far a ticket's commit has come.
type stage int

const (
	unreviewed stage = iota
	reviewed         // the last review was clean
	verified         // the commands passed and the certifying review was clean
	certified        // CI passed too
)

// phase is the name an action has in run: lines and commit messages.
func phase(action string) string {
	if action == Validate {
		return "review"
	}
	return action
}

// record is what a ticket's run: lines since its last answered hold add up to.
type record struct {
	results    map[string]int    // accepted results per phase
	failed     map[string]int    // failed attempts per phase
	lastFailed map[string]string // the last failure's reason per phase
	sentBack   int
	stage      stage // of the commit at
	at         string
	url        string   // the pull request of the last certificate, whether or not a hold was answered since
	noChecks   bool     // that certificate had no CI to wait for
	byHand     bool     // somebody moved it to IN REVIEW after the last line
	leaves     string   // the last recorded commit, whether or not a hold was answered since
	givenUp    bool     // the answer to a hold was to continue without that commit
	lastReason string   // the last transition's reason
	answered   []string // the questions of all answered holds
}

func readRecord(def *flow.Definition, text string) record {
	r := record{results: map[string]int{}, failed: map[string]int{}, lastFailed: map[string]string{}}
	entries := ticket.HistoryEntries(def, text)
	for _, e := range entries {
		if m := resultRE.FindStringSubmatch(e.Text); m != nil && m[3] != "" {
			r.leaves = m[3]
		} else if m := certifiedRE.FindStringSubmatch(e.Text); m != nil {
			r.url, r.noChecks = m[2], m[3] != ""
		}
	}
	for _, e := range entries {
		if m := certifiedRE.FindStringSubmatch(e.Text); m != nil {
			// Closing it or moving the branch back once more is a new event.
			closed, back := closedPull(path.Base(m[2]), ""), movedBack(m[1])
			r.answered = slices.DeleteFunc(r.answered, func(q string) bool { return strings.Contains(q, closed) || strings.Contains(q, back) })
		}
		if !strings.HasPrefix(e.Text, answeredPrefix) {
			continue
		}
		if r.leaves != "" && strings.Contains(e.Text, lastRecorded(r.leaves)) {
			r.givenUp = true
		}
		question := e.Text // and not the answer, which may name a pull request for any reason
		if i := strings.LastIndex(question, `" — `); i >= 0 {
			question = question[:i]
		}
		r.answered = append(r.answered, question)
	}
	review, _ := def.ByToken("in-review")
	for i := len(entries) - 1; i >= 0; i-- {
		if strings.HasPrefix(entries[i].Text, answeredPrefix) {
			entries = entries[i+1:]
			break
		}
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Text, runPrefix) {
			// A session's own moves come before its run: line, so this one was made
			// by hand, and an earlier clean review does not cover what led to it.
			if e.Target == review.Name {
				r.stage, r.byHand = unreviewed, true
			}
			continue
		}
		r.byHand = false
		if m := failedRE.FindStringSubmatch(e.Text); m != nil {
			r.failed[m[1]]++
			r.lastFailed[m[1]] = m[2]
			if m[1] != Certify { // which left the reviewed commit as it was
				r.stage = unreviewed
			}
			continue
		}
		was := r.stage
		r.stage = unreviewed
		if m := certifiedRE.FindStringSubmatch(e.Text); m != nil {
			r.stage, r.at = certified, m[1]
		} else if m := resultRE.FindStringSubmatch(e.Text); m != nil {
			r.results[m[1]]++
			switch {
			case m[2] == "sent back":
				r.sentBack++
			case m[1] == phase(Validate) && m[2] == outcomeClean, m[1] == phaseUpdate && m[2] == outcomeDone && was != unreviewed:
				r.stage, r.at = reviewed, m[3]
			case m[1] == Certify && m[2] == outcomeClean:
				r.stage, r.at = verified, m[3]
			}
		}
	}
	r.lastReason = ticket.LastHistoryReason(def, text)
	return r
}

// lastRecorded begins the question about a missing commit. The answer repeats
// it, which is how readRecord knows that sha was given up.
func lastRecorded(sha string) string { return fmt.Sprintf("The last recorded commit, %.7s,", sha) }

// closedPull begins the question about a pull request that was closed at sha.
func closedPull(number, sha string) string {
	return fmt.Sprintf("PR #%s was closed without a merge, at %.7s", number, sha)
}

// mergedPull is in every question about a pull request that was merged.
func mergedPull(number int) string { return fmt.Sprintf("PR #%d was merged", number) }

// hasAnswer reports whether a hold whose question begins with q was answered.
func (r record) hasAnswer(q string) bool {
	return slices.ContainsFunc(r.answered, func(a string) bool { return strings.Contains(a, q) })
}

// limit returns the question to hold the ticket on when action would exceed a
// limit, or "".
func (r record) limit(action string) string {
	p := phase(action)
	switch {
	case action == Return:
		return "" // starts no session
	case r.failed[p] >= maxFailed:
		return fmt.Sprintf("%d %s attempts failed, the last one: %s. Try again?", r.failed[p], p, shorten(r.lastFailed[p], 180))
	case (action == Refine || action == Implement) && r.sentBack >= maxSentBack:
		return fmt.Sprintf("The plan was sent back at pickup %d times, the last time: %s. Refine it again?", r.sentBack, shorten(r.lastReason, 180))
	case action == Rework && r.results[p] >= maxRework:
		return fmt.Sprintf("%d rework rounds did not end in a clean review, the last reason: %s. Continue?", r.results[p], shorten(r.lastReason, 180))
	case (action == Validate || action == Certify) && r.reviews() >= maxReview:
		return fmt.Sprintf("%d reviews did not end the work on this ticket, the last reason: %s. Continue?", r.reviews(), shorten(r.lastReason, 180))
	}
	return ""
}

// reviews counts the ordinary and the certifying reviews.
func (r record) reviews() int { return r.results[phase(Validate)] + r.results[Certify] }

// result is the line for the next accepted result of phase. sha is the commit
// the branch was left at, or "".
func (r record) result(phase, outcome, sha string) string {
	line := fmt.Sprintf("%s%s %d %s", runPrefix, phase, r.results[phase]+1, outcome)
	if sha != "" {
		line += ", leaves " + sha
	}
	return line
}

// failure is the line for the next failed attempt in phase.
func (r record) failure(phase, reason string) string {
	return fmt.Sprintf("%s%s failed, attempt %d: %s", runPrefix, phase, r.failed[phase]+1, shorten(reason, 200))
}

// OneLine makes s safe to print on a terminal and to write as one line: ticket
// text and session output may carry line breaks and escape sequences.
func OneLine(s string) string {
	return strings.TrimSpace(strings.Map(func(c rune) rune {
		switch {
		case unicode.IsSpace(c):
			return ' '
		case unicode.IsControl(c):
			return -1
		}
		return c
	}, s))
}

func shorten(s string, limit int) string {
	r := []rune(OneLine(s))
	if len(r) > limit {
		return string(r[:limit-1]) + "…"
	}
	return string(r)
}
