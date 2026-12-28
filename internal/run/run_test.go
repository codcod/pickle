package run

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/ticket"
)

// tk builds ticket T-<num> from "key=value" fields; it is unattended unless a
// field says otherwise.
func tk(num int, dir string, fields ...string) *ticket.Ticket {
	t := &ticket.Ticket{
		ID: "T-00" + strconv.Itoa(num), Num: num, Dir: dir,
		Front: map[string]string{"project": "demo", "process": "unattended", "impact": "medium", "cost": "M"},
	}
	for _, f := range fields {
		k, v, _ := strings.Cut(f, "=")
		switch k {
		case "dep":
			t.DependsOn = append(t.DependsOn, v)
		case "text":
			t.Text = v
		default:
			t.Front[k] = v
		}
	}
	return t
}

func TestNext(t *testing.T) {
	const (
		todo, ready, dev  = "1-to-do", "2-ready", "3-in-development"
		review, rework    = "4-in-review", "5-rework"
		done, dropped     = "6-done", "7-dropped"
		merged            = "text=## History\n\n- 2026-01-01 — merged to main (abc1234)\n"
		reviewFull        = `WIP: child "demo" already at its IN REVIEW limit (1)`
		devFull           = `WIP: child "demo" already at its IN DEVELOPMENT limit (1)`
		regular, heldOnIt = "process=regular", "hold=Keep it?"
		inReview          = "IN REVIEW 1: T-001"
		clean             = "run: review 1 clean, leaves abc"
		sure              = "run: certify 1 clean, leaves abc"
		cert              = "run: certified abc as https://x/pull/1"
	)
	lines := func(l ...string) string { return "text=" + history(l...) }
	tip := branch{"feat/T-001-x", "abc"}
	at := func(o outside) map[string]*outside { return map[string]*outside{"T-001": &o} }
	type ts = []*ticket.Ticket
	for _, c := range []struct {
		name    string
		tickets ts
		wip     int  // both limits; 0 means 1
		rick    bool // the child sets rick = true
		dflt    string
		next    string
		held    string
		waiting string
		slots   string

		question, certified, unpushed string
		found                         map[string]*outside
	}{
		{name: "empty board"},
		{name: "review", tickets: ts{tk(1, review)}, next: "validate T-001", slots: "IN REVIEW 1: T-001"},
		{name: "rework", tickets: ts{tk(1, rework)}, next: "rework T-001"},
		{name: "in development", tickets: ts{tk(1, dev)}, next: "return T-001", slots: "IN DEVELOPMENT 1: T-001"},
		{name: "ready", tickets: ts{tk(1, ready)}, next: "implement T-001"},
		{name: "to do", tickets: ts{tk(1, todo)}, next: "refine T-001"},

		{name: "review beats rework", tickets: ts{tk(1, rework), tk(2, review)}, next: "validate T-002",
			waiting: "T-001: " + reviewFull, slots: "IN REVIEW 1: T-002"},
		{name: "rework beats in development", tickets: ts{tk(1, dev), tk(2, rework)}, next: "rework T-002",
			slots: "IN DEVELOPMENT 1: T-001"},
		{name: "in development beats ready", tickets: ts{tk(1, ready), tk(2, dev)}, next: "return T-002",
			waiting: "T-001: " + devFull, slots: "IN DEVELOPMENT 1: T-002"},
		{name: "ready beats to do", tickets: ts{tk(1, todo, "impact=high"), tk(2, ready)}, next: "implement T-002"},
		{name: "board order inside a row", tickets: ts{tk(1, ready), tk(2, ready, "impact=high")}, next: "implement T-002"},

		{name: "regular skipped", tickets: ts{tk(1, ready, regular, "impact=high"), tk(2, ready)}, next: "implement T-002"},
		{name: "project default applies before pickup", tickets: ts{tk(1, ready, "process=")}, dflt: "unattended", next: "implement T-001"},
		{name: "project default does not reach a started ticket", tickets: ts{tk(1, rework, "process=")}, dflt: "unattended"},
		{name: "held skipped", tickets: ts{tk(1, ready, heldOnIt, "impact=high"), tk(2, ready)}, next: "implement T-002", held: "T-001"},
		{name: "held and dropped is in no list", tickets: ts{tk(1, dropped, heldOnIt), tk(2, done, heldOnIt)}},
		{name: "rick", tickets: ts{tk(1, ready), tk(2, todo, heldOnIt)}, rick: true, held: "T-002",
			waiting: `T-001: child "demo" has rick = true, which unattended brine does not support`},

		{name: "unmet dependency", tickets: ts{tk(1, ready), tk(2, todo, "dep=T-001", "impact=high")}, next: "implement T-001",
			waiting: "T-002: dependency T-001 is in READY (must be DONE and merged)"},
		{name: "unmerged dependency", tickets: ts{tk(1, done), tk(2, ready, "dep=T-001")},
			waiting: "T-002: dependency T-001 is DONE but not recorded as merged to its child's base"},
		{name: "merged dependency", tickets: ts{tk(1, done, merged), tk(2, ready, "dep=T-001")}, next: "implement T-002"},

		{name: "regular ticket fills the review slot", tickets: ts{tk(1, ready), tk(2, review, regular), tk(3, rework), tk(4, todo)},
			waiting: "T-003: " + reviewFull + "; T-001: " + reviewFull + "; T-004: " + reviewFull, slots: "IN REVIEW 1: T-002"},
		{name: "clean review", tickets: ts{tk(1, review, lines(clean)), tk(2, ready)}, wip: 2, next: "certify T-001"},
		{name: "clean certifying review", tickets: ts{tk(1, review, lines(clean, sure))}, next: "publish T-001", slots: inReview},
		{name: "certificate", tickets: ts{tk(1, review, lines(clean, sure, cert)), tk(2, ready)}, wip: 2,
			next: "implement T-002", certified: "T-001 abc https://x/pull/1 false"},
		{name: "certificate without checks", tickets: ts{tk(1, review, lines(clean, sure, cert+", no checks"))},
			certified: "T-001 abc https://x/pull/1 true", slots: inReview},
		{name: "the base was merged in", tickets: ts{tk(1, review, lines(clean, sure, cert, "run: update 1 done, leaves abc"))}, next: "certify T-001", slots: inReview},

		{name: "outside: merged beats a question", tickets: ts{tk(1, review, lines(clean, sure, cert))}, next: "finish T-001", slots: inReview,
			found: at(outside{merged: &pull{}, question: "Why?"})},
		{name: "outside: question beats a certificate", tickets: ts{tk(1, review, lines(clean, sure, cert))}, next: "hold T-001", question: "Why?", slots: inReview,
			found: at(outside{question: "Why?", branch: tip})},
		{name: "outside: certified", tickets: ts{tk(1, review, lines(clean, sure, cert))}, certified: "T-001 abc https://x/pull/1 false", slots: inReview,
			found: at(outside{branch: tip, yours: true, ci: "slow"})},
		{name: "outside: yours to push", tickets: ts{tk(1, review, lines(clean, sure))}, unpushed: "T-001", slots: inReview,
			found: at(outside{branch: tip, yours: true, ci: "slow"})},
		{name: "outside: CI unfinished", tickets: ts{tk(1, review, lines(clean, sure))}, waiting: "T-001: slow", slots: inReview,
			found: at(outside{branch: tip, ci: "slow"})},
		{name: "outside: verified", tickets: ts{tk(1, review, lines(clean, sure))}, next: "publish T-001", slots: inReview, found: at(outside{branch: tip})},
		{name: "outside: reviewed, yours", tickets: ts{tk(1, review, lines(clean))}, next: "certify T-001", slots: inReview, found: at(outside{branch: tip, yours: true})},
		{name: "outside: verified, base moved", tickets: ts{tk(1, review, lines(clean, sure))}, next: "certify T-001", slots: inReview,
			found: at(outside{branch: tip, behind: true, yours: true})},
		{name: "outside: certified, base moved", tickets: ts{tk(1, review, lines(clean, sure, cert))}, next: "certify T-001", slots: inReview,
			found: at(outside{branch: tip, behind: true})},
		{name: "outside: branch moved", tickets: ts{tk(1, review, lines(clean, sure, cert))}, next: "validate T-001", slots: inReview,
			found: at(outside{branch: branch{"b", "def"}, behind: true})},
		{name: "outside: no branch", tickets: ts{tk(1, review, lines(clean))}, next: "validate T-001", slots: inReview, found: at(outside{})},
		{name: "outside: the order beats the board's", tickets: ts{tk(1, review, "impact=high"), tk(2, review, lines(clean)), tk(3, review, lines(clean, sure)), tk(4, review, lines(clean))}, wip: 5,
			next: "finish T-004", found: map[string]*outside{"T-002": {branch: tip}, "T-003": {branch: tip}, "T-004": {merged: &pull{}}}},
		{name: "publish beats certify beats validate", tickets: ts{tk(1, review, "impact=high"), tk(2, review, lines(clean), "impact=medium"), tk(3, review, lines(clean, sure), "impact=low")}, wip: 5,
			next: "publish T-003"},
		{name: "certify beats validate", tickets: ts{tk(1, review, "impact=high"), tk(2, review, lines(clean))}, wip: 5, next: "certify T-002"},
		{name: "review after rework", tickets: ts{tk(1, review, "text="+history("run: review 1 clean, leaves abc", "run: rework 1 done, leaves def"))},
			next: "validate T-001", slots: "IN REVIEW 1: T-001"},
		{name: "clean review before an answered hold", tickets: ts{tk(1, review, "text="+history("run: review 1 clean, leaves abc", `hold answered: "q" — redo`))},
			next: "validate T-001", slots: "IN REVIEW 1: T-001"},
		{name: "a hold needs no slot", tickets: ts{tk(1, ready, "text="+history(repeat(2, "run: implement failed, attempt 1: boom")...)), tk(2, dev, regular)},
			next: "hold T-001", question: "2 implement attempts failed, the last one: boom. Try again?", slots: "IN DEVELOPMENT 1: T-002"},
		{name: "a hold needs its dependencies", tickets: ts{tk(1, done), tk(2, ready, "dep=T-001", "text="+history(repeat(2, "run: implement failed, attempt 1: boom")...))},
			waiting: "T-002: dependency T-001 is DONE but not recorded as merged to its child's base"},
		{name: "a slot below its limit is free", tickets: ts{tk(1, ready), tk(2, review, regular), tk(3, dev, regular)}, wip: 2,
			next: "implement T-001"},
	} {
		t.Run(c.name, func(t *testing.T) {
			wip := max(c.wip, 1)
			cfg := &config.Config{Process: c.dflt, Projects: []config.Project{
				{Name: "demo", Path: ".", WIPInDevelopment: wip, WIPInReview: wip, Rick: c.rick},
			}}
			p := Next(flow.Default(), cfg, c.tickets, c.found)

			next := ""
			if p.Ticket != nil {
				next = p.Action + " " + p.Ticket.ID
			}
			var waiting, slots, certified []string
			for _, v := range p.Certified {
				certified = append(certified, fmt.Sprint(v.Ticket.ID, " ", v.SHA, " ", v.URL, " ", v.NoChecks))
			}
			for _, w := range p.Waiting {
				waiting = append(waiting, w.Ticket.ID+": "+w.Reason)
			}
			for _, s := range p.Slots {
				slots = append(slots, s.State.Name+" "+strconv.Itoa(s.Limit)+": "+ids(s.Tickets))
			}
			for _, g := range []struct{ what, got, want string }{
				{"next", next, c.next},
				{"question", p.Question, c.question},
				{"certified", strings.Join(certified, "; "), c.certified},
				{"unpushed", ids(p.Unpushed), c.unpushed},
				{"held", ids(p.Held), c.held},
				{"waiting", strings.Join(waiting, "; "), c.waiting},
				{"slots", strings.Join(slots, "; "), c.slots},
			} {
				if g.got != g.want {
					t.Errorf("%s = %q, want %q", g.what, g.got, g.want)
				}
			}
		})
	}
}

func ids(tickets []*ticket.Ticket) string {
	var s []string
	for _, t := range tickets {
		s = append(s, t.ID)
	}
	return strings.Join(s, ",")
}
