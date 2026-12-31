package run

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codcod/pickle/internal/board"
	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/lock"
)

// checkSetup runs CheckSetup in the checkout and returns the lines it printed.
// Whatever it finds, it must leave the origin alone and start no session.
func (p *project) checkSetup() (ok bool, lines []string) {
	p.t.Helper()
	write(p.t, filepath.Join(p.dir, "session.sh"), `touch "$(dirname "$origin")/started"; end stopped`)
	p.out.Reset()
	before := p.git("for-each-ref")
	ok, err := CheckSetup(context.Background(), Options{Root: filepath.Join(p.dir, "checkout"), Version: "test",
		Timeout: time.Minute, Out: &p.out, Err: &p.err})
	if err != nil {
		p.t.Fatal(err)
	}
	if after := p.git("for-each-ref"); after != before {
		p.t.Errorf("the refs on the origin changed:\n%s\nbefore:\n%s", after, before)
	}
	if _, err := os.Stat(filepath.Join(p.dir, "started")); err == nil {
		p.t.Error("a session started")
	}
	lines = strings.Split(strings.TrimSpace(p.out.String()), "\n")
	for _, l := range lines[:len(lines)-1] {
		kind, _, _ := strings.Cut(l, ": ")
		if kind != "ok" && kind != "warning" && kind != "error" && kind != "not checked" {
			p.t.Errorf("line of no known kind: %q", l)
		}
	}
	return ok, lines
}

// wantErrors checks that the error lines are exactly those that contain wants, in order.
func (p *project) wantErrors(ok bool, lines []string, wants ...string) {
	p.t.Helper()
	var got []string
	for _, l := range lines {
		if strings.HasPrefix(l, "error: ") {
			got = append(got, l)
		}
	}
	match := len(got) == len(wants) && ok == (len(wants) == 0)
	for i := 0; match && i < len(wants); i++ {
		match = strings.Contains(got[i], wants[i])
	}
	if !match {
		p.t.Errorf("ok = %v, want errors %q in:\n%s", ok, wants, strings.Join(lines, "\n"))
	}
}

// configure changes pickle.toml in the checkout only.
func (p *project) configure(old, new string) {
	p.t.Helper()
	path := filepath.Join(p.dir, "checkout", "pickle.toml")
	b, err := os.ReadFile(path)
	if err != nil {
		p.t.Fatal(err)
	}
	if !strings.Contains(string(b), old) {
		p.t.Fatalf("pickle.toml lacks %q", old)
	}
	write(p.t, path, strings.Replace(string(b), old, new, 1))
}

const envSandbox = `sandbox = ["env"]`

func TestCheckSetup(t *testing.T) {
	isolate(t)
	cases := map[string]func(t *testing.T, p *project){
		"complete": func(t *testing.T, p *project) {
			ok, lines := p.checkSetup()
			p.wantErrors(ok, lines)
			p.wantIn("the output", p.out.String(), "warning: sandbox = [\"env\"] runs sessions without isolation\n",
				"warning: the sandbox lets a session push to", `warning: child "demo" has no command for build, test, lint, docs —`,
				"ok: origin/main has the same pickle.toml", "not checked: whether the agent is signed in", "\n0 error(s), 4 warning(s)\n")
			if p.err.Len() > 0 {
				t.Errorf("stderr: %s", p.err.String())
			}
		},
		"no section and an old skill": func(t *testing.T, p *project) {
			p.configure("[unattended]\n"+envSandbox+"\n", "")
			if err := os.Remove(filepath.Join(p.dir, "checkout/.claude/skills/brine/resources/unattended.md")); err != nil {
				t.Fatal(err)
			}
			ok, lines := p.checkSetup()
			p.wantErrors(ok, lines, "no [unattended] section", "run pickle upgrade")
			p.wantIn("the output", p.out.String(), "not checked: the sandbox, which needs a valid pickle.toml", "not checked: the project's commands", "not checked: what still has to be pushed")
		},
		"a configuration that does not load": func(t *testing.T, p *project) {
			p.configure(envSandbox, "sandbox = ")
			ok, lines := p.checkSetup()
			p.wantErrors(ok, lines, "pickle.toml")
			p.wantIn("the output", p.out.String(), "ok: you can push to the origin", "not checked: the sandbox, which needs a valid pickle.toml")
		},
		"a sandbox that never works": func(t *testing.T, p *project) {
			p.configure(envSandbox, `sandbox = ["sh", "-c", "echo no daemon >&2; exit 1"]`)
			ok, lines := p.checkSetup()
			p.wantErrors(ok, lines, "the sandbox cannot run claude: exit status 1: no daemon", "pickle.toml differs")
			p.wantIn("the output", p.out.String(), "not checked: what the sandbox lets a session do")
		},
		"a sandbox outside the work clone": func(t *testing.T, p *project) {
			p.configure(envSandbox, `sandbox = ["sh", "-c", "cd / && exec \"$@\"", "sh"]`)
			ok, lines := p.checkSetup()
			p.wantErrors(ok, lines, "the sandbox must start in {work}", "pickle.toml differs")
		},
		"a command that fails": func(t *testing.T, p *project) {
			p.configure(`path = "."`, "path = \".\"\nbuild = \"true\"\ntest = \"echo no such tool; exit 3\"")
			ok, lines := p.checkSetup()
			p.wantErrors(ok, lines, `"echo no such tool; exit 3" fails on main in the sandbox: exit status 3: no such tool`, "pickle.toml differs")
			p.wantIn("stderr", p.err.String(), "running the project's commands in the sandbox, each for up to 1m0s")
		},
		"commands wait for an earlier error": func(t *testing.T, p *project) {
			mark := filepath.Join(p.dir, "ran")
			p.configure(`path = "."`, "path = \".\"\ntest = \"touch '"+mark+"'\"")
			write(t, filepath.Join(p.dir, "permission"), "READ")
			ok, lines := p.checkSetup()
			p.wantErrors(ok, lines, "may not write to the origin", "pickle.toml differs")
			p.wantIn("the output", p.out.String(), "ok: the sandbox runs claude", "not checked: the project's commands")
			if _, err := os.Stat(mark); err == nil {
				t.Error("the command ran")
			}
		},
		"right here and not pushed": func(t *testing.T, p *project) {
			p.byHand(`rm .claude/skills/brine/resources/unattended.md; sed -i.bak '/unattended/d;/sandbox/d' pickle.toml; rm pickle.toml.bak`)
			p.configure(`path = "."`, "path = \".\"\ntest = \"true\"")
			ok, lines := p.checkSetup()
			p.wantErrors(ok, lines, "on origin/main: pickle.toml has no [unattended] section", "on origin/main: .claude/skills/brine/resources/unattended.md is missing",
				"pickle.toml differs from the one on origin/main")
			p.wantIn("the output", p.out.String(), "ok: these commands pass on main in the sandbox: true\n")
		},
		"two problems on the remote": func(t *testing.T, p *project) {
			p.byHand(`sed -i.bak 's/in-tree/umbrella/;/sandbox/d' pickle.toml; rm pickle.toml.bak`)
			ok, lines := p.checkSetup()
			p.wantErrors(ok, lines, "on origin/main: pickle.toml sets no sandbox", `on origin/main: layout "umbrella"`, "pickle.toml differs")
		},
		"another loop holds the remote's lock": func(t *testing.T, p *project) {
			p.git("update-ref", lockRef, p.git("commit-tree", "-m", "other", "main^{tree}"))
			ok, lines := p.checkSetup() // which compares the refs
			p.wantErrors(ok, lines, "another loop holds the lock on the remote, last renewed")
		},
		"another loop on this machine": func(t *testing.T, p *project) {
			trusted, _ := p.clones()
			release, err := lock.TryFile(filepath.Join(trusted, ".git", "pickle-run.lock"))
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			ok, lines := p.checkSetup()
			p.wantErrors(ok, lines, "another pickle run is working")
			p.wantIn("the output", p.out.String(), "not checked: the remote, the sandbox and the project's commands")
		},
		"no push access": func(t *testing.T, p *project) {
			trusted, _ := p.clones()
			if _, err := git(trusted, "remote", "set-url", "--push", "origin", filepath.Join(p.dir, "missing.git")); err != nil {
				t.Fatal(err)
			}
			ok, lines := p.checkSetup()
			p.wantErrors(ok, lines, "you cannot push to the origin: git push")
		},
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) { f(t, newProject(t, "", readyTicket())) })
	}
}

func TestCheckSetupReportsEveryTool(t *testing.T) {
	bin := isolate(t)
	write(t, filepath.Join(bin, "claude"), "#!/bin/sh\nexit 1\n") // a real one may be on PATH too
	write(t, filepath.Join(bin, "pickle"), "#!/bin/sh\necho pickle old\n")
	p := newProject(t, "", nil)
	ok, lines := p.checkSetup()
	p.wantErrors(ok, lines, "the sandbox cannot run claude", `the sandbox has "pickle old", but this is "pickle test"`)
}

// Neither the configuration nor Supported insists on exactly one child.
func TestCheckSetupCountsNoChildren(t *testing.T) {
	isolate(t)
	p := newProject(t, "", nil)
	checkout := filepath.Join(p.dir, "checkout")
	regenerate := func() {
		cfg, err := config.Load(filepath.Join(checkout, "pickle.toml"))
		if err == nil {
			err = board.Regenerate(flow.Default(), checkout, cfg)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	child := "[[project]]\nname = \"demo\"\npath = \".\"\n"
	p.configure(child, "")
	regenerate()
	ok, lines := p.checkSetup()
	p.wantErrors(ok, lines, "pickle.toml differs")

	p.configure("[unattended]", child+"test = \"true\"\n\n[[project]]\nname = \"other\"\npath = \".\"\ntest = \"exit 4\"\n\n[unattended]")
	regenerate()
	ok, lines = p.checkSetup()
	p.wantErrors(ok, lines, `"exit 4" fails`, "pickle.toml differs")
}

// inSandbox makes the sandbox a script that does what script says for the
// commands that match pattern, and runs the others.
func (p *project) inSandbox(pattern, script string) {
	p.t.Helper()
	wrapper := filepath.Join(p.dir, "wrapper")
	write(p.t, wrapper, "#!/bin/sh\ncase $1 in "+pattern+") "+script+" ;; esac\nexec \"$@\"\n")
	p.configure(envSandbox, `sandbox = ["`+wrapper+`"]`)
}

// A tool that works shows that the sandbox itself is fine.
func TestCheckSetupRepeatsAReason(t *testing.T) {
	isolate(t)
	for _, missing := range [][2]string{{"claude", "git"}, {"claude", "pickle"}, {"git", "pickle"}} {
		p := newProject(t, "", nil)
		p.inSandbox(missing[0]+"|"+missing[1], "echo not in the image >&2; exit 127")
		ok, lines := p.checkSetup()
		p.wantErrors(ok, lines, "the sandbox cannot run "+missing[0], "the sandbox cannot run "+missing[1], "pickle.toml differs")
	}
}

// A sandbox has neither the environment nor the host name that git took it from.
func TestIdentityFromTheEnvironmentReachesASession(t *testing.T) {
	isolate(t)
	p := newProject(t, "", nil)
	write(t, os.Getenv("GIT_CONFIG_GLOBAL"), "[user]\nuseConfigOnly = true\n")
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "E. Name")
		t.Setenv("GIT_"+who+"_EMAIL", "e@localhost")
	}
	ok, lines := p.checkSetup()
	p.wantErrors(ok, lines)
	_, work := p.clones()
	for key, want := range map[string]string{"user.name": "E. Name", "user.email": "e@localhost"} {
		if got, err := git(work, "config", "--local", key); err != nil || got != want {
			t.Errorf("%s = %q, %v", key, got, err)
		}
	}
}

// The environment names an author; a configured user.* stays the committer.
func TestAConfiguredIdentityWins(t *testing.T) {
	isolate(t)
	p := newProject(t, "", nil)
	write(t, os.Getenv("GIT_CONFIG_GLOBAL"), "[user]\nemail = me@localhost\nuseConfigOnly = true\n")
	t.Setenv("GIT_AUTHOR_NAME", "Bot")
	t.Setenv("GIT_AUTHOR_EMAIL", "bot@localhost")
	ok, lines := p.checkSetup()
	p.wantErrors(ok, lines)
	_, work := p.clones()
	for key, want := range map[string]string{"user.name": "Bot", "user.email": "me@localhost"} { // no name is configured
		if got, err := git(work, "config", "--local", key); err != nil || got != want {
			t.Errorf("%s = %q, %v", key, got, err)
		}
	}
}

func TestCheckSetupNeedsAnIdentity(t *testing.T) {
	isolate(t)
	p := newProject(t, "", nil)
	write(t, os.Getenv("GIT_CONFIG_GLOBAL"), "[user]\nuseConfigOnly = true\n")
	ok, lines := p.checkSetup()
	p.wantErrors(ok, lines, "git does not know who commits")
	p.wantIn("the output", p.out.String(), "ok: the sandbox runs claude")
	if _, err := p.run(nil); err == nil || !strings.Contains(err.Error(), "git does not know who commits") {
		t.Errorf("Run: err = %v", err)
	}
	p.unlocked()
}

// A sandbox that hangs is tried once, and the user learns that something may
// still run, whether time ran out or Ctrl-C came first.
func TestCheckSetupWithASandboxThatHangs(t *testing.T) {
	isolate(t)
	hurryStop(t)
	limit := gitTimeout
	t.Cleanup(func() { gitTimeout = limit })
	for _, c := range []struct {
		hangs     string
		interrupt bool
	}{{"*", false}, {"*", true}, {"env", true}} { // env is the first question of the probe
		p := newProject(t, "", nil)
		mark := filepath.Join(p.dir, "tries")
		p.inSandbox(c.hangs, "trap '' TERM QUIT; echo x >> '"+mark+"'; while :; do sleep 0.1; done")
		ctx, cancel := context.WithCancel(context.Background())
		gitTimeout = 5 * time.Second
		if c.interrupt {
			gitTimeout = limit
			go func() { // once the sandbox ignores the signals
				for ctx.Err() == nil {
					if _, err := os.Stat(mark); err == nil {
						cancel()
					}
					time.Sleep(20 * time.Millisecond)
				}
			}()
		}
		ok, err := CheckSetup(ctx, Options{Root: filepath.Join(p.dir, "checkout"), Version: "test", Out: &p.out, Err: &p.err})
		cancel()
		if ok || (err != nil) != c.interrupt {
			t.Errorf("%+v: ok = %v, err = %v", c, ok, err)
		}
		p.wantIn("the output", p.out.String(), "error: ", "check with `docker ps`")
		if b, _ := os.ReadFile(mark); strings.Count(string(b), "x") != 1 {
			t.Errorf("%+v: tried %d times", c, strings.Count(string(b), "x"))
		}
	}
}

// The probe only warns, so a question that hangs must not stop the loop.
func TestProbeThatHangs(t *testing.T) {
	isolate(t)
	hurryStop(t)
	limit := probeTimeout
	t.Cleanup(func() { probeTimeout = limit })
	probeTimeout = 2 * time.Second
	p := newProject(t, "", nil)
	p.inSandbox("env", "trap '' TERM QUIT; while :; do sleep 0.1; done")
	for _, args := range [][]string{{"commit", "--quiet", "-am", "sandbox"}, {"push", "--quiet", "origin", "main"}} {
		if _, err := git(filepath.Join(p.dir, "checkout"), args...); err != nil {
			t.Fatal(err)
		}
	}
	warning := "warning: cannot tell whether the sandbox lets a session push to "
	ok, lines := p.checkSetup()
	p.wantErrors(ok, lines)
	p.wantIn("the output", p.out.String(), warning, "check with `docker ps`", "warning: the sandbox lets a session write to")
	if _, err := p.run(nil); err != nil {
		t.Errorf("Run: %v", err)
	}
	p.wantIn("stderr", p.err.String(), warning, "check with `docker ps`", "warning: the sandbox lets a session write to")
	p.unlocked()
}

func TestCheckSetupInterrupted(t *testing.T) {
	isolate(t)
	p := newProject(t, "", nil)
	p.configure(`path = "."`, "path = \".\"\ntest = \"sleep 100\"")
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(3*time.Second, cancel)
	ok, err := CheckSetup(ctx, Options{Root: filepath.Join(p.dir, "checkout"), Version: "test", Out: &p.out, Err: &p.err})
	if ok || err == nil || errors.Is(err, errKilled) || strings.Contains(p.out.String(), "error(s)") {
		t.Errorf("ok = %v, err = %v, output:\n%s", ok, err, p.out.String())
	}
}
