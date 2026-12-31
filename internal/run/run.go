// Package run is `pickle run`, the unattended loop. Next selects the next action
// (T-155); it is a pure function of the ticket tree, pickle.toml and what the loop
// found outside them. Run performs the actions (T-157): loop.go turns, clone.go
// the two clones and the lock, branch.go which copy of a ticket's branch is
// current and what became of its pull requests, session.go one agent session,
// check.go what its result must satisfy, certify.go the way from a reviewed commit
// to a certified pull request and a merged one (T-158), github.go what the loop
// asks gh, and record.go the run: History lines that are the loop's only state.
package run

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/codcod/pickle/internal/audit"
	"github.com/codcod/pickle/internal/board"
	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/lock"
	"github.com/codcod/pickle/internal/move"
	"github.com/codcod/pickle/internal/ticket"
	"github.com/codcod/pickle/internal/vcs"
)

// The actions Next can choose.
const (
	Validate  = "validate"
	Rework    = "rework"
	Return    = "return" // back to READY: its session died
	Implement = "implement"
	Refine    = "refine"
	Certify   = "certify" // bring the base in, run the commands, review again
	Publish   = "publish" // push, open the pull request, wait for CI
	Finish    = "finish"  // its pull request was merged
	Hold      = "hold"    // the ticket reached a limit, or something outside needs an answer
)

// Plan is the next action, if any, and why the other unattended tickets wait.
type Plan struct {
	Action    string         // "" when nothing can be selected
	Ticket    *ticket.Ticket // nil when nothing can be selected
	Question  string         // what to hold Ticket on; set for Hold only
	Certified []Certified
	Unpushed  []*ticket.Ticket // verified, but the push is the user's
	Held      []*ticket.Ticket
	Waiting   []Waiting
	Slots     []Slot
}

// Certified is a ticket whose pull request waits to be merged.
type Certified struct {
	Ticket   *ticket.Ticket
	SHA      string
	URL      string
	NoChecks bool // there was no CI to pass
}

// outside is what the loop found about a ticket in review beyond its text.
type outside struct {
	merged   *pull   // the merged pull request that finishes the ticket
	open     *pull   // the one that is open
	landed   []*pull // merged ones that do not finish it, newest first
	question string  // what only the user can settle
	branch   branch  // as it is in the trusted clone
	pushed   string  // the commit of that branch on origin, or ""
	behind   bool    // the base has code that the branch lacks
	yours    bool    // it changes .github/, so the user pushes it
	ci       string  // why CI did not finish in this run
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

// The lists a ticket in review can be on instead of getting an action.
const (
	listCertified = "certified"
	listUnpushed  = "unpushed"
	listWaiting   = "waiting"
)

// reviewOrder is the precedence of the actions within the in-review row.
var reviewOrder = []string{Finish, Hold, Publish, Certify, Validate}

// reviewStep is the action or list for a ticket in review. o is nil when nobody
// looked outside: the run: lines then have the last word.
func reviewStep(rec record, o *outside) string {
	if o == nil {
		o = &outside{branch: branch{sha: rec.at}}
	}
	same := rec.stage != unreviewed && o.branch.sha == rec.at
	switch {
	case o.merged != nil:
		return Finish
	case o.question != "":
		return Hold
	case !same:
		return Validate
	case o.behind || rec.stage == reviewed:
		return Certify
	case rec.stage == certified:
		return listCertified
	case o.yours:
		return listUnpushed
	case o.ci != "":
		return listWaiting
	}
	return Publish
}

// Next applies the table to tickets. The first row with a workable ticket wins,
// and board.Sort decides inside a row, in review only between equal actions.
// found is what is known beyond the tickets, by id; nil for the preview.
func Next(def *flow.Definition, cfg *config.Config, tickets []*ticket.Ticket, found map[string]*outside) Plan {
	var p Plan
	best := len(reviewOrder)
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
			action, slots, rank, question := r.action, r.slots, 0, ""
			if r.state == "in-review" {
				o := found[t.ID]
				action = reviewStep(rec, o)
				switch action {
				case listCertified:
					p.Certified = append(p.Certified, Certified{t, rec.at, rec.url, rec.noChecks})
					continue
				case listUnpushed:
					p.Unpushed = append(p.Unpushed, t)
					continue
				case listWaiting:
					p.Waiting = append(p.Waiting, Waiting{t, o.ci})
					continue
				case Hold:
					question = o.question
				}
				rank = slices.Index(reviewOrder, action)
			}
			if question == "" {
				question = rec.limit(action)
			}
			if question != "" {
				action, slots = Hold, nil // a hold fills no slot
			}
			if err := blocked(def, cfg, tickets, byID, t, r.deps, slots); err != nil {
				p.Waiting = append(p.Waiting, Waiting{t, err.Error()})
				continue
			}
			if p.Ticket == nil || r.state == "in-review" && rank < best {
				p.Action, p.Ticket, p.Question, best = action, t, question, rank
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

var errNestedChild = errors.New(`a child at another path than "." is not supported: the loop works only in the repository that holds the board`)

// Supported refuses a configuration `pickle run` cannot work with, and names
// every problem it has.
func Supported(cfg *config.Config) error {
	var errs []error
	if cfg.Unattended == nil {
		errs = append(errs, fmt.Errorf("%s has no [unattended] section — add one, or run pickle upgrade and "+
			"ask your agent to \"switch this project to unattended\"", config.FileName))
	} else if len(cfg.Unattended.Sandbox) == 0 {
		errs = append(errs, fmt.Errorf("%s sets no sandbox in [unattended] — sessions run without permission prompts, so name the command "+
			"that isolates them", config.FileName))
	}
	if l := cfg.ResolvedLayout(); l != config.LayoutInTree {
		errs = append(errs, fmt.Errorf("layout %q is not supported (needs %q)", l, config.LayoutInTree))
	}
	if slices.ContainsFunc(cfg.Projects, func(p config.Project) bool { return !vcs.IsRepoRoot(p.Path) }) {
		errs = append(errs, errNestedChild)
	}
	return errors.Join(errs...)
}

// Select audits the tree at root and applies Next to it, for the preview. Only an
// audit error stops it, not a warning.
func Select(root string, cfg *config.Config) (Plan, error) { return selectNext(root, cfg, nil) }

func selectNext(root string, cfg *config.Config, found map[string]*outside) (Plan, error) {
	def := flow.ForName(cfg.FlowName())
	var plan Plan
	err := lock.WithShared(root, func() error {
		if err := auditErr(root, cfg); err != nil {
			return err
		}
		tickets, _ := ticket.LoadAll(def, root) // load problems are audit errors
		plan = Next(def, cfg, tickets, found)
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
