package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	appendConfig(t, root, "\n[unattended]\n")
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
	section := func(t *testing.T, root string) { appendConfig(t, root, "\n[unattended]\n") }
	for _, c := range []struct {
		name   string
		args   []string
		setup  func(t *testing.T, root string)
		code   int
		stderr string
	}{
		{"without --dry-run", []string{"run"}, section, exitUsage, "only the preview exists"},
		{"no section", []string{"run", "--dry-run"}, func(*testing.T, string) {}, exitError, "no [unattended] section"},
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
