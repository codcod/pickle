package move

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/codcod/pickle/internal/audit"
	"github.com/codcod/pickle/internal/board"
	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/install"
	"github.com/codcod/pickle/internal/testutil"
	"github.com/codcod/pickle/internal/ticket"
)

// newProject lays a fresh install into a temp dir and returns (root, cfg).
func newProject(t *testing.T) (string, *config.Config) {
	t.Helper()
	root := t.TempDir()
	payload := os.DirFS(testutil.RepoRoot())
	if _, err := install.Run(payload, root, "test", install.Options{
		ProjectName: "demo", ProjectPath: ".", Agents: install.Agents{},
	}); err != nil {
		t.Fatalf("install: %v", err)
	}
	cfg, err := config.Load(filepath.Join(root, config.FileName))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	return root, cfg
}

// readyGateBody is a minimal ## Implementation Plan body satisfying every
// Blocking Requirement in brine's readyGate (T-081: the plan section itself,
// plus its seven READY-gate ### stems) — injected by newTicketFull in place
// of Scaffold's own placeholder, so every existing test that walks a ticket
// past READY keeps working under the new gate without individually pasting a
// skeleton into each one. TestReadyGateRefusesIncompletePlan below
// deliberately does NOT go through newTicketFull, so it still exercises a raw
// Scaffold's empty placeholder — the exact shape of the defect this ticket
// closes.
const readyGateBody = `### 0. Feature branch (mandatory)

feat/T-NNN-demo

### Prerequisite gate (hard)

none

### Confirmed design decisions

d1

### Tasks

t1

### Acceptance test

just test

### Docs update

no user-facing surface

### Finish (mandatory)

summary + suggested commit message`

// newTicketFull writes a TO DO ticket directly (bypassing the CLI) with the given
// depends-on and spawned-by, then regenerates the board (the path ticket-new uses).
// Its Implementation Plan is pre-filled with readyGateBody so a caller can walk
// the ticket straight through READY without the gate table (T-081) refusing it.
//
// Lineage goes in typed, because ticket.Scaffold takes a spawnedBy parameter;
// only depends-on needs the string rewrite, since Scaffold hardcodes
// `depends-on: []`. (internal/audit's fixtures rewrite both — but they are raw
// string literals, not Scaffold output.)
func newTicketFull(t *testing.T, root string, cfg *config.Config, id, title string, deps, spawnedBy []string) {
	t.Helper()
	body := ticket.Scaffold(id, title, "demo", "medium", "medium", "M", spawnedBy, "")
	body = strings.Replace(body,
		"<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->",
		readyGateBody, 1)
	if len(deps) > 0 {
		body = strings.Replace(body, "depends-on: []", "depends-on: ["+strings.Join(deps, ", ")+"]", 1)
	}
	dst := filepath.Join(root, "tickets", "1-to-do", id+"-"+ticket.Slugify(title)+".md")
	if err := os.WriteFile(dst, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := board.Regenerate(flow.ForName(cfg.FlowName()), root, cfg); err != nil {
		t.Fatal(err)
	}
}

// newTicket writes a TO DO ticket with the given depends-on and no lineage.
func newTicket(t *testing.T, root string, cfg *config.Config, id, title string, deps ...string) {
	t.Helper()
	newTicketFull(t, root, cfg, id, title, deps, nil)
}

func assertClean(t *testing.T, root string, cfg *config.Config) {
	t.Helper()
	if a := audit.Audit(root, cfg); len(a.Errors) > 0 {
		t.Fatalf("audit errors: %v", a.Errors)
	}
}

func mustMove(t *testing.T, root string, cfg *config.Config, id, status, reason string) Result {
	t.Helper()
	res, err := Move(root, cfg, id, status, reason)
	if err != nil {
		t.Fatalf("Move(%s -> %s): %v", id, status, err)
	}
	return res
}

func TestForwardWalkStaysClean(t *testing.T) {
	root, cfg := newProject(t)
	newTicket(t, root, cfg, "T-001", "Alpha")
	assertClean(t, root, cfg)

	for _, step := range []struct{ status, reason string }{
		{"ready", ""},
		{"in-development", ""},
		{"in-review", ""},
		{"done", ""},
	} {
		mustMove(t, root, cfg, "T-001", step.status, step.reason)
		assertClean(t, root, cfg)
	}

	// File landed in 6-done and its History last status agrees.
	path := filepath.Join(root, "tickets", "6-done", "T-001-alpha.md")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("expected ticket in 6-done: %v", err)
	}
	if got := ticket.LastHistoryStatus(flow.ForName(cfg.FlowName()), string(b)); got != "DONE" {
		t.Errorf("last History status = %q, want DONE", got)
	}
	// DONE board row carries the publish-gated default.
	board, _ := os.ReadFile(filepath.Join(root, "tickets", "BOARD.md"))
	if !strings.Contains(string(board), "publish-gated") {
		t.Error("DONE row missing publish-gated default")
	}
}

func TestIllegalTransitionRejected(t *testing.T) {
	root, cfg := newProject(t)
	newTicket(t, root, cfg, "T-001", "Alpha")
	if _, err := Move(root, cfg, "T-001", "done", ""); err == nil {
		t.Fatal("expected illegal transition to-do -> done to be rejected")
	}
	if _, err := Move(root, cfg, "T-001", "to-do", ""); err == nil {
		t.Fatal("expected same-status move to be rejected")
	}
	assertClean(t, root, cfg)
}

func TestReasonRequired(t *testing.T) {
	root, cfg := newProject(t)
	newTicket(t, root, cfg, "T-001", "Alpha")
	if _, err := Move(root, cfg, "T-001", "dropped", ""); err == nil {
		t.Fatal("expected drop without --reason to be rejected")
	}
	mustMove(t, root, cfg, "T-001", "dropped", "superseded")
	assertClean(t, root, cfg)
	// Reason lands in the DROPPED row's reason cell, derived from the History
	// line the move wrote (D3) — not carried over from any previous board.
	board, _ := os.ReadFile(filepath.Join(root, "tickets", "BOARD.md"))
	if !strings.Contains(string(board), "| T-001 | Alpha | superseded |") {
		t.Errorf("DROPPED row missing derived reason:\n%s", board)
	}
}

func TestWIPGate(t *testing.T) {
	root, cfg := newProject(t)
	newTicket(t, root, cfg, "T-001", "Alpha")
	newTicket(t, root, cfg, "T-002", "Beta")
	mustMove(t, root, cfg, "T-001", "ready", "")
	mustMove(t, root, cfg, "T-001", "in-development", "")
	mustMove(t, root, cfg, "T-002", "ready", "")
	if _, err := Move(root, cfg, "T-002", "in-development", ""); err == nil {
		t.Fatal("expected WIP gate to reject a second in-development ticket")
	}
	assertClean(t, root, cfg)
}

func TestDependencyGate(t *testing.T) {
	root, cfg := newProject(t)
	newTicket(t, root, cfg, "T-001", "Dep")
	newTicket(t, root, cfg, "T-002", "Needs", "T-001")
	mustMove(t, root, cfg, "T-002", "ready", "")

	// T-001 not done -> pickup rejected.
	if _, err := Move(root, cfg, "T-002", "in-development", ""); err == nil {
		t.Fatal("expected dependency gate to reject pickup while T-001 is not done")
	}

	// Take T-001 to done, but without a merge line -> still rejected.
	mustMove(t, root, cfg, "T-001", "ready", "")
	mustMove(t, root, cfg, "T-001", "in-development", "")
	mustMove(t, root, cfg, "T-001", "in-review", "")
	mustMove(t, root, cfg, "T-001", "done", "")
	if _, err := Move(root, cfg, "T-002", "in-development", ""); err == nil {
		t.Fatal("expected pickup rejected while dependency lacks a MERGED line")
	}

	// Record the merge, then pickup succeeds.
	donePath := filepath.Join(root, "tickets", "6-done", "T-001-dep.md")
	b, _ := os.ReadFile(donePath)
	os.WriteFile(donePath, append(b, []byte("- 2026-07-23 — merged to main (abc1234)\n")...), 0o644)
	mustMove(t, root, cfg, "T-002", "in-development", "")
	assertClean(t, root, cfg)
}

// TestSpawnedByDoesNotGatePickup is the move-side twin of the audit's
// "in-dev spawned-by parent not done" case (internal/audit/audit_test.go):
// lineage never blocks a pickup, so a ticket whose spawned-by parent is still in
// 1-to-do/ picks up cleanly. The identical tree shape with depends-on instead is
// TestDependencyGate's first rejection above — same fixture, opposite verdict.
//
// Load-bearing check: adding t.SpawnedBy to Move's pickup gate loop must make
// this test fail. Before T-029 that mutation left the whole suite green, because
// only the audit half of the guarantee was guarded.
func TestSpawnedByDoesNotGatePickup(t *testing.T) {
	root, cfg := newProject(t)
	newTicket(t, root, cfg, "T-001", "Parent") // stays in 1-to-do: neither done nor merged
	newTicketFull(t, root, cfg, "T-002", "Child", nil, []string{"T-001"})
	mustMove(t, root, cfg, "T-002", "ready", "")
	mustMove(t, root, cfg, "T-002", "in-development", "") // must NOT be gated
	assertClean(t, root, cfg)
}

// TestMoveIsWriteNewThenRemoveOld pins D7 (T-014·4): the updated text lands at
// the NEW path before the old file goes away, so a ticket can never be left
// recording a transition that did not happen.
func TestMoveIsWriteNewThenRemoveOld(t *testing.T) {
	root, cfg := newProject(t)
	newTicket(t, root, cfg, "T-001", "Alpha")
	mustMove(t, root, cfg, "T-001", "ready", "")

	oldPath := filepath.Join(root, "tickets", "1-to-do", "T-001-alpha.md")
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Errorf("old path still exists after move: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(root, "tickets", "2-ready", "T-001-alpha.md"))
	if err != nil {
		t.Fatalf("new path missing: %v", err)
	}
	if !strings.Contains(string(b), "TO DO → READY") {
		t.Errorf("new path missing the History transition:\n%s", b)
	}
}

// TestMoveOldPathIsSourceStatusPath is the T-091 regression: a move's Result
// carries the removed file's own path, not just the new one, so a caller
// naming both paths from the Result can never stage the add without the
// delete — the pairing is the point.
func TestMoveOldPathIsSourceStatusPath(t *testing.T) {
	root, cfg := newProject(t)
	newTicket(t, root, cfg, "T-001", "Alpha")
	res := mustMove(t, root, cfg, "T-001", "ready", "")

	wantOld := filepath.Join("tickets", "1-to-do", "T-001-alpha.md")
	if res.OldPath != wantOld {
		t.Errorf("OldPath = %q, want %q", res.OldPath, wantOld)
	}
	if _, err := os.Stat(filepath.Join(root, res.OldPath)); !os.IsNotExist(err) {
		t.Errorf("OldPath %q still exists after move: %v", res.OldPath, err)
	}
}

// TestMoveRegeneratesWIPCounts is the T-014·1 regression: a move refreshes the
// whole board, so the (n/limit) counts can never go stale.
func TestMoveRegeneratesWIPCounts(t *testing.T) {
	root, cfg := newProject(t)
	newTicket(t, root, cfg, "T-001", "Alpha")
	mustMove(t, root, cfg, "T-001", "ready", "")
	mustMove(t, root, cfg, "T-001", "in-development", "")

	b, _ := os.ReadFile(filepath.Join(root, "tickets", "BOARD.md"))
	if !strings.Contains(string(b), "### demo (1/1)") {
		t.Errorf("IN DEVELOPMENT count not refreshed to (1/1):\n%s", b)
	}

	mustMove(t, root, cfg, "T-001", "in-review", "")
	b, _ = os.ReadFile(filepath.Join(root, "tickets", "BOARD.md"))
	s := string(b)
	dev := s[strings.Index(s, "## IN DEVELOPMENT"):strings.Index(s, "## IN REVIEW")]
	if !strings.Contains(dev, "### demo (0/1)") {
		t.Errorf("IN DEVELOPMENT count not back to (0/1) after moving on:\n%s", dev)
	}
	if !strings.Contains(s[strings.Index(s, "## IN REVIEW"):], "### demo (1/1)") {
		t.Errorf("IN REVIEW count not refreshed to (1/1):\n%s", s)
	}
}

func TestSanitizeReason(t *testing.T) {
	if got := sanitizeReason("a → b\nc"); got != "a -> b c" {
		t.Errorf("sanitizeReason = %q", got)
	}
}

// TestReadyGateRefusesIncompletePlan is the regression for T-081's whole
// reason to exist: measured on main at refinement, a ticket scaffolded by
// `pickle ticket new` — empty Implementation Plan — moved to READY cleanly,
// printing only the ## Outcome warning. It must now be refused, leaving the
// ticket exactly where it was.
func TestReadyGateRefusesIncompletePlan(t *testing.T) {
	root, cfg := newProject(t)
	// Deliberately not newTicketFull: a raw Scaffold is exactly what
	// `pickle ticket new` produces, with the placeholder plan intact.
	body := ticket.Scaffold("T-001", "Alpha", "demo", "medium", "medium", "M", nil, "")
	dst := filepath.Join(root, "tickets", "1-to-do", "T-001-alpha.md")
	if err := os.WriteFile(dst, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := board.Regenerate(flow.ForName(cfg.FlowName()), root, cfg); err != nil {
		t.Fatal(err)
	}

	if _, err := Move(root, cfg, "T-001", "ready", "plan complete"); err == nil {
		t.Fatal("expected move to READY to be refused: Implementation Plan is empty")
	}
	if _, err := os.Stat(dst); err != nil {
		t.Errorf("ticket no longer at its original path after a refused move: %v", err)
	}
	// 1-to-do only requires ## Outcome (Advisory) — a warning, never an error.
	assertClean(t, root, cfg)
}

// TestReadyGateAcceptsCompletePlan is the positive twin: the same shape of
// ticket, this time with the seven READY-gate headings filled in
// (newTicketFull's readyGateBody), moves cleanly.
func TestReadyGateAcceptsCompletePlan(t *testing.T) {
	root, cfg := newProject(t)
	newTicket(t, root, cfg, "T-001", "Alpha")
	mustMove(t, root, cfg, "T-001", "ready", "plan complete")
	assertClean(t, root, cfg)
}

// TestReworkRequiresReviewRecorded pins the one Requirement that is Blocking
// only on 5-rework: a rework's whole scope is its recorded findings (rules
// §5), so ## Review must be substantive before the ticket may sit there.
func TestReworkRequiresReviewRecorded(t *testing.T) {
	root, cfg := newProject(t)
	newTicket(t, root, cfg, "T-001", "Alpha")
	mustMove(t, root, cfg, "T-001", "ready", "plan complete")
	mustMove(t, root, cfg, "T-001", "in-development", "")
	mustMove(t, root, cfg, "T-001", "in-review", "")

	if _, err := Move(root, cfg, "T-001", "rework", "blocking finding"); err == nil {
		t.Fatal("expected rework to be refused: ## Review is still the placeholder")
	}

	path := filepath.Join(root, "tickets", "4-in-review", "T-001-alpha.md")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(b), "<!-- empty until IN REVIEW -->", "N1 | blocking | fixed the thing", 1)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}

	mustMove(t, root, cfg, "T-001", "rework", "blocking finding")
	assertClean(t, root, cfg)
}

// TestBackToToDoNeverRefused pins the documented escape hatch (rules §2,
// T-081 decision 6): 1-to-do requires only ## Outcome (Advisory), so a
// ticket may always retreat there regardless of how incomplete its plan is
// — including one whose plan the gate had just refused to let past READY.
func TestBackToToDoNeverRefused(t *testing.T) {
	root, cfg := newProject(t)
	newTicket(t, root, cfg, "T-001", "Alpha")
	mustMove(t, root, cfg, "T-001", "ready", "plan complete")
	mustMove(t, root, cfg, "T-001", "to-do", "gate no longer holds")
	assertClean(t, root, cfg)
}

// TestMoveDoesNotSurfaceUnfinalizedMergeWarningForOtherTicket is the T-133
// regression: T-092's DONE-but-unmerged warning is a whole-tree scan, so
// walking T-001 to DONE with no merge line used to reprint on every later
// move of an unrelated ticket. board audit, run explicitly, must still
// report it in full.
func TestMoveDoesNotSurfaceUnfinalizedMergeWarningForOtherTicket(t *testing.T) {
	root, cfg := newProject(t)
	newTicket(t, root, cfg, "T-001", "Alpha")
	mustMove(t, root, cfg, "T-001", "ready", "plan complete")
	mustMove(t, root, cfg, "T-001", "in-development", "")
	mustMove(t, root, cfg, "T-001", "in-review", "")
	mustMove(t, root, cfg, "T-001", "done", "") // no merge line recorded

	newTicket(t, root, cfg, "T-002", "Beta")
	res := mustMove(t, root, cfg, "T-002", "ready", "")
	for _, w := range res.Warnings {
		if strings.Contains(w, "DONE but has no 'MERGED'") {
			t.Errorf("unrelated move surfaced T-001's unfinalized-merge warning: %q", w)
		}
	}

	found := false
	for _, w := range audit.Audit(root, cfg).Warnings {
		if strings.Contains(w, "DONE but has no 'MERGED'") {
			found = true
		}
	}
	if !found {
		t.Error("board audit no longer reports the DONE-but-unmerged warning")
	}
}

// TestMoveDoesNotSurfaceUnfinalizedMergeWarningForSelf is the self-referential
// twin: decision 1 (T-133) drops the warning even for the ticket the move
// itself just landed in DONE, since it always lacks a merge line at that
// instant — the human hasn't merged it yet.
func TestMoveDoesNotSurfaceUnfinalizedMergeWarningForSelf(t *testing.T) {
	root, cfg := newProject(t)
	newTicket(t, root, cfg, "T-001", "Alpha")
	mustMove(t, root, cfg, "T-001", "ready", "plan complete")
	mustMove(t, root, cfg, "T-001", "in-development", "")
	mustMove(t, root, cfg, "T-001", "in-review", "")
	res := mustMove(t, root, cfg, "T-001", "done", "")

	for _, w := range res.Warnings {
		if strings.Contains(w, "DONE but has no 'MERGED'") {
			t.Errorf("move into DONE surfaced its own unfinalized-merge warning: %q", w)
		}
	}

	found := false
	for _, w := range audit.Audit(root, cfg).Warnings {
		if strings.Contains(w, "DONE but has no 'MERGED'") {
			found = true
		}
	}
	if !found {
		t.Error("board audit no longer reports the DONE-but-unmerged warning")
	}
}

// --- T-153: process at pickup, holds and answers ----------------------------

// ticketText returns ticket id's current path (relative to tickets/) and text.
func ticketText(t *testing.T, root, id string) (string, string) {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(root, "tickets", "*", id+"-*.md"))
	if err != nil || len(m) != 1 {
		t.Fatalf("expected one file for %s, got %v (%v)", id, m, err)
	}
	b, err := os.ReadFile(m[0])
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Base(filepath.Dir(m[0])), string(b)
}

// ticketIn returns a fresh project whose T-001 has been walked into dir.
func ticketIn(t *testing.T, dir string) (string, *config.Config) {
	t.Helper()
	root, cfg := newProject(t)
	newTicket(t, root, cfg, "T-001", "Alpha")
	walk := []struct{ dir, status, reason string }{
		{"2-ready", "ready", ""},
		{"3-in-development", "in-development", ""},
		{"4-in-review", "in-review", ""},
	}
	switch dir {
	case "1-to-do":
		return root, cfg
	case "7-dropped":
		mustMove(t, root, cfg, "T-001", "dropped", "no longer wanted")
		return root, cfg
	}
	for _, s := range walk {
		mustMove(t, root, cfg, "T-001", s.status, s.reason)
		if s.dir == dir {
			return root, cfg
		}
	}
	_, text := ticketText(t, root, "T-001")
	path := filepath.Join(root, "tickets", "4-in-review", "T-001-alpha.md")
	text = strings.Replace(text, "## History", "A finding.\n\n## History", 1)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	status := map[string]string{"5-rework": "rework", "6-done": "done"}[dir]
	mustMove(t, root, cfg, "T-001", status, "verdict")
	return root, cfg
}

func TestPickupWritesProcess(t *testing.T) {
	for _, c := range []struct{ dflt, field, want string }{
		{"", "", "process: regular\n"},
		{"regular", "", "process: regular\n"},
		{"unattended", "", "process: unattended\n"},
		{"unattended", "regular", "process: regular\n"},
		{"regular", "unattended", "process: unattended\n"},
	} {
		root, cfg := ticketIn(t, "2-ready")
		cfg.Process = c.dflt
		if c.field != "" {
			path := filepath.Join(root, "tickets", "2-ready", "T-001-alpha.md")
			_, text := ticketText(t, root, "T-001")
			text = strings.Replace(text, "impact:", "process: "+c.field+"\nimpact:", 1)
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := board.Regenerate(flow.Default(), root, cfg); err != nil {
			t.Fatal(err)
		}
		mustMove(t, root, cfg, "T-001", "in-development", "")
		_, text := ticketText(t, root, "T-001")
		if strings.Count(text, c.want) != 1 {
			t.Errorf("default %q field %q: want one %q line:\n%s", c.dflt, c.field, c.want, text)
		}
		assertClean(t, root, cfg)
	}
}

// A ticket started as regular stays regular when it returns to READY and the
// project default changes meanwhile (F5 of the T-153 review).
func TestPickedUpTicketKeepsProcess(t *testing.T) {
	root, cfg := ticketIn(t, "3-in-development")
	if _, err := Hold(root, cfg, "T-001", "Keep it?"); err != nil {
		t.Fatal(err)
	}
	cfg.Process = config.ProcessUnattended
	if err := board.Regenerate(flow.Default(), root, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := Answer(root, cfg, "T-001", "yes"); err != nil {
		t.Fatal(err)
	}
	mustMove(t, root, cfg, "T-001", "in-development", "")
	if _, text := ticketText(t, root, "T-001"); strings.Count(text, "process: regular\n") != 1 {
		t.Errorf("want one process: regular line:\n%s", text)
	}
	assertClean(t, root, cfg)
}

func TestHoldFromEveryState(t *testing.T) {
	for _, c := range []struct{ from, to string }{
		{"1-to-do", "1-to-do"},
		{"2-ready", "2-ready"},
		{"3-in-development", "2-ready"},
		{"4-in-review", "5-rework"},
		{"5-rework", "5-rework"},
		{"6-done", ""},
		{"7-dropped", ""},
	} {
		root, cfg := ticketIn(t, c.from)
		res, err := Hold(root, cfg, "T-001", "Keep issue #12 open?")
		if c.to == "" {
			if err == nil {
				t.Errorf("hold in %s succeeded", c.from)
			}
			continue
		}
		if err != nil {
			t.Fatalf("hold in %s: %v", c.from, err)
		}
		dir, text := ticketText(t, root, "T-001")
		if dir != c.to {
			t.Errorf("hold in %s left the ticket in %s, want %s", c.from, dir, c.to)
		}
		if moved := c.from != c.to; (res.OldPath != "") != moved {
			t.Errorf("hold in %s: OldPath = %q", c.from, res.OldPath)
		}
		if !strings.Contains(text, "hold: Keep issue #12 open?\n") || !strings.Contains(text, "held: Keep issue #12 open?") {
			t.Errorf("hold in %s not recorded:\n%s", c.from, text)
		}
		assertClean(t, root, cfg)

		if _, err := Hold(root, cfg, "T-001", "another?"); err == nil {
			t.Errorf("second hold in %s succeeded", c.from)
		}
		if _, err := Answer(root, cfg, "T-001", "yes"); err != nil {
			t.Fatalf("answer in %s: %v", c.to, err)
		}
		dir, text = ticketText(t, root, "T-001")
		if dir != c.to || strings.Contains(text, "\nhold:") ||
			!strings.Contains(text, `hold answered: "Keep issue #12 open?" — yes`) {
			t.Errorf("answer in %s: ticket in %s:\n%s", c.to, dir, text)
		}
		assertClean(t, root, cfg)
		if _, err := Answer(root, cfg, "T-001", "again"); err == nil {
			t.Errorf("answer on an unheld ticket in %s succeeded", c.to)
		}
	}
}

func TestHeldTicketMakesNoForwardMove(t *testing.T) {
	// 3-in-development and 4-in-review cannot hold a held ticket through Hold,
	// so their hold line is written by hand.
	for _, c := range []struct{ dir, status string }{
		{"1-to-do", "ready"},
		{"2-ready", "in-development"},
		{"3-in-development", "in-review"},
		{"4-in-review", "done"},
		{"5-rework", "in-review"},
	} {
		root, cfg := ticketIn(t, c.dir)
		path := filepath.Join(root, "tickets", c.dir, "T-001-alpha.md")
		_, text := ticketText(t, root, "T-001")
		text = strings.Replace(text, "impact:", "hold: which way?\nimpact:", 1)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := Move(root, cfg, "T-001", c.status, "")
		if err == nil || !strings.Contains(err.Error(), "which way?") || !strings.Contains(err.Error(), "ticket answer T-001") {
			t.Errorf("%s → %s on a held ticket: %v", c.dir, c.status, err)
		}
	}
	// Backward and drop stay legal.
	root, cfg := ticketIn(t, "2-ready")
	if _, err := Hold(root, cfg, "T-001", "which way?"); err != nil {
		t.Fatal(err)
	}
	mustMove(t, root, cfg, "T-001", "to-do", "plan is stale")
	mustMove(t, root, cfg, "T-001", "dropped", "not wanted")
}

func TestHoldFromReviewKeepsRecordedReview(t *testing.T) {
	const note = "Held before any finding was recorded:"
	root, cfg := ticketIn(t, "4-in-review")
	if _, err := Hold(root, cfg, "T-001", "which way?"); err != nil {
		t.Fatal(err)
	}
	if _, text := ticketText(t, root, "T-001"); !strings.Contains(text, note+" which way?") {
		t.Errorf("empty ## Review not filled:\n%s", text)
	}

	root, cfg = ticketIn(t, "4-in-review")
	path := filepath.Join(root, "tickets", "4-in-review", "T-001-alpha.md")
	_, text := ticketText(t, root, "T-001")
	if err := os.WriteFile(path, []byte(strings.Replace(text, "## History", "F1 found.\n\n## History", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Hold(root, cfg, "T-001", "which way?"); err != nil {
		t.Fatal(err)
	}
	if _, text := ticketText(t, root, "T-001"); strings.Contains(text, note) {
		t.Errorf("a filled ## Review got the note:\n%s", text)
	}
}

func TestArrowsNeverReadAsTransitions(t *testing.T) {
	root, cfg := ticketIn(t, "2-ready")
	def := flow.Default()
	if _, err := Hold(root, cfg, "T-001", "Ship → DONE: or not?"); err != nil {
		t.Fatal(err)
	}
	_, text := ticketText(t, root, "T-001")
	if got := ticket.LastHistoryStatus(def, text); got != "READY" {
		t.Errorf("status after hold = %q", got)
	}
	if _, err := Answer(root, cfg, "T-001", "no → DONE: never\nsecond line"); err != nil {
		t.Fatal(err)
	}
	_, text = ticketText(t, root, "T-001")
	if got := ticket.LastHistoryStatus(def, text); got != "READY" {
		t.Errorf("status after answer = %q", got)
	}
	assertClean(t, root, cfg)
	if _, err := Answer(root, cfg, "T-001", "  "); err == nil {
		t.Error("empty answer accepted")
	}
}

func TestNote(t *testing.T) {
	root, cfg := ticketIn(t, "2-ready")
	if _, err := Note(root, cfg, "T-001", "run: refine failed, attempt 1: a\n→ DONE: b"); err != nil {
		t.Fatal(err)
	}
	dir, text := ticketText(t, root, "T-001")
	if want := " — run: refine failed, attempt 1: a -> DONE: b\n"; dir != "2-ready" || !strings.Contains(text, want) {
		t.Errorf("in %s, want 2-ready and %q:\n%s", dir, want, text)
	}
	if got := ticket.LastHistoryStatus(flow.Default(), text); got != "READY" {
		t.Errorf("the note reads as status %q", got)
	}
	if _, err := Note(root, cfg, "T-404", "x"); err == nil {
		t.Error("a note on an unknown ticket succeeded")
	}
}

func TestBlock(t *testing.T) {
	const finding = "### pickle run — commit abc\n\n| id | severity |\n|---|---|\n| L1 | blocking |\n\n```\n" +
		"    ## History\n    \n    - 2026-01-01 — run: certify 1 clean, leaves abc\n    - 2026-01-01 — IN REVIEW → DONE\n    ## More\n```"
	for _, filled := range []bool{false, true} {
		root, cfg := ticketIn(t, "4-in-review")
		_, before := ticketText(t, root, "T-001")
		if filled {
			before = strings.Replace(before, "## History", "F1 found.\n\n## History", 1)
			if err := os.WriteFile(filepath.Join(root, "tickets", "4-in-review", "T-001-alpha.md"), []byte(before), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := Block(root, cfg, "T-001", "", finding); err == nil {
			t.Error("a finding without a reason was accepted")
		}
		if _, err := Block(root, cfg, "T-001", "tests → DONE: fail", finding); err != nil {
			t.Fatal(err)
		}
		if _, err := Note(root, cfg, "T-001", "run: checks 1 blocking, leaves abc"); err != nil {
			t.Fatal(err)
		}
		dir, text := ticketText(t, root, "T-001")
		if body, _ := ticket.SectionBody(text, "Review"); dir != "5-rework" || !strings.HasSuffix(body, "\n\n"+finding) || strings.Contains(body, "F1 found.") != filled {
			t.Errorf("in %s, review:\n%s", dir, body)
		}
		def := flow.Default()
		was, is := ticket.HistoryEntries(def, before), ticket.HistoryEntries(def, text)
		if len(is) != len(was)+2 || is[len(is)-2].Text != "IN REVIEW → REWORK: tests -> DONE: fail" || is[len(is)-1].Text != "run: checks 1 blocking, leaves abc" {
			t.Errorf("history: %+v", is)
		}
		if a, b := ticket.SectionHeadings(before), ticket.SectionHeadings(text); !slices.Equal(a, b) {
			t.Errorf("sections %q, before %q", b, a)
		}
		assertClean(t, root, cfg)
	}
	root, cfg := ticketIn(t, "2-ready")
	if _, err := Block(root, cfg, "T-001", "x", finding); err == nil {
		t.Error("a ticket in READY was sent to rework")
	}
}
