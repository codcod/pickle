package cli

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/codcod/pickle/internal/audit"
	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/lock"
	"github.com/codcod/pickle/internal/run"
	"github.com/codcod/pickle/internal/ticket"
)

const runUsage = "usage: pickle run --dry-run"

// runRun implements `pickle run --dry-run` (T-155): the next unattended action,
// and why the other unattended tickets wait. It has the refusals the loop
// itself will have, so a project that passes it is set up correctly.
func runRun(args []string) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	dryRun := fs.Bool("dry-run", false, "show the next unattended action and why the other tickets wait")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, runUsage)
		return exitUsage
	}
	if !*dryRun {
		fmt.Fprintf(os.Stderr, "pickle run: only the preview exists so far, so nothing was started\n%s\n", runUsage)
		return exitUsage
	}

	cfg, code := loadConfig()
	if code != exitOK {
		return code
	}
	if cfg.Unattended == nil {
		return errf("run: %s has no [unattended] section — add one to use this command", config.FileName)
	}
	if l := cfg.ResolvedLayout(); l != config.LayoutInTree {
		return errf("run: layout %q is not supported (needs %q)", l, config.LayoutInTree)
	}
	def := flow.ForName(cfg.FlowName())

	var plan run.Plan
	err := lock.WithShared(cfg.Root(), func() error {
		if a := audit.Audit(cfg.Root(), cfg); len(a.Errors) > 0 {
			return fmt.Errorf("board audit reports %d error(s): %s", len(a.Errors), strings.Join(a.Errors, "; "))
		}
		tickets, _ := ticket.LoadAll(def, cfg.Root()) // load problems are audit errors
		plan = run.Next(def, cfg, tickets)
		return nil
	})
	if err != nil {
		return errf("run: %v", err)
	}
	printPlan(def, cfg, plan)
	return exitOK
}

func printPlan(def *flow.Definition, cfg *config.Config, p run.Plan) {
	label := func(t *ticket.Ticket) string {
		st, _ := def.ByDir(t.Dir)
		return fmt.Sprintf("%s (%s)", t.ID, st.Name)
	}

	if t := p.Ticket; t == nil {
		fmt.Println("next: nothing to do")
	} else {
		st, _ := def.ByDir(t.Dir)
		to := ""
		if p.Action == run.Return {
			to = " to READY"
		}
		fmt.Printf("next: %s %s%s — %s (%s)\n", p.Action, t.ID, to, t.Front["title"], st.Name)
		if p.Action == run.Return {
			fmt.Println("  a run treats a ticket left in development as a session that died; if one is still working on it, let it finish")
		}
	}
	if len(p.Held) > 0 {
		fmt.Println("held:")
		for _, t := range p.Held {
			fmt.Printf("  %s: %s\n", label(t), t.Hold())
		}
	}
	if len(p.Waiting) > 0 {
		fmt.Println("waiting:")
		for _, w := range p.Waiting {
			fmt.Printf("  %s: %s\n", label(w.Ticket), w.Reason)
		}
	}
	if len(p.Slots) > 0 {
		fmt.Println("slots:")
		for _, s := range p.Slots {
			var in []string
			for _, t := range s.Tickets {
				in = append(in, fmt.Sprintf("%s (%s)", t.ID, t.Process(def, cfg.ProcessName())))
			}
			fmt.Printf("  %s %d/%d: %s\n", s.State.Name, len(s.Tickets), s.Limit, strings.Join(in, ", "))
		}
	}
}
