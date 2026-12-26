// Package run selects what `pickle run` does next (T-155): the rows of the
// unattended loop that the board alone decides. It is a pure function of the
// ticket tree and pickle.toml, and performs nothing.
package run

import (
	"fmt"

	"github.com/codcod/pickle/internal/board"
	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/flow"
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
)

// Plan is the next action, if any, and why the other unattended tickets wait.
type Plan struct {
	Action  string         // "" when nothing can be selected
	Ticket  *ticket.Ticket // nil when nothing can be selected
	Held    []*ticket.Ticket
	Waiting []Waiting
	Slots   []Slot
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
			if err := blocked(def, cfg, tickets, byID, t, r.deps, r.slots); err != nil {
				p.Waiting = append(p.Waiting, Waiting{t, err.Error()})
				continue
			}
			if p.Ticket == nil {
				p.Action, p.Ticket = r.action, t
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
