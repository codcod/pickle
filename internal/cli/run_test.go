package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/run"
	"github.com/codcod/pickle/internal/ticket"
)

const runFixturePlan = "## Implementation Plan\n\n### Feature branch\n\nx\n\n### Prerequisite gate\n\nx\n\n" +
	"### Confirmed design decisions\n\nx\n\n### Tasks\n\nx\n\n### Acceptance test\n\nx\n\n### Docs update\n\nx\n\n### Finish\n\nx\n\n"

// writeRunTicket writes an audit-clean ticket straight into tickets/<dir>/.
// extra holds further frontmatter lines.
func writeRunTicket(t *testing.T, root, dir, status, id, title, dependsOn, extra string) {
	t.Helper()
	text := "---\nid: " + id + "\ntitle: " + title + "\nproject: demo\ndepends-on: " + dependsOn +
		"\nspawned-by: []\n" + extra + "impact: low\ncomplexity: low\ncost: S\n---\n\n# " + id + " — " + title +
		"\n\n## Outcome\n\nSomething observable changes.\n\n" + runFixturePlan +
		"## Review\n\n## History\n\n- 2026-12-26 — created (" + status + "). source: chat: test fixture\n"
	if err := os.WriteFile(filepath.Join(root, "tickets", dir, id+"-fixture.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

const sandboxed = "\n[unattended]\nsandbox = [\"env\"]\n"

func appendConfig(t *testing.T, root, text string) {
	t.Helper()
	path := filepath.Join(root, "pickle.toml")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, text...), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRunDryRunOutput(t *testing.T) {
	const unattended = "process: unattended\n"
	root := newProject(t)
	appendConfig(t, root, sandboxed)
	writeRunTicket(t, root, "2-ready", "READY", "T-012", "quiet mode", "[]", unattended)
	writeRunTicket(t, root, "4-in-review", "IN REVIEW", "T-013", "colours", "[]", "process: regular\n")
	writeRunTicket(t, root, "1-to-do", "TO DO", "T-014", "shout", "[]", unattended+"hold: Keep the --shout flag?\n")
	writeRunTicket(t, root, "1-to-do", "TO DO", "T-015", "whisper", "[T-012]", unattended)

	check := func(want string) {
		t.Helper()
		captureStdout(t, func() { Run(nil, "test", []string{"board", "sync"}) })
		var code int
		out := captureStdout(t, func() { code = Run(nil, "test", []string{"run", "--dry-run"}) })
		if code != exitOK || out != want {
			t.Errorf("exit %d, output:\n%s\nwant:\n%s", code, out, want)
		}
	}
	held := "held:\n  T-014 (TO DO): Keep the --shout flag?\n"
	check("next: nothing to do\n" + held + `waiting:
  T-012 (READY): WIP: child "demo" already at its IN REVIEW limit (1)
  T-015 (TO DO): dependency T-012 is in READY (must be DONE and merged)
slots:
  IN REVIEW 1/1: T-013 (regular)
`)

	if err := os.Remove(filepath.Join(root, "tickets/4-in-review/T-013-fixture.md")); err != nil {
		t.Fatal(err)
	}
	check("next: implement T-012 — quiet mode (READY)\n" + held +
		"waiting:\n  T-015 (TO DO): dependency T-012 is in READY (must be DONE and merged)\n")

	if err := os.Remove(filepath.Join(root, "tickets/2-ready/T-012-fixture.md")); err != nil {
		t.Fatal(err)
	}
	writeRunTicket(t, root, "3-in-development", "IN DEVELOPMENT", "T-012", "quiet mode", "[]", unattended)
	check(`next: return T-012 to READY — quiet mode (IN DEVELOPMENT)
  a run treats a ticket left in development as a session that died; if one is still working on it, let it finish
` + held + `waiting:
  T-015 (TO DO): dependency T-012 is in IN DEVELOPMENT (must be DONE and merged)
slots:
  IN DEVELOPMENT 1/1: T-012 (unattended)
`)
}

func TestRunRefusals(t *testing.T) {
	section := func(t *testing.T, root string) { appendConfig(t, root, sandboxed) }
	none := func(*testing.T, string) {}
	for _, c := range []struct {
		name   string
		args   []string
		setup  func(t *testing.T, root string)
		code   int
		stderr string
	}{
		{"no repository", []string{"run"}, section, exitError, "no origin"},
		{"no sandbox", []string{"run", "--dry-run"}, func(t *testing.T, root string) { appendConfig(t, root, "\n[unattended]\n") },
			exitError, "sets no sandbox"},
		{"preview with a limit", []string{"run", "--dry-run", "--timeout", "1h"}, section, exitUsage, "--dry-run takes no other flag"},
		{"preview with --take-over", []string{"run", "--take-over", "--dry-run"}, section, exitUsage, "--dry-run takes no other flag"},
		{"check with the preview", []string{"run", "--check", "--dry-run"}, section, exitUsage, "--check takes no other flag"},
		{"check with a budget", []string{"run", "--budget", "1", "--check", "--timeout", "1h"}, section, exitUsage, "--check takes no other flag"},
		{"negative ticket limit", []string{"run", "--max-tickets", "-1"}, none, exitUsage, "not negative"},
		{"negative budget", []string{"run", "--budget", "-0.5"}, none, exitUsage, "not negative"},
		{"budget that is no number", []string{"run", "--budget", "NaN"}, none, exitUsage, "not negative"},
		{"negative timeout", []string{"run", "--timeout", "-1s"}, none, exitUsage, "not negative"},
		{"stray argument", []string{"run", "T-001"}, none, exitUsage, "usage: pickle run"},
		{"no section", []string{"run", "--dry-run"}, none, exitError,
			`no [unattended] section — add one, or run pickle upgrade and ask your agent to "switch this project to unattended"`},
		{"umbrella layout", []string{"run", "--dry-run"}, func(t *testing.T, root string) {
			section(t, root)
			path := filepath.Join(root, "pickle.toml")
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			text := strings.Replace(string(b), `layout = "in-tree"`, `layout = "umbrella"`, 1)
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}, exitError, `layout "umbrella" is not supported`},
		{"nested child", []string{"run", "--dry-run"}, func(t *testing.T, root string) {
			section(t, root)
			if err := os.MkdirAll(filepath.Join(root, "services/api"), 0o755); err != nil {
				t.Fatal(err)
			}
			appendConfig(t, root, "\n[[project]]\nname = \"api\"\npath = \"services/api\"\n")
		}, exitError, `a child at another path than "." is not supported`},
		{"audit error", []string{"run", "--dry-run"}, func(t *testing.T, root string) {
			section(t, root)
			writeRunTicket(t, root, "1-to-do", "TO DO", "T-001", "one", "[T-404]", "")
		}, exitError, "depends-on T-404 does not exist"},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.setup(t, newProject(t))
			var code int
			var stdout string
			stderr := captureStderr(t, func() {
				stdout = captureStdout(t, func() { code = Run(nil, "test", c.args) })
			})
			if code != c.code || stdout != "" || !strings.Contains(stderr, c.stderr) {
				t.Errorf("exit %d (want %d), stdout %q, stderr %q (want %q)", code, c.code, stdout, stderr, c.stderr)
			}
		})
	}
}

// The checks themselves are tested in internal/run; this is the way there.
func TestRunCheck(t *testing.T) {
	newProject(t) // without an origin
	var code int
	out := captureStdout(t, func() { code = Run(nil, "test", []string{"run", "--check", "--timeout", "1m"}) })
	if code != exitError || !strings.Contains(out, "error: pickle.toml has no [unattended] section") ||
		!strings.Contains(out, "error: this checkout has no origin") {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
}

// T-155 review, F2 and F4: the preview prints no control characters, is not
// stopped by an audit warning, and writes nothing.
func TestRunDryRunOnlyReads(t *testing.T) {
	root := newProject(t)
	appendConfig(t, root, sandboxed)
	writeRunTicket(t, root, "4-in-review", "IN REVIEW", "T-001", "x", "[]", "process: unattended\n")
	writeRunTicket(t, root, "1-to-do", "TO DO", "T-002", "x", "[]", "process: unattended\nhold: Keep\x1b[31m it?\n")
	writeRunTicket(t, root, "6-done", "DONE", "T-003", "x", "[]", "") // no merge line: a warning
	path := filepath.Join(root, "tickets/4-in-review/T-001-fixture.md")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, "- 2026-12-26 — run: review 1 clean, leaves 1a2b3c4d5e6f\n"+
		"- 2026-12-26 — run: certify 1 clean, leaves 1a2b3c4d5e6f\n- 2026-12-26 — run: certified 1a2b3c4d5e6f as https://x/pull/\x1b1, no checks\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	captureStdout(t, func() { Run(nil, "test", []string{"board", "sync"}) })
	if out := captureStdout(t, func() { Run(nil, "test", []string{"board", "audit"}) }); !strings.Contains(out, "1 warning(s)") {
		t.Fatalf("the fixture has no warning:\n%s", out)
	}

	before := treeState(t, root)
	var code int
	out := captureStdout(t, func() { code = Run(nil, "test", []string{"run", "--dry-run"}) })
	want := `merge:
  T-001 (IN REVIEW): certified at 1a2b3c4 — https://x/pull/1 (no checks)
next: nothing to do
held:
  T-002 (TO DO): Keep[31m it?
slots:
  IN REVIEW 1/1: T-001 (unattended)
`
	if code != exitOK || out != want {
		t.Errorf("exit %d, output:\n%s\nwant:\n%s", code, out, want)
	}
	if after := treeState(t, root); after != before {
		t.Errorf("the preview changed files:\n%s\nbefore:\n%s", after, before)
	}
}

// treeState lists every file below root with its size and modification time.
func treeState(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		fmt.Fprintln(&b, path, fi.Size(), fi.ModTime())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// What a run prints beyond the preview: the commands for the user's own push.
func TestPrintPlanUnpushed(t *testing.T) {
	cfg := &config.Config{}
	tk := &ticket.Ticket{ID: "T-001", Dir: "4-in-review"}
	out := captureStdout(t, func() {
		printPlan(cfg, run.Plan{Unpushed: []*ticket.Ticket{tk}}, map[string][]string{"T-001": {"git fetch x", "git push origin b"}})
	})
	want := `push:
  T-001 (IN REVIEW): changes .github/, so read that change and push it yourself, then run this again
    git fetch x
    git push origin b
next: nothing to do
`
	if out != want {
		t.Errorf("output:\n%s\nwant:\n%s", out, want)
	}
}
