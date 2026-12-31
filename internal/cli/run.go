package cli

import (
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/run"
	"github.com/codcod/pickle/internal/ticket"
)

const runUsage = "usage: pickle run [--max-tickets N] [--budget USD] [--timeout DURATION] [--take-over]\n       pickle run --dry-run\n       pickle run --check [--timeout DURATION]"

const defaultRunTimeout = 2 * time.Hour

// runRun implements `pickle run`: the loop (T-157), with --dry-run the next
// unattended action and why the other unattended tickets wait (T-155), and with
// --check what still keeps the loop from working (T-170). The preview shares only
// the loop's refusals about the configuration and the board.
func runRun(args []string) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	dryRun := fs.Bool("dry-run", false, "show the next unattended action and why the other tickets wait")
	check := fs.Bool("check", false, "report everything that still keeps the loop from working, and start no session")
	maxTickets := fs.Int("max-tickets", 0, "stop after working on `N` tickets (0: no limit)")
	budget := fs.Float64("budget", 0, "stop a session once it has cost this many `USD` (0: no limit)")
	timeout := fs.Duration("timeout", defaultRunTimeout, "stop a session, a project command or the wait for CI after this `DURATION` (0: no limit)")
	takeOver := fs.Bool("take-over", false, "take the lock over from a loop that is not running any more")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	given := 0
	fs.Visit(func(f *flag.Flag) {
		if !*check || f.Name != "timeout" {
			given++
		}
	})
	switch {
	case fs.NArg() != 0:
		fmt.Fprintln(os.Stderr, runUsage)
		return exitUsage
	case *check && given > 1:
		fmt.Fprintf(os.Stderr, "pickle run: --check takes no other flag than --timeout\n%s\n", runUsage)
		return exitUsage
	case *dryRun && given > 1:
		fmt.Fprintf(os.Stderr, "pickle run: --dry-run takes no other flag\n%s\n", runUsage)
		return exitUsage
	case *maxTickets < 0 || *timeout < 0 || !(*budget >= 0) || math.IsInf(*budget, 0): // !(>=) also catches NaN
		fmt.Fprintf(os.Stderr, "pickle run: a limit must be a number that is not negative\n%s\n", runUsage)
		return exitUsage
	}

	if *dryRun {
		cfg, code := loadConfig()
		if code != exitOK {
			return code
		}
		if err := run.Supported(cfg); err != nil {
			return errf("run: %v", err)
		}
		plan, err := run.Select(cfg.Root(), cfg)
		if err != nil {
			return errf("run: %v", err)
		}
		printPlan(cfg, plan, nil)
		return exitOK
	}

	// The checkout only says which repository is meant. The configuration comes
	// from the base branch on the remote.
	root, code := projectRoot()
	if code != exitOK {
		return code
	}
	ctx, stop := signal.NotifyContext(context.Background(), run.StopSignals()...)
	defer stop()
	o := run.Options{
		Root: root, Version: Version, MaxTickets: *maxTickets, Budget: *budget, Timeout: *timeout,
		TakeOver: *takeOver, Out: os.Stdout, Err: os.Stderr,
	}
	if *check {
		ok, err := run.CheckSetup(ctx, o)
		if err != nil {
			return errf("run: %v", err)
		}
		if !ok {
			return exitError
		}
		return exitOK
	}
	report, err := run.Run(ctx, o)
	if err != nil {
		return errf("run: %v", err)
	}
	printPlan(report.Cfg, report.Plan, report.Push)
	return exitOK
}

// printPlan prints p. push holds, per ticket whose push is the user's, the
// commands for it; it is nil for the preview, which looks at the tickets only.
func printPlan(cfg *config.Config, p run.Plan, push map[string][]string) {
	def := flow.ForName(cfg.FlowName())
	label := func(t *ticket.Ticket) string {
		st, _ := def.ByDir(t.Dir)
		return fmt.Sprintf("%s (%s)", t.ID, st.Name)
	}

	if len(p.Certified) > 0 {
		fmt.Println("merge:")
		for _, c := range p.Certified {
			none := ""
			if c.NoChecks {
				none = " (no checks)"
			}
			fmt.Printf("  %s: certified at %.7s — %s%s\n", label(c.Ticket), run.OneLine(c.SHA), run.OneLine(c.URL), none)
		}
	}
	if len(p.Unpushed) > 0 {
		fmt.Println("push:")
		for _, t := range p.Unpushed {
			fmt.Printf("  %s: changes .github/, so read that change and push it yourself, then run this again\n", label(t))
			for _, cmd := range push[t.ID] {
				fmt.Printf("    %s\n", cmd)
			}
		}
	}
	if t := p.Ticket; t == nil {
		fmt.Println("next: nothing to do")
	} else if p.Action == run.Hold {
		fmt.Printf("next: hold %s — %s\n", t.ID, run.OneLine(p.Question))
	} else {
		st, _ := def.ByDir(t.Dir)
		to := ""
		if p.Action == run.Return {
			to = " to READY"
		}
		fmt.Printf("next: %s %s%s — %s (%s)\n", p.Action, t.ID, to, run.OneLine(t.Front["title"]), st.Name)
		if p.Action == run.Return {
			fmt.Println("  a run treats a ticket left in development as a session that died; if one is still working on it, let it finish")
		}
	}
	if len(p.Held) > 0 {
		fmt.Println("held:")
		for _, t := range p.Held {
			fmt.Printf("  %s: %s\n", label(t), run.OneLine(t.Hold()))
		}
	}
	if len(p.Waiting) > 0 {
		fmt.Println("waiting:")
		for _, w := range p.Waiting {
			fmt.Printf("  %s: %s\n", label(w.Ticket), run.OneLine(w.Reason))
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
