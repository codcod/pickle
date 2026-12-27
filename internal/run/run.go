// Package run is `pickle run`, the unattended loop. Next selects the next action
// (T-155); it is a pure function of the ticket tree and pickle.toml. Run performs
// the actions (T-157): loop.go turns, clone.go the two clones and the lock,
// branch.go which copy of a ticket's branch is current, session.go one agent
// session, check.go what its result must satisfy, and record.go the run: History
// lines that are the loop's only state.
package run

import (
	"fmt"
	"strings"

	"github.com/codcod/pickle/internal/audit"
	"github.com/codcod/pickle/internal/board"
	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/lock"
	"github.com/codcod/pickle/internal/move"
	"github.com/codcod/pickle/internal/ticket"
)

// The actions Next can choose.
const (
	Validate  = "validate"
	Rework    = "rework"
	Return    = "return" // back to READY: its session died
	Implement = "implement"
	Refine    = "refine"
	Hold      = "hold" // the ticket reached a limit
)

// Plan is the next action, if any, and why the other unattended tickets wait.
type Plan struct {
	Action   string         // "" when nothing can be selected
	Ticket   *ticket.Ticket // nil when nothing can be selected
	Question string         // what to hold Ticket on; set for Hold only
	Reviewed []Reviewed
	Held     []*ticket.Ticket
	Waiting  []Waiting
	Slots    []Slot
}

// Reviewed is a ticket whose last review was clean: it waits to be published.
type Reviewed struct {
	Ticket *ticket.Ticket
	SHA    string // the reviewed commit
}

// Waiting is a ticket that cannot be worked on yet, and the first reason why.
type Waiting struct {
	Ticket *ticket.Ticket
	Reason string
}

// Slot is a WIP-limited state of one child that has no room left.
type Slot struct {
	State   flow.State
	Limit   int
	Tickets []*ticket.Ticket
}

// rows is the selection table, in order of precedence. slots names the states
// that need room for one more ticket.
var rows = []struct {
	state  string
	action string
	deps   bool
	slots  []string
}{
	{state: "in-review", action: Validate},
	{state: "rework", action: Rework, slots: []string{"in-review"}},
	{state: "in-development", action: Return},
	{state: "ready", action: Implement, deps: true, slots: []string{"in-development", "in-review"}},
	{state: "to-do", action: Refine, deps: true, slots: []string{"in-development", "in-review"}},
}

// Next applies the table to tickets. The first row with a workable ticket wins,
// and board.Sort decides inside a row.
func Next(def *flow.Definition, cfg *config.Config, tickets []*ticket.Ticket) Plan {
	var p Plan
	byID := make(map[string]*ticket.Ticket, len(tickets))
	byDir := map[string][]*ticket.Ticket{}
	for _, t := range tickets {
		byID[t.ID] = t
		byDir[t.Dir] = append(byDir[t.Dir], t)
	}

	for _, r := range rows {
		st, _ := def.ByToken(r.state)
		board.Sort(byDir[st.Dir], st, byID)
		for _, t := range byDir[st.Dir] {
			if t.Process(def, cfg.ProcessName()) != config.ProcessUnattended {
				continue
			}
			if t.Hold() != "" {
				p.Held = append(p.Held, t)
				continue
			}
			rec := readRecord(def, t.Text)
			if r.action == Validate && rec.cleanAt != "" {
				p.Reviewed = append(p.Reviewed, Reviewed{t, rec.cleanAt})
				continue
			}
			action, slots, question := r.action, r.slots, rec.limit(r.action)
			if question != "" {
				action, slots = Hold, nil // a hold fills no slot
			}
			if err := blocked(def, cfg, tickets, byID, t, r.deps, slots); err != nil {
				p.Waiting = append(p.Waiting, Waiting{t, err.Error()})
				continue
			}
			if p.Ticket == nil {
				p.Action, p.Ticket, p.Question = action, t, question
			}
		}
	}

	for i := range cfg.Projects {
		child := &cfg.Projects[i]
		for _, st := range def.WIPStates() {
			if move.CheckWIP(tickets, cfg, child.Name, st) == nil {
				continue
			}
			limit, _ := child.WIPLimitFor(st.WIPKey)
			s := Slot{State: st, Limit: limit}
			for _, t := range byDir[st.Dir] {
				if t.Project() == child.Name {
					s.Tickets = append(s.Tickets, t)
				}
			}
			p.Slots = append(p.Slots, s)
		}
	}
	return p
}

// Supported refuses a configuration `pickle run` cannot work with.
func Supported(cfg *config.Config) error {
	if cfg.Unattended == nil {
		return fmt.Errorf("%s has no [unattended] section — add one to use this command", config.FileName)
	}
	if l := cfg.ResolvedLayout(); l != config.LayoutInTree {
		return fmt.Errorf("layout %q is not supported (needs %q)", l, config.LayoutInTree)
	}
	if len(cfg.Unattended.Sandbox) == 0 {
		return fmt.Errorf("%s sets no sandbox in [unattended] — sessions run without permission prompts, so name the command "+
			"that isolates them, or set sandbox = [\"env\"] to run without isolation", config.FileName)
	}
	return nil
}

// Select audits the tree at root and applies Next to it. Only an audit error
// stops it, not a warning.
func Select(root string, cfg *config.Config) (Plan, error) {
	def := flow.ForName(cfg.FlowName())
	var plan Plan
	err := lock.WithShared(root, func() error {
		if err := auditErr(root, cfg); err != nil {
			return err
		}
		tickets, _ := ticket.LoadAll(def, root) // load problems are audit errors
		plan = Next(def, cfg, tickets)
		return nil
	})
	return plan, err
}

func auditErr(root string, cfg *config.Config) error {
	if a := audit.Audit(root, cfg); len(a.Errors) > 0 {
		return fmt.Errorf("board audit reports %d error(s): %s", len(a.Errors), strings.Join(a.Errors, "; "))
	}
	return nil
}

// blocked returns the first reason t cannot be worked on now, or nil.
func blocked(def *flow.Definition, cfg *config.Config, tickets []*ticket.Ticket, byID map[string]*ticket.Ticket, t *ticket.Ticket, deps bool, slots []string) error {
	if child, ok := cfg.Project(t.Project()); ok && child.Rick {
		return fmt.Errorf("child %q has rick = true, which unattended brine does not support", child.Name)
	}
	if deps {
		if err := move.UnmetDependency(def, t, byID); err != nil {
			return err
		}
	}
	for _, token := range slots {
		st, _ := def.ByToken(token)
		if err := move.CheckWIP(tickets, cfg, t.Project(), st); err != nil {
			return err
		}
	}
	return nil
}
