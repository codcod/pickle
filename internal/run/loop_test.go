package run

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/codcod/pickle/internal/board"
	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/lock"
	"github.com/codcod/pickle/internal/ticket"
)

// TestMain lets the stand-in for pickle run the real Supervise.
func TestMain(m *testing.M) {
	if os.Getenv("SUPERVISE") != "" {
		_ = os.Unsetenv("SUPERVISE")
		os.Exit(Supervise(os.Args[2], os.Args[3:]))
	}
	if os.Getenv("FAKE_GH") != "" {
		os.Exit(fakeGitHub(os.Args[1:]))
	}
	ciInterval, noChecksAfter = 20*time.Millisecond, 200*time.Millisecond
	os.Exit(m.Run())
}

// fakeClaude stands in for Claude Code. What a session does is the shell text
// in session.sh next to the origin of the case that runs it.
const fakeClaude = `#!/bin/sh
set -eu
[ "$1" = --version ] && exit 0
origin=$(git -C "$(git remote get-url origin)" remote get-url origin)
set -- $2; verb=$1; id=${3%,}
file() { ls tickets/*/"$id"-*.md; }
note() { echo "- 2026-01-01 — $1" >> "$(file)"; }
to() { f=$(file); mkdir -p "tickets/$1"; mv "$f" "tickets/$1/"; note "X → $2: fixture"; }
save() { git add -A; git commit -qm "board: $id"; }
code() { git switch -qc "feat/$id-x" origin/main; echo x >> code; git add code; git commit -qm "feat: x ($id)"; git switch -q main; }
implement() { code; to 4-in-review "IN REVIEW"; }
end() { echo "{\"subtype\":\"success\",\"structured_output\":{\"outcome\":\"$1\",\"summary\":\"$verb\"}}"; }
# elsewhere runs its argument in another clone of the origin and pushes main.
elsewhere() { d=$(mktemp -d); git clone -q "$origin" "$d/c"; (cd "$d/c"; eval "$1"; git add -A; git commit -qm other; git push -q origin main); rm -rf "$d"; }
. "$(dirname "$origin")/session.sh"
`

func ticketText(id, status, extra, notes string) string {
	return "---\nid: " + id + "\ntitle: x\nproject: demo\ndepends-on: []\nspawned-by: []\n" + extra +
		"impact: low\ncomplexity: low\ncost: S\n---\n\n# " + id + " — x\n\n## Outcome\n\nx\n\n## Implementation Plan\n\n" +
		"### Feature branch\n\nx\n\n### Prerequisite gate\n\nx\n\n### Confirmed design decisions\n\nx\n\n### Tasks\n\nx\n\n" +
		"### Acceptance test\n\nx\n\n### Docs update\n\nx\n\n### Finish\n\nx\n\n## Review\n\nx\n\n## History\n\n- 2026-01-01 — created (" + status + "). source: x\n" + notes
}

// project is one repository with its origin; every case has its own.
type project struct {
	t        *testing.T
	dir      string // holds origin.git, checkout and session.sh
	out, err bytes.Buffer
}

func (p *project) git(args ...string) string {
	p.t.Helper()
	out, err := git(filepath.Join(p.dir, "origin.git"), args...)
	if err != nil {
		p.t.Fatal(err)
	}
	return out
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

// newProject puts files (path below tickets/ → text) on the origin's main.
func newProject(t *testing.T, session string, files map[string]string) *project {
	t.Helper()
	p := &project{t: t, dir: t.TempDir()}
	checkout := filepath.Join(p.dir, "checkout")
	write(t, filepath.Join(p.dir, "session.sh"), session)
	write(t, filepath.Join(checkout, "pickle.toml"), "layout = \"in-tree\"\n\n[unattended]\nsandbox = [\"env\"]\n\n[[project]]\nname = \"demo\"\npath = \".\"\n")
	write(t, filepath.Join(checkout, ".claude/skills/brine/SKILL.md"), "x\n")
	write(t, filepath.Join(checkout, ".claude/skills/brine/resources/unattended.md"), "x\n")
	for _, st := range flow.Default().States() {
		write(t, filepath.Join(checkout, "tickets", st.Dir, ".gitkeep"), "")
	}
	for path, text := range files {
		write(t, filepath.Join(checkout, "tickets", path), text)
	}
	cfg, err := config.Load(filepath.Join(checkout, "pickle.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := board.Regenerate(flow.Default(), checkout, cfg); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "--quiet", "--bare", "--initial-branch=main", filepath.Join(p.dir, "origin.git")},
		{"init", "--quiet", "--initial-branch=main"},
		{"add", "--all"},
		{"commit", "--quiet", "-m", "setup"},
		{"remote", "add", "origin", filepath.Join(p.dir, "origin.git")},
		{"push", "--quiet", "origin", "main"},
	} {
		if _, err := git(checkout, args...); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func (p *project) run(change func(*Options)) (*Report, error) {
	o := Options{Root: filepath.Join(p.dir, "checkout"), Version: "test", Timeout: time.Minute, Out: &p.out, Err: &p.err}
	if change != nil {
		change(&o)
	}
	return Run(context.Background(), o)
}

// tickets is the board on the origin's main, by id.
func (p *project) tickets() map[string]*ticket.Ticket {
	p.t.Helper()
	dir := filepath.Join(p.t.TempDir(), "c")
	if _, err := git(p.dir, "clone", "--quiet", filepath.Join(p.dir, "origin.git"), dir); err != nil {
		p.t.Fatal(err)
	}
	all, issues := ticket.LoadAll(flow.Default(), dir)
	if len(issues) > 0 {
		p.t.Fatal(issues)
	}
	byID := map[string]*ticket.Ticket{}
	for _, t := range all {
		byID[t.ID] = t
	}
	return byID
}

func (p *project) clones() (trusted, work string) {
	l, err := open(Options{Root: filepath.Join(p.dir, "checkout")})
	if err != nil {
		p.t.Fatal(err)
	}
	return l.trusted, l.work
}

func (p *project) wantIn(what, text string, wants ...string) {
	p.t.Helper()
	for _, w := range wants {
		if !strings.Contains(text, w) {
			p.t.Errorf("%s lacks %q:\n%s\nstdout:\n%s\nstderr:\n%s", what, w, text, p.out.String(), p.err.String())
		}
	}
}

// unlocked checks that the run left nothing of its own on the origin.
func (p *project) unlocked() {
	p.t.Helper()
	if refs := p.git("for-each-ref", "--format=%(refname)", "refs/pickle"); refs != "" {
		p.t.Errorf("refs on the origin: %s", refs)
	}
}

const unattended = "process: unattended\n"

func readyTicket() map[string]string {
	return map[string]string{"2-ready/T-001-x.md": ticketText("T-001", "READY", unattended, "")}
}

// isolate puts the stand-ins on PATH and keeps the user's git config out. It
// returns their directory.
func isolate(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for claude is a shell script")
	}
	bin, home := t.TempDir(), t.TempDir()
	write(t, filepath.Join(bin, "claude"), fakeClaude)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(bin, "pickle"), "#!/bin/sh\n[ \"$1\" = supervise ] || { echo pickle test; exit; }\nSUPERVISE=1 exec '"+self+"' \"$@\"\n")
	write(t, filepath.Join(bin, "gh"), "#!/bin/sh\nFAKE_GH=1 exec '"+self+"' \"$@\"\n") // never the real one
	write(t, filepath.Join(home, ".gitconfig"), "[user]\nname = t\nemail = t@localhost\n[init]\ndefaultBranch = main\n")
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return bin
}

// byHand clones the origin, runs the shell text script there as somebody who
// works on the ticket without the loop, and pushes main.
func (p *project) byHand(script string) string {
	p.t.Helper()
	dir := filepath.Join(p.t.TempDir(), "hand")
	cmd := exec.Command("sh", "-euc", `git clone -q "$0" "$1"; cd "$1"
to() { f=$(ls tickets/*/T-001-*.md); mkdir -p "tickets/$1"; mv "$f" "tickets/$1/"; echo "- 2026-01-01 — X → $2: by hand" >> "tickets/$1/T-001-x.md"; }
`+script, filepath.Join(p.dir, "origin.git"), dir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		p.t.Fatalf("%v: %s", err, out)
	}
	cfg, err := config.Load(filepath.Join(dir, "pickle.toml"))
	if err != nil {
		p.t.Fatal(err)
	}
	if err := board.Regenerate(flow.Default(), dir, cfg); err != nil {
		p.t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "--all"}, {"commit", "--quiet", "-m", "by hand"}, {"push", "--quiet", "origin", "main"}} {
		if _, err := git(dir, args...); err != nil {
			p.t.Fatal(err)
		}
	}
	return strings.TrimSpace(string(out))
}

const cleanRun = `case $verb in implement) implement; save; end done ;; *) end clean ;; esac`

// reviewedOnce is a project whose T-001 was implemented and reviewed but not yet
// certified, and the reviewed commit.
func reviewedOnce(t *testing.T) (p *project, sha string) {
	p = newProject(t, `case $verb in implement) implement; save; end done ;; validate) end clean ;; esac`, readyTicket())
	if _, err := p.run(nil); err == nil { // the certifying review prints no JSON
		t.Fatal("want an error")
	}
	write(t, filepath.Join(p.dir, "session.sh"), cleanRun)
	return p, p.tip()
}

func (p *project) tip() string {
	p.t.Helper()
	trusted, _ := p.clones()
	sha, err := git(trusted, "rev-parse", "refs/heads/feat/T-001-x")
	if err != nil {
		p.t.Fatal(err)
	}
	return sha
}

func TestRun(t *testing.T) {
	isolate(t)
	cases := map[string]func(t *testing.T){
		"to a certified pull request": func(t *testing.T) {
			p := newProject(t, `case $verb in implement) implement; save; end done ;; *) end clean ;; esac`, readyTicket())
			report, err := p.run(nil)
			if err != nil {
				t.Fatal(err)
			}
			tk := p.tickets()["T-001"]
			trusted, work := p.clones()
			sha, err := git(trusted, "rev-parse", "refs/heads/feat/T-001-x")
			if err != nil {
				t.Fatal(err)
			}
			p.wantIn("the ticket", tk.Text, "run: implement 1 done, leaves "+sha, "run: review 1 clean, leaves "+sha,
				"run: certify 1 clean, leaves "+sha, "run: certified "+sha+" as https://github.com/o/demo/pull/1\n")
			p.wantIn("the directory", tk.Dir, "4-in-review")
			if c := report.Plan.Certified; len(c) != 1 || c[0].SHA != sha || c[0].URL != p.pull(1).URL || c[0].NoChecks {
				t.Errorf("certified: %+v", c)
			}
			if pr := p.pull(1); pr.Head != sha || pr.Title != "feat: x (T-001)" || pr.Body != "x\n\nTicket: `tickets/4-in-review/T-001-x.md`\n" {
				t.Errorf("pull request: %+v", pr)
			}
			p.wantIn("stderr", p.err.String(), "lets a session push to", "lets a session write to the loop's trusted clone")
			p.unlocked()

			// A session must not be able to reach trusted's object files.
			_ = filepath.WalkDir(filepath.Join(work, ".git/objects"), func(path string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				rel, _ := filepath.Rel(work, path)
				a, _ := os.Stat(path)
				if b, err := os.Stat(filepath.Join(trusted, rel)); err == nil && os.SameFile(a, b) {
					t.Errorf("%s is one file in both clones", rel)
				}
				return nil
			})
		},
		"plan sent back before a branch exists": func(t *testing.T) {
			p := newProject(t, `case $verb in implement) to 1-to-do "TO DO"; save; end sent-back ;; *) note "looked"; exit 1 ;; esac`, readyTicket())
			_, err := p.run(nil)
			if err == nil { // the refine that follows prints no JSON
				t.Fatal("want an error")
			}
			p.wantIn("the ticket", p.tickets()["T-001"].Text, "run: implement 1 sent back")
			p.unlocked()
		},
		"main moves during a session": func(t *testing.T) {
			p := newProject(t, `case $verb in implement) implement; save; elsewhere 'echo x > tickets/NOTES.md'; end done ;; *) end clean ;; esac`, readyTicket())
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			p.git("show", "main:tickets/NOTES.md")
			p.wantIn("the ticket", p.tickets()["T-001"].Text, "run: implement 1 done", "run: review 1 clean")
		},
		"main moves between fetch and push": func(t *testing.T) {
			p := newProject(t, `end done`, map[string]string{"3-in-development/T-001-x.md": ticketText("T-001", "IN DEVELOPMENT", unattended, "")})
			// The first push of main finds that somebody was faster.
			write(t, filepath.Join(p.dir, "origin.git/hooks/pre-receive"), `#!/bin/sh
grep -q refs/heads/main && [ ! -e moved ] || exit 0
touch moved
unset GIT_QUARANTINE_PATH GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES
git update-ref refs/heads/main "$(git commit-tree -m faster -p main 'main^{tree}')"
exit 1
`)
			_, _ = p.run(func(o *Options) { o.MaxTickets = 1 })
			tk := p.tickets()["T-001"]
			p.wantIn("the log", p.git("log", "--format=%s", "main"), "faster", "board: T-001 record return")
			if n := strings.Count(tk.Text, "→ READY"); n != 1 {
				t.Errorf("returned %d times:\n%s", n, tk.Text)
			}
		},
		"the remote refuses the push": func(t *testing.T) {
			p := newProject(t, `end done`, map[string]string{"3-in-development/T-001-x.md": ticketText("T-001", "IN DEVELOPMENT", unattended, "")})
			write(t, filepath.Join(p.dir, "origin.git/hooks/pre-receive"), "#!/bin/sh\n! grep -q refs/heads/main\n")
			if _, err := p.run(nil); err == nil || !strings.Contains(err.Error(), "git push") {
				t.Errorf("err = %v", err)
			}
			p.unlocked()
		},
		"the user takes the ticket over": func(t *testing.T) {
			p := newProject(t, `implement; save; elsewhere "sed -i.bak 's/unattended/regular/; s/[*][*]regular[*][*] · //' tickets/2-ready/T-001-x.md tickets/BOARD.md; rm tickets/*.bak tickets/*/*.bak"; end done`, readyTicket())
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			tk := p.tickets()["T-001"]
			if tk.Dir != "2-ready" || strings.Contains(tk.Text, "run:") {
				t.Errorf("the ticket was changed: %s\n%s", tk.Dir, tk.Text)
			}
			p.wantIn("stdout", p.out.String(), "the board changed meanwhile", "its branch: git fetch ")
		},
		"a session fails on a ticket that was taken over": func(t *testing.T) {
			p := newProject(t, `elsewhere "sed -i.bak 's/unattended/regular/; s/[*][*]regular[*][*] · //' tickets/2-ready/T-001-x.md tickets/BOARD.md; rm tickets/*.bak tickets/*/*.bak"; end stopped`, readyTicket())
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			if tk := p.tickets()["T-001"]; strings.Contains(tk.Text, "run:") {
				t.Errorf("an attempt was counted:\n%s", tk.Text)
			}
		},
		"a filed ticket is held": func(t *testing.T) {
			p := newProject(t, `case $verb in implement) sed s/T-001/T-002/ "$(file)" > new; mkdir -p tickets/1-to-do; mv new tickets/1-to-do/T-002-y.md
sed -i.bak 's/(READY)/(TO DO)/; s/^# T-001/# T-002/' tickets/1-to-do/T-002-y.md; rm tickets/1-to-do/*.bak
implement; save; end done ;; *) end clean ;; esac`, readyTicket())
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			if q := p.tickets()["T-002"].Hold(); q != "Filed by the implement session of T-001. Work on it?" {
				t.Errorf("hold = %q\n%s", q, p.out.String())
			}
		},
		"foreign lock": func(t *testing.T) {
			p := newProject(t, `implement; save; end done`, nil)
			lockID := p.git("commit-tree", "-m", "other", p.git("mktree"))
			p.git("update-ref", lockRef, lockID)
			if _, err := p.run(nil); err == nil || !strings.Contains(err.Error(), "--take-over") || !strings.Contains(err.Error(), "last renewed 20") {
				t.Errorf("err = %v", err)
			}
			if got := p.git("rev-parse", lockRef); got != lockID {
				t.Error("the foreign lock was changed")
			}
			if _, err := p.run(func(o *Options) { o.TakeOver = true }); err != nil {
				t.Error(err)
			}
			p.unlocked()
		},
		"own lock after a crash": func(t *testing.T) {
			p := newProject(t, ``, nil)
			l, err := open(Options{Root: filepath.Join(p.dir, "checkout")})
			if err != nil {
				t.Fatal(err)
			}
			if err := l.lockRemote(); err != nil {
				t.Fatal(err)
			}
			if _, err := l.newLock(p.git("rev-parse", lockRef)); err != nil { // died before its push
				t.Fatal(err)
			}
			if _, err := p.run(nil); err != nil {
				t.Error(err)
			}
			p.unlocked()
		},
		"a skill that is too old": func(t *testing.T) {
			p := newProject(t, `end done`, readyTicket())
			p.byHand(`rm .claude/skills/brine/resources/unattended.md`)
			if _, err := p.run(nil); err == nil || !strings.Contains(err.Error(), "unattended.md is missing") ||
				!strings.Contains(err.Error(), "run pickle upgrade and push it") {
				t.Errorf("err = %v", err)
			}
			p.unlocked()
		},
		"second loop on the machine": func(t *testing.T) {
			p := newProject(t, ``, nil)
			trusted, _ := p.clones()
			release, err := lock.TryFile(filepath.Join(trusted, ".git", "pickle-run.lock"))
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			if _, err := p.run(func(o *Options) { o.TakeOver = true }); err == nil || !strings.Contains(err.Error(), "another pickle run") {
				t.Errorf("err = %v", err)
			}
		},
		"lock lost during a session": func(t *testing.T) {
			p := newProject(t, `implement; save; git -C "$origin" update-ref refs/pickle/loop "$(git -C "$origin" commit-tree -m thief 'main^{tree}')"; end done`, readyTicket())
			before := p.git("rev-parse", "main")
			if _, err := p.run(nil); !errors.Is(err, errLockLost) {
				t.Errorf("err = %v", err)
			}
			if p.git("rev-parse", "main") != before {
				t.Error("main was pushed without the lock")
			}
			if p.git("log", "-1", "--format=%s", lockRef) != "thief" {
				t.Error("the other loop's lock was removed")
			}
		},
		"a timeout keeps the branch": func(t *testing.T) {
			p := newProject(t, `case $verb in
implement) if git rev-parse -q --verify refs/heads/feat/T-001-x >/dev/null; then to 4-in-review "IN REVIEW"; save; end done
	else code; note cut-off; save; exec sleep 100; fi ;;
*) end clean ;; esac`, readyTicket())
			if _, err := p.run(func(o *Options) { o.Timeout = 5 * time.Second }); err != nil {
				t.Fatal(err)
			}
			tk := p.tickets()["T-001"]
			p.wantIn("the ticket", tk.Text, "run: implement failed, attempt 1: timed out after 5s", "run: implement 1 done, leaves ")
			if strings.Contains(tk.Text, "cut-off") {
				t.Error("bookkeeping of the broken-off session was published")
			}
		},
		"the service fails": func(t *testing.T) {
			p := newProject(t, `implement; save; echo '{"subtype":"success","is_error":true,"terminal_reason":"api_error","result":"401 bad token"}'; exit 1`, readyTicket())
			before := p.git("rev-parse", "main")
			if _, err := p.run(nil); err == nil || !strings.Contains(err.Error(), "401 bad token") {
				t.Errorf("err = %v", err)
			}
			if p.git("rev-parse", "main") != before {
				t.Error("something was recorded")
			}
			p.unlocked()
		},
		"no branch to rework": func(t *testing.T) {
			p := newProject(t, `end done`, map[string]string{"5-rework/T-001-x.md": ticketText("T-001", "REWORK", unattended, "")})
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			p.wantIn("the hold", p.tickets()["T-001"].Hold(), "has a branch feat/T-001-* to rework")
		},
		"a branch changed by hand is reviewed as pushed": func(t *testing.T) {
			p, old := reviewedOnce(t)
			trusted, _ := p.clones()
			fixed := p.byHand(`git fetch -q "` + trusted + `" feat/T-001-x:feat/T-001-x; git switch -q feat/T-001-x
echo fixed >> code; git commit -qam fix; git push -q origin feat/T-001-x; git rev-parse HEAD; git switch -q main
to 5-rework REWORK; to 4-in-review "IN REVIEW"`)
			// The first run breaks off, which must not make the commits look old.
			write(t, filepath.Join(p.dir, "session.sh"), `exit 1`)
			if _, err := p.run(nil); err == nil {
				t.Fatal("want an error")
			}
			write(t, filepath.Join(p.dir, "session.sh"), cleanRun)
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			if fixed == old || p.tip() != fixed {
				t.Errorf("tip %s, want %s", p.tip(), fixed)
			}
			p.wantIn("the ticket", p.tickets()["T-001"].Text, "clean, leaves "+fixed)

			// Handed back again, but the push was forgotten.
			p.byHand(`to 5-rework REWORK; to 4-in-review "IN REVIEW"`)
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			p.wantIn("the hold", p.tickets()["T-001"].Hold(), "by hand, but origin has no new commits on feat/T-001-*")
		},
		"handed back without a push after publishing": func(t *testing.T) {
			p, _ := reviewedOnce(t)
			trusted, _ := p.clones()
			p.byHand(`git fetch -q "` + trusted + `" feat/T-001-x:feat/T-001-x; git push -q origin feat/T-001-x
to 5-rework REWORK; to 4-in-review "IN REVIEW"`)
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			p.wantIn("the hold", p.tickets()["T-001"].Hold(), "by hand, but origin has no new commits on feat/T-001-*")
		},
		"another machine did the last rework": func(t *testing.T) {
			p, published := reviewedOnce(t)
			trusted, _ := p.clones()
			p.byHand(`git fetch -q "` + trusted + `" feat/T-001-x:feat/T-001-x; git push -q origin feat/T-001-x; to 5-rework REWORK`)
			const rework = `git switch -q feat/T-001-x; echo y >> code; git commit -qam y; git switch -q main; to 4-in-review "IN REVIEW"; save; end done`
			write(t, filepath.Join(p.dir, "session.sh"), `case $verb in rework) `+rework+` ;; *) exit 1 ;; esac`)
			if _, err := p.run(nil); err == nil {
				t.Fatal("want an error")
			}
			reworked := p.tip()
			if err := os.RemoveAll(filepath.Dir(trusted)); err != nil { // the next machine
				t.Fatal(err)
			}
			write(t, filepath.Join(p.dir, "session.sh"), `case $verb in rework) `+rework+` ;; *) end clean ;; esac`)
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			tk := p.tickets()["T-001"]
			p.wantIn("the hold", tk.Hold(), "The last recorded commit, "+reworked[:7]+", is not in the clone")

			// That machine is gone, so the answer is to go on without the commit.
			p.byHand(`f=$(ls tickets/*/T-001-*.md); sed -i.bak /^hold:/d "$f"; rm "$f.bak"; echo '- 2026-01-01 — hold answered: "` + tk.Hold() + `" — yes' >> "$f"`)
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			p.wantIn("the ticket", p.tickets()["T-001"].Text, "clean, leaves "+p.tip())
			trusted, _ = p.clones()
			if parent, _ := git(trusted, "rev-parse", p.tip()+"^"); parent != published {
				t.Errorf("continued from %s, want %s", parent, published)
			}
		},
		"the last commit is lost and no branch is left": func(t *testing.T) {
			p, _ := reviewedOnce(t)
			trusted, _ := p.clones()
			if err := os.RemoveAll(filepath.Dir(trusted)); err != nil {
				t.Fatal(err)
			}
			p.byHand(`to 5-rework REWORK`)
			answer := func(script string) {
				t.Helper()
				if _, err := p.run(nil); err != nil {
					t.Fatal(err)
				}
				hold := p.tickets()["T-001"].Hold()
				p.wantIn("the hold", hold, "or a new one if it is lost")
				if strings.Contains(hold, "without") {
					t.Errorf("offers to continue without a branch: %s", hold)
				}
				p.byHand(script + `
f=$(ls tickets/*/T-001-*.md); sed -i.bak /^hold:/d "$f"; rm "$f.bak"; echo '- 2026-01-01 — hold answered: "` + hold + `" — yes' >> "$f"`)
			}
			answer("")
			answer(`git switch -qc feat/T-001-new; echo new > code; git add code; git commit -qm new; git push -q origin feat/T-001-new; git switch -q main`)
			write(t, filepath.Join(p.dir, "session.sh"), `case $verb in rework) to 4-in-review "IN REVIEW"; save; end done ;; *) end clean ;; esac`)
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			p.wantIn("the ticket", p.tickets()["T-001"].Text, "clean, leaves "+p.git("rev-parse", "feat/T-001-new"))
		},
		"the last commit is lost before an implementation": func(t *testing.T) {
			gone := strings.Repeat("a", 40)
			p := newProject(t, cleanRun, map[string]string{"2-ready/T-001-x.md": ticketText("T-001", "READY", unattended, "- 2026-01-01 — run: implement 1 done, leaves "+gone+"\n")})
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			hold := p.tickets()["T-001"].Hold()
			p.wantIn("the hold", hold, "An answer without a push continues")
			p.byHand(`f=$(ls tickets/*/T-001-*.md); sed -i.bak /^hold:/d "$f"; rm "$f.bak"; echo '- 2026-01-01 — hold answered: "` + hold + `" — yes' >> "$f"`)
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			p.wantIn("the ticket", p.tickets()["T-001"].Text, "clean, leaves "+p.tip())
		},
		"a dropped result does not make pushed commits old": func(t *testing.T) {
			p, _ := reviewedOnce(t)
			trusted, _ := p.clones()
			fixed := p.byHand(`git fetch -q "` + trusted + `" feat/T-001-x:feat/T-001-x; git switch -q feat/T-001-x
echo fixed >> code; git commit -qam fix; git push -q origin feat/T-001-x; git rev-parse HEAD; git switch -q main
to 5-rework REWORK; to 4-in-review "IN REVIEW"`)
			write(t, filepath.Join(p.dir, "session.sh"), `once="$(dirname "$origin")/once"
[ -e "$once" ] || { touch "$once"; elsewhere 'echo "- 2026-01-01 — a remark" >> tickets/4-in-review/T-001-x.md'; }; end clean`)
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			p.wantIn("stdout", p.out.String(), "dropped T-001")
			p.wantIn("the ticket", p.tickets()["T-001"].Text, "clean, leaves "+fixed)
		},
		"a refinement marks no commit as known": func(t *testing.T) {
			p := newProject(t, `case $verb in refine) to 2-ready READY; save; end done ;; validate|certify) end clean ;; *) exit 1 ;; esac`, map[string]string{
				"4-in-review/T-001-x.md": ticketText("T-001", "IN REVIEW", unattended, ""),
				"1-to-do/T-002-x.md":     ticketText("T-002", "TO DO", unattended, "")})
			p.byHand(`git switch -qc feat/T-001-x; echo x > code; git add code; git commit -qm x; git push -q origin feat/T-001-x; git switch -q main; echo > note`)
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			p.byHand(`to 6-done DONE`)
			if _, err := p.run(nil); err == nil {
				t.Fatal("want an error")
			}
			p.wantIn("the ticket", p.tickets()["T-002"].Text, "run: refine 1 done")
			trusted, _ := p.clones()
			if refs, _ := git(trusted, "for-each-ref", "--format=%(refname)", takenRef); refs != takenRef+"T-001" {
				t.Errorf("marked %q", refs)
			}
		},
		"both sides changed the branch": func(t *testing.T) {
			p, _ := reviewedOnce(t)
			p.byHand(`git switch -qc feat/T-001-x; echo other > code; git add code; git commit -qm other; git push -q origin feat/T-001-x; git switch -q main
to 5-rework REWORK; to 4-in-review "IN REVIEW"`)
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			p.wantIn("the hold", p.tickets()["T-001"].Hold(), "both have commits that the other lacks")
		},
		"another machine has the last commit": func(t *testing.T) {
			p, _ := reviewedOnce(t)
			trusted, _ := p.clones()
			// This machine is left with some other commit, as after a cut-off session.
			partial, err := git(trusted, "commit-tree", "-m", "partial", "-p", "main", "main^{tree}")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := git(trusted, "update-ref", "refs/heads/feat/T-001-x", partial); err != nil {
				t.Fatal(err)
			}
			// The review of the last commit says nothing about this one.
			write(t, filepath.Join(p.dir, "session.sh"), `exit 1`)
			if _, err := p.run(nil); err == nil {
				t.Fatal("want an error")
			}
			p.wantIn("stdout", p.out.String(), "certify T-001: session started\nvalidate T-001: session started")

			gone := strings.Repeat("a", 40)
			p.byHand(`echo "- 2026-01-01 — run: review 2 blocking, leaves ` + gone + `" >> tickets/4-in-review/T-001-x.md; to 5-rework REWORK`)
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			p.wantIn("the hold", p.tickets()["T-001"].Hold(), "The last recorded commit, aaaaaaa, is not in the clone")
		},
		"origin has the last commit and this machine does not": func(t *testing.T) {
			p := newProject(t, `end clean`, map[string]string{"4-in-review/T-001-x.md": ticketText("T-001", "IN REVIEW", unattended, "")})
			trusted, _ := p.clones()
			partial, err := git(trusted, "-c", "user.name=t", "-c", "user.email=t@localhost", "commit-tree", "-m", "partial", "-p", "main", "main^{tree}")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := git(trusted, "update-ref", "refs/heads/feat/T-001-x", partial); err != nil {
				t.Fatal(err)
			}
			want := p.byHand(`git switch -qc feat/T-001-x; echo done > code; git add code; git commit -qm done; git push -q origin feat/T-001-x; git rev-parse HEAD; git switch -q main
echo "- 2026-01-01 — run: rework 1 done, leaves $(git rev-parse feat/T-001-x)" >> tickets/4-in-review/T-001-x.md`)
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			p.wantIn("the ticket", p.tickets()["T-001"].Text, "run: review 1 clean, leaves "+want)
		},
		"ticket limit": func(t *testing.T) {
			files := readyTicket()
			files["1-to-do/T-002-y.md"] = ticketText("T-002", "TO DO", unattended, "")
			p := newProject(t, `case $verb in implement) to 1-to-do "TO DO"; save; end sent-back ;; refine) to 2-ready READY; save; end done ;; *) end clean ;; esac`, files)
			report, err := p.run(func(o *Options) { o.MaxTickets = 1 })
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(p.out.String(), "refine T-002: session") || report.Plan.Ticket == nil {
				t.Errorf("plan %+v, stdout:\n%s", report.Plan, p.out.String())
			}
		},
		"credentials in the origin URL": func(t *testing.T) {
			p := newProject(t, ``, nil)
			if _, err := git(filepath.Join(p.dir, "checkout"), "remote", "set-url", "origin", "https://me:s3cret@example.invalid/x.git"); err != nil {
				t.Fatal(err)
			}
			if _, err := p.run(nil); err == nil || !strings.Contains(err.Error(), "credential helper") || strings.Contains(err.Error(), "s3cret") {
				t.Errorf("err = %v", err)
			}
		},
	}

	// Each of these sessions is the second attempt to be rejected, so the ticket
	// is then held.
	for name, c := range map[string]struct{ session, reason string }{
		"check 1, state":     {`code; end done`, `reported "done", but the ticket is in READY`},
		"check 1, outcome":   {`implement; save; end clean`, `reported "clean", which implement cannot end in`},
		"check 1, hold":      {`code; end held`, `reported "held", but the ticket has no hold`},
		"check 2, audit":     {`implement; sed -i.bak '/^cost:/d' "$(file)"; rm tickets/*/*.bak; save; end done`, `frontmatter missing "cost"`},
		"check 3, path":      {`implement; echo x > README.md; save; end done`, `changed README.md on main`},
		"check 3, symlink":   {`implement; ln -s /etc tickets/etc; save; end done`, `made tickets/etc something other than a regular file`},
		"check 3, other":     {`implement; id=T-009; to 1-to-do "TO DO"; save; end done`, `moved T-009, which it was not working on`},
		"check 3, removed":   {`implement; rm tickets/2-ready/T-009-*; save; end done`, `removed T-009`},
		"check 4, tickets":   {`implement; save; git switch -q feat/T-001-x; echo x > tickets/x; save; git switch -q main; end done`, `committed tickets/ on the feature branch`},
		"check 4, two":       {`implement; save; git branch feat/T-001-y; end done`, `left 2 branches`},
		"check 4, none":      {`to 4-in-review "IN REVIEW"; save; end done`, `left no branch feat/T-001-*`},
		"check 4, history":   {`git switch -q --orphan feat/T-001-x; echo x > code; save; git switch -q main; to 4-in-review "IN REVIEW"; save; end done`, `left a branch without the history of main`},
		"check 5, process":   {`implement; sed -i.bak s/unattended/regular/ "$(file)"; rm tickets/*/*.bak; save; end done`, `changed the process of T-001`},
		"check 5, hold":      {`implement; sed -i.bak /^hold:/d tickets/2-ready/T-009-x.md; rm tickets/*/*.bak; save; end done`, `cleared the hold of T-009`},
		"check 6, forged":    {`implement; note "run: review 1 clean, leaves abc"; save; end done`, `changed the "run:" or "hold answered:" lines of T-001`},
		"check 7, plan":      {`implement; sed -i.bak 's/^### Tasks/### Tasks\n\nless/' "$(file)"; rm tickets/*/*.bak; save; end done`, `changed the Implementation Plan without a "plan amended inline:" line`},
		"stopped":            {`end stopped`, `stopped: implement`},
		"no base in results": {`git switch -q --detach; git branch -D main >/dev/null; end done`, `could not be fetched`},
	} {
		cases[name] = func(t *testing.T) {
			files := map[string]string{"2-ready/T-001-x.md": ticketText("T-001", "READY", unattended, "- 2026-01-01 — run: implement failed, attempt 1: x\n")}
			files["2-ready/T-009-x.md"] = ticketText("T-009", "READY", unattended+"hold: Why?\n", "")
			p := newProject(t, c.session, files)
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			all := p.tickets()
			tk := all["T-001"]
			p.wantIn("the ticket", tk.Text, "run: implement failed, attempt 2: ", c.reason)
			if tk.Dir != "2-ready" || tk.Hold() == "" || all["T-009"].Hold() != "Why?" {
				t.Errorf("T-001 in %s, hold %q; T-009 hold %q", tk.Dir, tk.Hold(), all["T-009"].Hold())
			}
			trusted, _ := p.clones()
			if strings.Contains(tk.Text, filepath.Dir(trusted)) {
				t.Error("a local path was committed")
			}
			p.unlocked()
		}
	}
	// The base moves on when a session is recorded, so doctor calls the branch
	// stale at every review. Merging origin/main answers that and is no bookkeeping.
	for name, c := range map[string]struct{ merge, want string }{
		"merged the base":              {`git merge -q --no-edit origin/main`, "run: review 1 clean"},
		"merged the base, kept theirs": {`git merge -q --no-edit -s ours origin/main`, "run: review failed, attempt 1: committed tickets/ on the feature branch"},
		"merged the local base":        {`git merge -q --no-edit main`, "run: review failed, attempt 1: committed tickets/ on the feature branch"},
	} {
		cases[name] = func(t *testing.T) {
			p := newProject(t, `case $verb in implement) implement; save; end done ;;
*) note "reviewed"; save; git switch -q feat/T-001-x; `+c.merge+`; git switch -q main; end clean ;; esac`, readyTicket())
			if _, err := p.run(nil); err != nil {
				t.Fatal(err)
			}
			p.wantIn("the ticket", p.tickets()["T-001"].Text, c.want)
			p.unlocked()
		}
	}
	for name, fn := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fn(t)
		})
	}
}

// A git that was stopped says nothing about the session, so it is no failed attempt.
func TestStoppedGitIsNotAFailedAttempt(t *testing.T) {
	bin := isolate(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for name, when := range map[string]string{"fetch": "*pickle/session/base*pickle/session/branch*", "check": "*diff-tree*-z*"} {
		write(t, filepath.Join(bin, "git"), "#!/bin/sh\nexec '"+real+"' \"$@\"\n")
		p := newProject(t, cleanRun, readyTicket())
		before := p.git("rev-parse", "main")
		write(t, filepath.Join(bin, "git"), "#!/bin/sh\ncase \"$*\" in "+when+") kill -INT $$ ;; esac\nexec '"+real+"' \"$@\"\n")
		if _, err := p.run(nil); err == nil || !strings.Contains(err.Error(), "interrupt") {
			t.Errorf("%s: err = %v", name, err)
		}
		if p.git("rev-parse", "main") != before {
			t.Errorf("%s: something was recorded", name)
		}
	}
}

// The loop's clone lacks a nested child, so its missing directory must not be
// reported as a mistake in pickle.toml.
func TestNestedChildIsRefused(t *testing.T) {
	isolate(t)
	p := newProject(t, cleanRun, map[string]string{
		"../pickle.toml": "layout = \"in-tree\"\n\n[unattended]\nsandbox = [\"env\"]\n\n[[project]]\nname = \"demo\"\npath = \".\"\n\n" +
			"[[project]]\nname = \"api\"\npath = \"services/api\"\n",
		"../.gitignore":          "/services/api/\n",
		"../services/api/go.mod": "module x\n",
		"2-ready/T-001-x.md":     ticketText("T-001", "READY", unattended, ""),
	})
	_, err := p.run(nil)
	if err == nil || !strings.Contains(err.Error(), "on origin/main: "+errNestedChild.Error()) {
		t.Errorf("err = %v", err)
	}
	p.unlocked()
}

func TestTimeoutStopsWhatAWrapperStarted(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	wrapper := filepath.Join(dir, "wrapper")
	write(t, wrapper, "#!/bin/sh\n\"$@\"\n") // no exec, so it does not pass signals on
	cfg := &config.Config{Unattended: &config.Unattended{Sandbox: []string{wrapper}}}
	l := &loop{work: dir, trusted: dir, cfg: cfg}
	if _, err := l.ask(context.Background(), time.Second, "sh", "-c", "echo $$ > pid; exec sleep 60 > /dev/null 2>&1"); err == nil {
		t.Fatal("want a timeout")
	}
	pid, err := os.ReadFile(filepath.Join(dir, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	for range 50 {
		if exec.Command("kill", "-0", strings.TrimSpace(string(pid))).Run() != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the command behind the wrapper is still running")
}

// docker stands in for `docker run --init` in the ways that matter here: what it
// runs is in a session of its own, reached only by the signals it passes on; it
// ends on the third SIGTERM; and the container ends with its main process. With
// BROKEN set, it dies on the first one, as when it writes to a broken pipe.
const docker = `use POSIX;
$pid = fork; if (!$pid) { setsid; exec @ARGV; exit 127 }
open F, ">container"; print F $pid; close F;
for my $s (qw(TERM QUIT HUP)) { $SIG{$s} = sub { exit 1 if $s eq "TERM" && ++$n == 3; kill $s, $pid; exit 1 if $ENV{BROKEN} && $s eq "TERM" } }
1 until waitpid($pid, 0) == $pid; $code = $? ? 1 : 0;
kill "KILL", -$pid; exit $code;
`

// A session that is slow to stop outlives neither a timeout nor a second Ctrl-C,
// although nobody can kill it from outside its container.
func TestStopReachesIntoAContainer(t *testing.T) {
	isolate(t)
	was := stopGrace
	defer func() { stopGrace = was }()
	for name, c := range map[string]struct {
		grace   time.Duration
		hangups bool // sent to this process again and again once the session runs
		before  string
		pipe    string
	}{
		"timeout": {time.Second, false, "", ""},
		"hangups": {time.Minute, true, "", ""},
		// SIGTERM ends the shell and cat, so that nothing holds our output any more.
		"timeout behind a pipe":        {time.Second, false, "", " 2>&1 | cat"},
		"timeout behind a broken pipe": {time.Second, false, "BROKEN=1 ", " 2>&1 | cat"},
	} {
		stopGrace = c.grace
		dir := t.TempDir()
		write(t, filepath.Join(dir, "docker"), docker)
		write(t, filepath.Join(dir, ".git", "x"), "")
		write(t, filepath.Join(dir, "wrapper"), c.before+`perl "$(dirname "$0")/docker" "$@"`+c.pipe+"\n")
		write(t, filepath.Join(dir, "slow"), "#!/bin/sh\ntrap '' TERM HUP QUIT\necho > up\nwhile :; do sleep 0.1; done\n")
		l := &loop{work: dir, trusted: dir, cfg: &config.Config{Unattended: &config.Unattended{Sandbox: []string{"sh", filepath.Join(dir, "wrapper")}}}}
		ctx, stop := signal.NotifyContext(context.Background(), StopSignals()...)
		if !c.hangups {
			ctx, stop = context.WithTimeout(context.Background(), 2*time.Second)
		}
		self, err := os.FindProcess(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		ended, sent := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(sent)
			for c.hangups {
				select {
				case <-ended:
					return
				case <-time.After(300 * time.Millisecond):
				}
				if _, err := os.Stat(filepath.Join(dir, "up")); err == nil {
					_ = self.Signal(syscall.SIGHUP)
				}
			}
		}()
		began := time.Now()
		permit, err := l.newPermit()
		if err != nil {
			t.Fatal(err)
		}
		cmd := l.command(ctx, "pickle", "supervise", permit, filepath.Join(dir, "slow"))
		cmd.Stdout, cmd.Stderr = new(bytes.Buffer), new(bytes.Buffer)
		if err := finish(ctx, cmd, permit); err == nil || errors.Is(err, errKilled) {
			t.Errorf("%s: err = %v", name, err)
		}
		if took := time.Since(began); took > 20*time.Second {
			t.Errorf("%s: took %s", name, took)
		}
		close(ended)
		<-sent
		stop()
		pid, err := os.ReadFile(filepath.Join(dir, "container"))
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
		if exec.Command("pgrep", "-g", string(pid)).Run() == nil {
			t.Errorf("%s: the session is still running", name)
		}
	}
}

// Only a sandbox that ignores every request is killed, and then the run ends,
// because what it ran may live on.
func TestSandboxThatDoesNotStopEndsTheRun(t *testing.T) {
	isolate(t)
	hurryStop(t)
	dir := t.TempDir()
	write(t, filepath.Join(dir, ".git", "x"), "")
	write(t, filepath.Join(dir, "deaf"), "trap '' TERM QUIT\nwhile :; do sleep 0.1; done\n")
	write(t, filepath.Join(dir, "piped"), `sh "$(dirname "$0")/deaf" 2>&1 | cat`+"\n")
	for _, name := range []string{"deaf", "piped"} {
		l := &loop{work: dir, trusted: dir, cfg: &config.Config{Unattended: &config.Unattended{Sandbox: []string{"sh", filepath.Join(dir, name)}}}}
		l.Timeout = time.Second
		if r, err := l.session(context.Background(), Refine, "T-001"); err != nil || r.failed == "" || !errors.Is(r.stuck, errKilled) {
			t.Errorf("%s: reply %+v, err = %v", name, r, err)
		}
	}
}

// hurryStop makes finish give up on a command after about a second.
func hurryStop(t *testing.T) {
	grace, pause := stopGrace, quitPause
	t.Cleanup(func() { stopGrace, quitPause = grace, pause })
	stopGrace, quitPause = 100*time.Millisecond, 100*time.Millisecond
}

// In a container without an init, zombies would end the run at every timeout.
func TestZombiesAreNotAlive(t *testing.T) {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("no /proc")
	}
	cmd := exec.Command("sh", "-c", "read x")
	ownGroup(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if !groupAlive(cmd) {
		t.Error("a running command is alive")
	}
	_ = in.Close() // it ends, and is a zombie until Wait
	for i := 0; groupAlive(cmd); i++ {
		if i == 100 {
			t.Fatal("a zombie is not alive")
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = cmd.Wait()
}

// A timeout counts, whatever the session leaves behind, or every run would pay
// for the same session again.
func TestTimeoutIsRecordedWhateverIsLeft(t *testing.T) {
	isolate(t)
	hurryStop(t)
	const loop = `while :; do sleep 0.1; done' `
	for name, c := range map[string]struct {
		session string
		stuck   bool
	}{
		"nothing":                      {`sleep 60`, false},
		"a process that is slow":       {`sh -c 'trap "sleep 0.3; exit" TERM; ` + loop + `> /dev/null 2>&1 & sleep 60`, false},
		"a process without our output": {`sh -c 'trap "" TERM QUIT; ` + loop + `> /dev/null 2>&1 & sleep 60`, true},
		"a process with our output":    {`sh -c 'trap "" TERM QUIT; ` + loop + `& sleep 60`, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newProject(t, c.session, readyTicket())
			_, err := p.run(func(o *Options) { o.Timeout, o.MaxTickets = time.Second, 1 })
			if errors.Is(err, errKilled) != c.stuck || !c.stuck && err != nil {
				t.Errorf("err = %v", err)
			}
			p.wantIn("the ticket", p.tickets()["T-001"].Text, "run: implement failed, attempt 1: timed out after 1s")
			p.unlocked()
		})
	}
}

// The warning about what may still run is not lost to another error.
func TestStuckSandboxIsReportedBesideAnotherError(t *testing.T) {
	isolate(t)
	hurryStop(t)
	p := newProject(t, `printf '#!/bin/sh\nexit 1\n' > "$origin/hooks/pre-receive"; chmod +x "$origin/hooks/pre-receive"
sh -c 'trap "" TERM QUIT; while :; do sleep 0.1; done' & sleep 60`, readyTicket())
	_, err := p.run(func(o *Options) { o.Timeout = 2 * time.Second })
	if !errors.Is(err, errKilled) || !strings.Contains(err.Error(), "pre-receive hook declined") {
		t.Errorf("err = %v", err)
	}
}

// The terminal's Ctrl-C also reaches the git that deletes the lock.
func TestInterruptedUnlockIsRepeated(t *testing.T) {
	bin := isolate(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	p := newProject(t, "", nil)
	once := filepath.Join(p.dir, "once")
	write(t, filepath.Join(bin, "git"), "#!/bin/sh\ncase \"$*\" in *' :refs/pickle/loop') [ -e '"+once+"' ] || { : > '"+once+"'; kill -INT $$; } ;; esac\nexec '"+real+"' \"$@\"\n")
	if _, err := p.run(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(once); err != nil || p.err.Len() > 0 && strings.Contains(p.err.String(), "could not release") {
		t.Errorf("interrupted: %v, stderr: %s", err, p.err.String())
	}
	p.unlocked()
}

func TestSupervise(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	t.Chdir(dir)
	permit := filepath.Join(dir, "permit")
	write(t, permit, "")
	if got := Supervise(permit, []string{"true"}); got != 127 {
		t.Errorf("outside a clone: %d", got)
	}
	write(t, filepath.Join(dir, ".git", "x"), "")
	if got := Supervise(filepath.Join(dir, "gone"), []string{"sh", "-c", "echo > ran"}); got != 127 {
		t.Errorf("without a permit: %d", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "ran")); err == nil {
		t.Error("it ran without a permit")
	}
	for want, args := range map[int][]string{0: {"true"}, 3: {"sh", "-c", "exit 3"}, 127: {"no-such-command"}, 1: {"sh", "-c", "kill -KILL $$"}} {
		if got := Supervise(permit, args); got != want {
			t.Errorf("Supervise(%q) = %d, want %d", args, got, want)
		}
	}
	// What a session starts must still react to Ctrl-C signals it sends itself.
	if got := Supervise(permit, []string{"sh", "-c", "sh -c 'kill -INT $$'; test $? = 130"}); got != 0 {
		t.Error("SIGINT is ignored in a supervised command")
	}
	if _, err := os.Stat(runningMark); err == nil {
		t.Error("the mark is left")
	}
}

// The session controls every path in the work clone, so the loop must not write
// through one: a symlink would lead it to any file of the user, and a FIFO would
// block it for good.
func TestSessionCannotRedirectTheLoop(t *testing.T) {
	isolate(t)
	victim := filepath.Join(t.TempDir(), "victim")
	write(t, victim, "keep me")
	for name, plant := range map[string]string{
		"symlink": `ln -s '` + victim + `' `,
		"fifo":    `mkfifo `,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newProject(t, `for f in stop running; do rm -f .git/pickle-$f; `+plant+`.git/pickle-$f; done
[ $verb = validate ] && end clean || { implement; end done; }`, readyTicket())
			ended := make(chan error, 1)
			go func() {
				_, err := p.run(nil)
				ended <- err
			}()
			select {
			case err := <-ended:
				if err != nil {
					t.Errorf("%s: %v", name, err)
				}
			case <-time.After(time.Minute):
				t.Fatalf("%s: the loop hangs", name)
			}
			if got, err := os.ReadFile(victim); err != nil || string(got) != "keep me" {
				t.Errorf("%s: a file outside the clones now holds %q, %v", name, got, err)
			}
			trusted, _ := p.clones()
			if left, _ := filepath.Glob(filepath.Join(trusted, ".git", "pickle-session-*")); len(left) > 0 {
				t.Errorf("%s: left behind: %q", name, left)
			}
			p.unlocked()
		})
	}
}

// A loop that is killed cannot stop its session, so the next one does.
func TestNextRunEndsTheSessionOfAKilledOne(t *testing.T) {
	isolate(t)
	p := newProject(t, "", nil)
	trusted, work := p.clones()
	l := &loop{trusted: trusted, work: work}
	if err := l.freshWork(nil); err != nil {
		t.Fatal(err)
	}
	permit, err := l.newPermit()
	if err != nil {
		t.Fatal(err)
	}
	session := exec.Command("pickle", "supervise", permit, "sleep", "30")
	session.Dir = work
	if err := session.Start(); err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		if _, err := os.Stat(filepath.Join(work, runningMark)); err == nil {
			break
		} else if i == 500 {
			t.Fatal("the session did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := p.run(nil); err != nil {
		t.Fatal(err)
	}
	if _ = session.Wait(); session.ProcessState.ExitCode() != 137 {
		t.Errorf("the session ended by itself: %s", session.ProcessState)
	}
	if _, err := os.Stat(permit); err == nil {
		t.Error("the permit is left")
	}
}

func TestSecondInterruptKillsTheSession(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	l := &loop{work: dir, trusted: dir, cfg: &config.Config{Unattended: &config.Unattended{Sandbox: []string{"env"}}}}
	caught := make(chan os.Signal, 1) // or the signal would end the test as well
	signal.Notify(caught, os.Interrupt)
	defer signal.Stop(caught)
	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := make(chan error, 1)
	go func() {
		ended <- finish(ctx, l.command(ctx, "sh", "-c", "trap '' TERM; echo > up; while :; do sleep 1; done"), "")
	}()
	for {
		if _, err := os.Stat(filepath.Join(dir, "up")); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel() // what the first one does
	time.Sleep(time.Second)
	select {
	case <-ended:
		t.Fatal("the session did not ignore the first signal")
	default:
	}
	if err := self.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Error("the session is still running")
	}
}

func TestGitLimitHoldsWhenSSHHangs(t *testing.T) {
	isolate(t)
	defer func(d time.Duration) { gitTimeout = d }(gitTimeout)
	gitTimeout = time.Second
	t.Setenv("GIT_SSH_VARIANT", "ssh")
	t.Setenv("GIT_SSH_COMMAND", "sleep 15; :")
	start := time.Now()
	if _, err := git(t.TempDir(), "ls-remote", "ssh://example.invalid/x"); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Errorf("err = %v", err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("took %s", took)
	}
}

func TestPlanAmendedInline(t *testing.T) {
	def, cfg := flow.Default(), &config.Config{}
	parse := func(text string) []*ticket.Ticket {
		fm, _ := ticket.ParseFrontmatter(text)
		return []*ticket.Ticket{{ID: "T-001", Dir: "4-in-review", Front: fm, Text: text}}
	}
	old := ticketText("T-001", "READY", unattended, "")
	changed := strings.Replace(old, "### Tasks\n\nx", "### Tasks\n\ny", 1)
	if _, err := checkTickets(def, cfg, parse(old), parse(changed), "T-001", Implement, outcomeDone); err == nil {
		t.Error("a silent change of the plan was accepted")
	}
	amended := changed + "- 2026-01-01 — plan amended inline: y is right\n"
	if _, err := checkTickets(def, cfg, parse(old), parse(amended), "T-001", Implement, outcomeDone); err != nil {
		t.Error(err)
	}
}

func TestPickupWritesTheProcess(t *testing.T) {
	def, cfg := flow.Default(), &config.Config{Process: config.ProcessUnattended}
	at := func(dir, process string) []*ticket.Ticket {
		return []*ticket.Ticket{{ID: "T-001", Dir: dir, Front: map[string]string{"process": process}}}
	}
	if _, err := checkTickets(def, cfg, at("2-ready", ""), at("4-in-review", "unattended"), "T-001", Implement, outcomeDone); err != nil {
		t.Error(err)
	}
	if _, err := checkTickets(def, cfg, at("2-ready", ""), at("4-in-review", "regular"), "T-001", Implement, outcomeDone); err == nil {
		t.Error("a switch at pickup was accepted")
	}
}

func TestReadReply(t *testing.T) {
	for _, c := range []struct{ name, stdout, outcome, failed, err string }{
		{"done", `{"subtype":"success","structured_output":{"outcome":"done","summary":"s"}}`, "done", "", ""},
		{"no JSON", ``, "", "", "it printed no JSON (boom): on stderr"},
		{"budget", `{"subtype":"error_max_budget_usd","is_error":true}`, "", "used up its budget", ""},
		{"sign-in", `{"subtype":"success","is_error":true,"terminal_reason":"api_error","result":"401"}`, "", "", "API error: 401"},
		{"other error", `{"subtype":"error_during_execution","is_error":true}`, "", "ended with an error", ""},
		{"no outcome", `{"subtype":"success"}`, "", "reported no outcome", ""},
		{"stopped", `{"subtype":"success","structured_output":{"outcome":"stopped","summary":"why"}}`, "", "stopped: why", ""},
	} {
		r, err := readReply([]byte(c.stdout), "on stderr", errors.New("boom"), strings.TrimSpace)
		if (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.err)
		}
		if r.outcome != c.outcome || !strings.Contains(r.failed, c.failed) || (r.failed == "") != (c.failed == "") {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
}

func TestShellQuote(t *testing.T) {
	for in, want := range map[string]string{
		"/a/b-c_1.d:x": "/a/b-c_1.d:x",
		"a b":          "'a b'",
		"$(x)'y":       `'$(x)'\''y'`,
	} {
		if got := ShellQuote(in); got != want {
			t.Errorf("ShellQuote(%q) = %s, want %s", in, got, want)
		}
	}
}
