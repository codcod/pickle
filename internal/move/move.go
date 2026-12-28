// Package move implements `pickle ticket move`: a ticket's status transition as
// one operation — relocate the file between tickets/<status>/ dirs, append a dated
// ## History line, and regenerate the board — behind a state machine, per-child
// WIP limits, sign-off (--reason) rules, and a cross-child dependency+merge gate.
// A completed move leaves internal/audit.Audit reporting zero errors.
package move

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/codcod/pickle/internal/atomicfile"
	"github.com/codcod/pickle/internal/audit"
	"github.com/codcod/pickle/internal/board"
	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/lock"
	"github.com/codcod/pickle/internal/ticket"
)

// Result records a completed move for the CLI summary.
type Result struct {
	From     string // source status display name
	To       string // target status display name
	Path     string // new path, relative to root
	OldPath  string // previous path, relative to root (the file removed); "" when the ticket stayed put
	Warnings []string
}

// Move performs the transition of ticket id to the status named by token.
//
// The whole operation — load, every gate check, both writes and the
// post-move board regeneration and audit — runs behind the tree's exclusive
// lock (T-101, internal/lock), so a concurrent `pickle` process never reads
// the tree mid-decision or mid-write. The lock spans load→check→write, not
// just the write: a lock around the write alone would leave every check it
// guards racing against a concurrent mover. The lock excludes other *pickle*
// processes; it is not a crash-recovery mechanism (see the partial-failure
// contract below) and it is not a substitute for the write-new-then-remove-old
// ordering decided below (D7) — no lock can close a window this process does
// not survive to unlock.
//
// # Partial-failure contract
//
// Move performs up to three writes with no rollback (new file, remove old,
// regenerate the board) and then a post-condition audit. A non-nil error
// does NOT mean nothing happened: three of its failure paths return an error
// after the move has already been applied, and Result is partially populated
// in two of them. A caller must inspect Result, not just the error, to know
// which of these four states it is in:
//
//  1. Not applied. Any failure before the new-file write below (an unknown
//     status, a load problem, the ticket not found, an illegal transition, a
//     missing --reason, an unmet gate, a WIP or dependency refusal, or now a
//     lock-acquisition timeout). Result is the zero value.
//  2. Applied, board stale. The new file was written and the old one removed,
//     but board.Regenerate then failed. Result.Path and Result.OldPath are
//     set; the ticket has genuinely changed status and its History line has
//     genuinely been appended. Recovery is `pickle board sync`.
//  3. Applied, tree dirty. The move and the board regeneration both
//     succeeded, but the post-move audit reported errors elsewhere in the
//     tree. Result.Path, Result.OldPath and Result.Warnings are all set; the
//     move itself stands and something unrelated in the tree is broken.
//  4. Applied, clean. Nil error.
//
// What the lock does not cover: D7's write-new-then-remove-old ordering
// still exists because a crash between the two writes is a window the lock
// cannot close (the lock is released the instant its holding process dies) —
// a human recovers from that case by deleting the stale duplicate, per D7
// below, exactly as before this ticket.
func Move(root string, cfg *config.Config, id, token, reason string) (Result, error) {
	var res Result
	var err error
	lockErr := lock.WithExclusive(root, func() error {
		res, err = move(root, cfg, id, token, reason)
		return nil // move's own error is returned via err, not the lock's
	})
	if lockErr != nil {
		return res, lockErr
	}
	return res, err
}

// move is Move's body, run while the caller holds the exclusive tree lock.
func move(root string, cfg *config.Config, id, token, reason string) (Result, error) {
	var res Result
	reason = sanitizeReason(reason)
	def := flow.ForName(cfg.FlowName())

	target, ok := def.ByToken(token)
	if !ok {
		return res, fmt.Errorf("unknown status %q", token)
	}

	tickets, issues := ticket.LoadAll(def, root)
	if len(issues) > 0 {
		return res, fmt.Errorf("cannot move while the board has load problems: %s", strings.Join(issues, "; "))
	}
	byID := make(map[string]*ticket.Ticket, len(tickets))
	for _, t := range tickets {
		byID[t.ID] = t
	}
	t, ok := byID[id]
	if !ok {
		return res, fmt.Errorf("ticket %s not found", id)
	}

	from, _ := def.ByDir(t.Dir)
	res.From, res.To = from.Name, target.Name

	if target.Dir == t.Dir {
		return res, fmt.Errorf("%s is already in %s", id, from.Name)
	}
	kind, ok := def.Kind(t.Dir, target.Dir)
	if !ok {
		return res, fmt.Errorf("illegal transition %s → %s (from %s, legal: %s)",
			from.Name, target.Name, from.Name, legalTargets(def, t.Dir))
	}
	// A held ticket carries an open question, so it may step back, go to rework
	// or be dropped, but never advance towards DONE (T-153).
	if q := t.Hold(); q != "" && kind == flow.Forward {
		return res, fmt.Errorf("cannot move %s to %s: it is held on %q — answer first: pickle ticket answer %s \"<text>\"",
			id, target.Name, q, id)
	}
	if def.RequiresReason(t.Dir, target.Dir) && reason == "" {
		return res, fmt.Errorf("moving %s to %s requires --reason", id, target.Name)
	}

	// Gate table (T-081): a Blocking requirement unmet by the ticket's own
	// text refuses the move outright, before anything is written. Advisory
	// violations are deliberately not reported here — the post-move audit
	// self-check below already prints them (board audit's own walk over the
	// same table), and reporting both would double-report the same finding.
	var blocking []string
	for _, v := range ticket.GateViolations(def.Requirements(target.Dir), t.Text) {
		if v.Blocking() {
			blocking = append(blocking, v.Message())
		}
	}
	if len(blocking) > 0 {
		return res, fmt.Errorf("cannot move %s to %s: %d unmet gate requirement(s): %s",
			id, target.Name, len(blocking), strings.Join(blocking, "; "))
	}

	proj := t.Project()

	// WIP gate: moving into a WIP-limited state (in-development / in-review
	// for brine).
	if target.WIPKey != "" {
		if err := CheckWIP(tickets, cfg, proj, target); err != nil {
			return res, err
		}
	}

	// Cross-child dependency + merge gate: pickup only — entering the state a
	// ticket is built in (def.Pickup(), T-081; for brine, IN DEVELOPMENT — a
	// validated Definition always has one, so there is no fails-open miss
	// case left to guard against, unlike the WIP-key lookup this replaced).
	// depends-on only — spawned-by is lineage and must never gate a pickup,
	// which is what move_test.go's TestSpawnedByDoesNotGatePickup guards.
	if target.Dir == def.Pickup().Dir {
		if err := UnmetDependency(def, t, byID); err != nil {
			return res, fmt.Errorf("cannot pick up %s: %w", id, err)
		}
	}

	// --- apply (all checks passed) ---
	text := t.Text
	// Pickup pins the effective process to the ticket, so that the project
	// default no longer reaches it, even if it returns to a state before pickup
	// (T-155). t still sits before pickup, so Process reads the project default.
	if target.Dir == def.Pickup().Dir && t.Front["process"] == "" {
		var err error
		if text, err = ticket.SetField(text, id, "process", t.Process(def, cfg.ProcessName())); err != nil {
			return res, fmt.Errorf("%s: %w", id, err)
		}
	}
	return apply(root, cfg, def, t, target.Dir, appendHistory(text, from.Name, target.Name, reason), res)
}

// apply writes text as t's new content under tickets/dir, removes the old file
// when the path changed, regenerates the board and audits — the tail every
// writer in this package shares, under the partial-failure contract on Move.
//
// D7 (T-014·4): write the updated text to the NEW path first, then remove the
// old file — never append-then-rename. A crash between the two leaves a
// duplicate id, which the audit reports and a human recovers by deleting the
// stale copy; it can no longer leave a ticket whose History records a
// transition that did not happen.
func apply(root string, cfg *config.Config, def *flow.Definition, t *ticket.Ticket, dir, text string, res Result) (Result, error) {
	newRel := filepath.Join("tickets", dir, t.Base()+".md")
	newPath := filepath.Join(root, newRel)
	if err := os.MkdirAll(filepath.Dir(newPath), 0o755); err != nil {
		return res, err
	}
	if err := atomicfile.WriteFile(newPath, []byte(text)); err != nil {
		return res, err
	}
	if dir != t.Dir {
		if err := os.Remove(t.Path); err != nil {
			return res, err
		}
		res.OldPath = filepath.Join("tickets", t.Dir, t.Base()+".md")
	}
	res.Path = newRel

	if err := board.Regenerate(def, root, cfg); err != nil {
		return res, fmt.Errorf("wrote the ticket but failed to regenerate board: %w", err)
	}

	// Post-move self-check: the tree must stay audit-clean.
	a := audit.Audit(root, cfg)
	res.Warnings = withoutUnfinalizedMerge(a.Warnings, a.UnfinalizedMerges)
	if len(a.Errors) > 0 {
		return res, fmt.Errorf("move applied but board audit now reports %d error(s): %s",
			len(a.Errors), strings.Join(a.Errors, "; "))
	}
	return res, nil
}

// withoutUnfinalizedMerge drops audit's own-ticket DONE-but-unmerged warnings
// (T-092) from what a single `ticket move` call surfaces (T-133): that scan
// covers the whole tree unconditionally, so left in, a stale merge on any one
// ticket reprints on every unrelated move for as long as it stays unmerged.
// `pickle board audit`, run explicitly, still reports it in full.
func withoutUnfinalizedMerge(warnings, unfinalized []string) []string {
	if len(unfinalized) == 0 {
		return warnings
	}
	drop := make(map[string]bool, len(unfinalized))
	for _, w := range unfinalized {
		drop[w] = true
	}
	kept := make([]string, 0, len(warnings))
	for _, w := range warnings {
		if !drop[w] {
			kept = append(kept, w)
		}
	}
	return kept
}

// UnmetDependency returns the first depends-on of t that is not done and merged,
// or nil when t may be picked up. byID indexes the whole tree.
func UnmetDependency(def *flow.Definition, t *ticket.Ticket, byID map[string]*ticket.Ticket) error {
	satisfied := def.DependencySatisfied()
	for _, dep := range t.DependsOn {
		dt, ok := byID[dep]
		if !ok {
			return fmt.Errorf("dependency %s does not exist", dep)
		}
		if dt.Dir != satisfied.Dir {
			st, _ := def.ByDir(dt.Dir)
			return fmt.Errorf("dependency %s is in %s (must be %s and merged)", dep, st.Name, satisfied.Name)
		}
		if !ticket.HasMergeLine(def, dt.Text) {
			return fmt.Errorf("dependency %s is %s but not recorded as merged to its child's base", dep, satisfied.Name)
		}
	}
	return nil
}

// CheckWIP returns an error when child proj has no room for one more ticket in
// target.
func CheckWIP(tickets []*ticket.Ticket, cfg *config.Config, proj string, target flow.State) error {
	p, ok := cfg.Project(proj)
	if !ok {
		return nil // unregistered project is an audit concern, not a move gate
	}
	limit, ok := p.WIPLimitFor(target.WIPKey)
	if !ok {
		return nil // target names no known WIP key — nothing to enforce
	}
	count := 0
	for _, t := range tickets {
		if t.Project() == proj && t.Dir == target.Dir {
			count++
		}
	}
	if count+1 > limit {
		return fmt.Errorf("WIP: child %q already at its %s limit (%d)", proj, target.Name, limit)
	}
	return nil
}

// appendHistory records a transition under ## History.
func appendHistory(text, from, to, reason string) string {
	body := from + " → " + to
	if reason != "" {
		body += ": " + reason
	}
	return appendNote(text, body)
}

// appendNote records a dated bullet under ## History.
func appendNote(text, body string) string {
	return appendToSection(text, "## History", "- "+time.Now().Format("2006-01-02")+" — "+body)
}

// appendToSection inserts line at the end of the section headed by heading
// (before the next ## heading, or EOF).
func appendToSection(text, heading, line string) string {
	lines := strings.Split(text, "\n")
	histStart := -1
	for i, ln := range lines {
		// Not for an indented line: internal/ticket reads none as a heading either,
		// and command output in ## Review is indented for that reason (T-158).
		if strings.TrimRight(ln, " \t\r") == heading {
			histStart = i
			break
		}
	}
	if histStart == -1 { // no such section: append one
		out := strings.TrimRight(text, "\n")
		return out + "\n\n" + heading + "\n\n" + line + "\n"
	}
	// End of the section: next "## " heading, or EOF.
	end := len(lines)
	for i := histStart + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			end = i
			break
		}
	}
	// Insert after the last non-empty line within (histStart, end).
	insertAt := histStart + 1
	for i := histStart + 1; i < end; i++ {
		if strings.TrimSpace(lines[i]) != "" {
			insertAt = i + 1
		}
	}
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:insertAt]...)
	out = append(out, line)
	out = append(out, lines[insertAt:]...)
	return strings.Join(out, "\n")
}

// sanitizeReason strips newlines and neutralises the transition arrow so a reason
// can never be mis-read by ticket.LastHistoryStatus (see the reason-parse guard).
func sanitizeReason(reason string) string {
	r := strings.TrimSpace(reason)
	r = strings.ReplaceAll(r, "\r", " ")
	r = strings.ReplaceAll(r, "\n", " ")
	r = strings.ReplaceAll(r, "→", "->")
	return strings.TrimSpace(r)
}

func legalTargets(def *flow.Definition, dir string) string {
	var names []string
	for _, st := range def.Allowed(dir) {
		names = append(names, st.Name)
	}
	sort.Strings(names)
	if len(names) == 0 {
		return "(none — terminal status)"
	}
	return strings.Join(names, ", ")
}
