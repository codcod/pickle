// Package cli implements pickle's command surface: the top-level dispatcher and
// one handler per command. Every command in the dispatch table is implemented
// (see README.md); the dispatch table, usage text, exit codes, and command
// grouping are stable.
package cli

import (
	"fmt"
	"io/fs"
	"os"

	"github.com/codcod/pickle/internal/run"
)

// Payload is the embedded skill payload (the resources/ tree), injected by main.
// install and upgrade both read from it to (re-)write the on-disk skill copy;
// doctor and uninstall only compare on-disk files against it.
var Payload fs.FS

// Version is the build version, injected by main.
var Version = "dev"

// Exit codes.
const (
	exitOK    = 0 // success
	exitError = 1 // runtime error (bad config, I/O, rejected operation)
	exitUsage = 2 // bad invocation / unknown command
)

// errf prints a pickle error to stderr and returns the error exit code.
func errf(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "pickle: "+format+"\n", a...)
	return exitError
}

// Run dispatches args (os.Args[1:]) to a command and returns a process exit code.
func Run(payload fs.FS, version string, args []string) int {
	Payload = payload
	if version != "" {
		Version = version
	}

	if len(args) == 0 {
		usage(os.Stderr)
		return exitUsage
	}

	switch args[0] {
	case "install":
		return runInstall(args[1:])
	case "upgrade":
		return runUpgrade(args[1:])
	case "doctor":
		return runDoctor(args[1:])
	case "uninstall":
		return runUninstall(args[1:])
	case "hooks":
		return runHooks(args[1:])
	case "project":
		return runProject(args[1:])
	case "flow":
		return runFlow(args[1:])
	case "ticket":
		return runTicket(args[1:])
	case "board":
		return runBoard(args[1:])
	case "run":
		return runRun(args[1:])
	case "supervise": // what `pickle run` starts in its sandbox; not for people, so not in usage
		if len(args) < 3 {
			return exitUsage
		}
		return run.Supervise(args[1], args[2:])
	case "changelog":
		return runChangelog(args[1:])
	case "retro":
		return runRetro(args[1:])
	case "serve":
		return runServe(args[1:])
	case "scaffold":
		return runScaffold(args[1:])
	case "completion":
		return runCompletion(args[1:])
	case "version", "--version", "-v":
		return runVersion(args[1:])
	case "help", "--help", "-h":
		usage(os.Stdout)
		return exitOK
	default:
		// Terse, deliberately (T-068): a hooks-aware shim degrades on an unknown
		// verb from an *older* pickle first on PATH (T-057 decision 3), and that
		// binary dumping its full usage() text ahead of the shim's one real
		// notice buries the message that matters under noise on every commit.
		// The no-argument path above keeps the full usage — this is only for a
		// command that was typed and not recognised.
		fmt.Fprintf(os.Stderr, "pickle: unknown command %q — run `pickle help`\n", args[0])
		return exitUsage
	}
}

func usage(w *os.File) {
	fmt.Fprint(w, `pickle — install and operate a ticket-based feature flow in any project.

Usage:
  pickle <command> [arguments]

Setup commands:
  install                 Scaffold tickets/, install the skill, inject the AGENTS.md
                          marker block (and CLAUDE.md's @AGENTS.md import for claude),
                          write pickle.toml, and register the first child-project.
                          -i, --interactive  ask for the settings, then run the command
                          --in-tree          board inside the child registered at "."
                          --path <dir>       first child for the umbrella layout
                          --project <name>   the child's name (default: root dir name)
                          --agent <list>     agents to wire up (default claude)
                          --hooks            also install the guard hooks
                          --ticket-prefix <P> the child's ticket id prefix (default T)
                          pickle install --help lists every flag.
  project add <name> <path>   Register another connected child-project.
  project list                List registered child-projects.
  project remove <name>       Unregister a child-project (refused if it has live tickets).
  flow show                   Print the configured flow name.
  flow list                   List available flow names (exactly one, today).
  upgrade                 Refresh the installed skill payload + marker block to this
                          binary's version (stamps payload_version in pickle.toml;
                          never touches tickets).
  doctor                  Verify install integrity (skill, symlinks, markers, child paths).
  uninstall [--dry-run] [--purge]
                          Remove skill/symlinks/markers; leave tickets/ and pickle.toml
                          intact. --dry-run (-n) lists what would go, changing nothing.
                          --purge also removes pickle.toml and the untouched tickets/
                          scaffold, and refuses if any work is found.
  hooks install [--force]     Install the pre-commit and pre-push guards that refuse
                              ticket bookkeeping staged (or pushed) on a feature branch.
                              Once per clone.
  hooks uninstall [--dry-run] Remove pickle's hooks (a foreign hook is left alone).
  hooks status                Report each hook's state and resolved path.
  hooks run pre-commit        Run the pre-commit guard (the installed shim's entry point).
  hooks run pre-push          Run the pre-push guard (the installed shim's entry point).
                              Both exit 1 only for a violation.

Flow commands:
  ticket new "<title>" --project <name> [--impact .. --complexity .. --cost ..]
                       [--spawned-by "T-NNN[,T-MMM]"] [--family T-NNN]
                          Allocate the next T-NNN, scaffold the ticket, regenerate the board.
                          --spawned-by records lineage (never gates pickup).
                          --family groups the ticket under an umbrella id for board
                          ordering (single id, same child; never gates pickup).
  ticket move T-NNN <status> --reason "<why>"
                          Move a ticket (file + History + board regeneration) atomically.
  ticket set T-NNN (--impact V|--complexity V|--cost V|--family T-NNN|--process regular|unattended|--title "<title>")
                          Rewrite exactly one field (or, for --title, the frontmatter title
                          and the H1 together); refuses unless nothing else in the file
                          would change. Exactly one flag is required per call.
                          --process unattended is refused once a ticket is picked up.
  ticket hold T-NNN "<question>"
                          Hold a ticket on an open question. It leaves its WIP slot and
                          cannot move forward until answered.
  ticket answer T-NNN "<text>"
                          Clear the hold and record question and answer in History.
  board audit             Check the ticket invariants + board freshness (exit non-zero on any error).
  board sync              Regenerate BOARD.md from ticket frontmatter + locations.
  board state --json      Print the whole ticket tree as one versioned JSON document
                          (schema, children/WIP, tickets incl. parsed History and
                          review findings, audit health). Read-only. --json is
                          mandatory; omitting it prints usage and exits 2.
  board decisions [--project <name>] [--status <dir>] [--grep <regex>] [--json]
                          Query every ticket's confirmed design decisions, in citable
                          "<ID> decision <N>" form. Read-only. --json is optional here
                          (default output is a short table, not a document dump).
  board metrics [--project <name>] [--as-of YYYY-MM-DD] [--json]
                          Report backlog dwell, lead time and open-ticket age, mined from
                          each ticket's History, aggregated per child-project as
                          n/min/p50/p90/max. Read-only. --json is optional here (default
                          output is two short tables, not a document dump).
  run [--max-tickets N] [--budget USD] [--timeout DURATION] [--take-over]
                          Work through the unattended tickets in agent sessions, up to an
                          open pull request whose commit passed the project's commands, a
                          second review and CI. Merging is yours, and so is pushing a
                          branch that changes .github/. Needs gh, signed in with write
                          access, an [unattended] section with a sandbox in pickle.toml
                          and the in-tree layout with no child besides the one at ".".
                          --budget is per session; --timeout (default 2h) also limits
                          each command and the wait for CI; --take-over replaces the
                          lock of a loop that died.
  run --dry-run           Show the next unattended action and why the other unattended
                          tickets wait. Read-only; starts no session.
  run --check [--timeout DURATION]
                          Report everything that still keeps "pickle run" from working:
                          the files in this checkout, GitHub, the remote, the sandbox, the
                          project's commands in the sandbox, and what is not pushed yet.
                          Starts no session and pushes nothing; exits 1 on an error.
  changelog check [--since <ref>] [--until <ref>] [--changelog <path>] [--section <name>] [--show-excluded]
                          Report tickets that shipped in <since>..<until> (defaults: the
                          last git tag before <until>, and HEAD) but aren't named
                          in the changelog's named section (default "Unreleased").
                          Excluded board: bookkeeping commits summarize to one line unless
                          --show-excluded. Read-only and advisory — always exits 0.
  retro [--since YYYY-MM-DD] [--sessions DIR]... ["question"]
                          Print a retrospective prompt for an agent: where this project's
                          sessions and reports are, and the method. Computes nothing and
                          writes nothing; run it as claude "$(pickle retro)".

Other scaffolding (unrelated to brine):
  scaffold release [--project-name <name>] [--force] [--dry-run]
                          Write a Keep a Changelog CHANGELOG.md and a headings-only
                          RELEASING.md. Prescribes no release tooling — no workflow, no
                          justfile recipes, no language detection, and no command named in
                          either file. Entirely separate from pickle install.

Visualize:
  serve [--addr host:port]
                          Serve a read-only web view of the board, each ticket, and a
                          merged History timeline. --addr (-a) sets the listen address
                          (default 127.0.0.1:8745). Writes nothing.

Other:
  completion bash|zsh|fish
                          Print a shell completion script (see the user manual).
  version                 Print the pickle version.
  help                    Show this help.
`)
}
