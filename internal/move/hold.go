// Holds (T-153): `pickle ticket hold` records an open question on a ticket and
// `pickle ticket answer` clears it. They live beside Move because a hold that
// frees a WIP slot is a move, and both must be one write under the tree lock.
// Note (T-157) is the same write without a hold: one History line. Block (T-158)
// is a move to REWORK together with the finding that caused it.

package move

import (
	"fmt"
	"strings"

	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/lock"
	"github.com/codcod/pickle/internal/ticket"
)

// Hold records question on ticket id. A ticket in a WIP-limited state also
// moves out of it, so that waiting on a human does not fill the slot. Errors
// follow Move's partial-failure contract.
func Hold(root string, cfg *config.Config, id, question string) (Result, error) {
	if err := ticket.ValidateQuestion(question); err != nil {
		return Result{}, err
	}
	question = sanitizeReason(question)
	return locked(root, func() (Result, error) {
		var res Result
		def := flow.ForName(cfg.FlowName())
		t, st, err := loadOne(def, root, id)
		if err != nil {
			return res, err
		}
		res.From, res.To = st.Name, st.Name
		if st.Terminal {
			return res, fmt.Errorf("cannot hold %s: it is %s", id, st.Name)
		}
		if q := t.Hold(); q != "" {
			return res, fmt.Errorf("%s is already held on %q — answer that first", id, q)
		}
		text, err := ticket.SetHold(t.Text, question)
		if err != nil {
			return res, fmt.Errorf("%s: %w", id, err)
		}
		note := "held: " + question

		target, moves := def.HoldTarget(t.Dir)
		if !moves {
			return apply(root, cfg, def, t, t.Dir, appendNote(text, note), res)
		}
		res.To = target.Name
		// A state that requires ## Review would refuse a hold set before any
		// finding was recorded, so say that there.
		for _, r := range def.Requirements(target.Dir) {
			if r.Section == "Review" && ticket.SectionMissing(text, r.Section) {
				text = appendToSection(text, "## "+r.Section, "Held before any finding was recorded: "+question)
				break
			}
		}
		if err := gate(def, target, text); err != nil {
			return res, fmt.Errorf("cannot hold %s: %w", id, err)
		}
		return apply(root, cfg, def, t, target.Dir, appendHistory(text, st.Name, target.Name, note), res)
	})
}

// Answer clears ticket id's hold and records the question with answer in
// History. The ticket stays where it is.
func Answer(root string, cfg *config.Config, id, answer string) (Result, error) {
	answer = sanitizeReason(answer)
	if answer == "" {
		return Result{}, fmt.Errorf("answer is empty")
	}
	return locked(root, func() (Result, error) {
		var res Result
		def := flow.ForName(cfg.FlowName())
		t, st, err := loadOne(def, root, id)
		if err != nil {
			return res, err
		}
		res.From, res.To = st.Name, st.Name
		question := t.Hold()
		if question == "" {
			return res, fmt.Errorf("%s is not held", id)
		}
		text, err := ticket.RemoveField(t.Text, "hold")
		if err != nil {
			return res, fmt.Errorf("%s: %w", id, err)
		}
		// Sanitised again: a hand-written question may still carry an arrow.
		note := `hold answered: "` + sanitizeReason(question) + `" — ` + answer
		return apply(root, cfg, def, t, t.Dir, appendNote(text, note), res)
	})
}

// Note appends one dated line with body to ticket id's History. The ticket
// stays where it is.
func Note(root string, cfg *config.Config, id, body string) (Result, error) {
	body = sanitizeReason(body)
	if body == "" {
		return Result{}, fmt.Errorf("note is empty")
	}
	return locked(root, func() (Result, error) {
		def := flow.ForName(cfg.FlowName())
		t, st, err := loadOne(def, root, id)
		if err != nil {
			return Result{}, err
		}
		return apply(root, cfg, def, t, t.Dir, appendNote(t.Text, body), Result{From: st.Name, To: st.Name})
	})
}

// Block records a blocking finding that no session made: it appends finding, in
// markdown, to ticket id's ## Review and moves the ticket to REWORK (T-158).
func Block(root string, cfg *config.Config, id, reason, finding string) (Result, error) {
	reason = sanitizeReason(reason)
	if reason == "" || strings.TrimSpace(finding) == "" {
		return Result{}, fmt.Errorf("a blocking finding needs a reason and a text")
	}
	return locked(root, func() (Result, error) {
		var res Result
		def := flow.ForName(cfg.FlowName())
		t, st, err := loadOne(def, root, id)
		if err != nil {
			return res, err
		}
		target, _ := def.ByToken("rework")
		res.From, res.To = st.Name, target.Name
		if _, ok := def.Kind(t.Dir, target.Dir); !ok {
			return res, fmt.Errorf("illegal transition %s → %s", st.Name, target.Name)
		}
		text := appendToSection(t.Text, "## Review", "\n"+finding)
		if err := gate(def, target, text); err != nil {
			return res, fmt.Errorf("cannot send %s back: %w", id, err)
		}
		return apply(root, cfg, def, t, target.Dir, appendHistory(text, st.Name, target.Name, reason), res)
	})
}

// gate returns an error naming what text lacks to be in state target.
func gate(def *flow.Definition, target flow.State, text string) error {
	var blocking []string
	for _, v := range ticket.GateViolations(def.Requirements(target.Dir), text) {
		if v.Blocking() {
			blocking = append(blocking, v.Message())
		}
	}
	if len(blocking) > 0 {
		return fmt.Errorf("moving to %s: %s", target.Name, strings.Join(blocking, "; "))
	}
	return nil
}

// locked runs fn under the tree's exclusive lock, as Move does.
func locked(root string, fn func() (Result, error)) (Result, error) {
	var res Result
	var err error
	if lockErr := lock.WithExclusive(root, func() error {
		res, err = fn()
		return nil // fn's own error is returned via err, not the lock's
	}); lockErr != nil {
		return res, lockErr
	}
	return res, err
}

// loadOne returns ticket id and its state, refusing a tree with load problems
// or a ticket with duplicate frontmatter keys.
func loadOne(def *flow.Definition, root, id string) (*ticket.Ticket, flow.State, error) {
	tickets, issues := ticket.LoadAll(def, root)
	if len(issues) > 0 {
		return nil, flow.State{}, fmt.Errorf("cannot change a ticket while the board has load problems: %s", strings.Join(issues, "; "))
	}
	for _, t := range tickets {
		if t.ID != id {
			continue
		}
		if len(t.DuplicateKeys) > 0 {
			return nil, flow.State{}, fmt.Errorf("%s: frontmatter has duplicate key(s) %s; fix by hand first",
				id, strings.Join(t.DuplicateKeys, ", "))
		}
		st, _ := def.ByDir(t.Dir)
		return t, st, nil
	}
	return nil, flow.State{}, fmt.Errorf("ticket %s not found", id)
}
