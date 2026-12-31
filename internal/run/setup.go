package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/lock"
)

// setup prints what CheckSetup finds, and counts it.
type setup struct {
	out, progress    io.Writer
	errors, warnings int
}

func (s *setup) line(kind, format string, a ...any) {
	fmt.Fprintf(s.out, "%s: %s\n", kind, OneLine(fmt.Sprintf(format, a...)))
}

func (s *setup) ok(format string, a ...any)   { s.line("ok", format, a...) }
func (s *setup) skip(format string, a ...any) { s.line("not checked", format, a...) }

func (s *setup) warn(format string, a ...any) {
	s.warnings++
	s.line("warning", format, a...)
}

// fail prints one line per problem in err. It splits the text, because a joined
// error may be wrapped.
func (s *setup) fail(before string, err error, after string) {
	for _, problem := range strings.Split(err.Error(), "\n") {
		s.errors++
		s.line("error", "%s%s%s", before, problem, after)
	}
}

// CheckSetup is `pickle run --check`: it prints everything that keeps Run from
// working, and ok says whether there is nothing. The files in the checkout come
// first and those on the remote last, so that a setup can be fixed before it is
// pushed. It starts no session, takes no lock on the remote and pushes nothing.
// An error means that it was interrupted.
func CheckSetup(ctx context.Context, o Options) (ok bool, err error) {
	s := &setup{out: o.Out, progress: o.Err}
	s.check(ctx, o)
	if ctx.Err() != nil {
		return false, errors.New("the check was interrupted")
	}
	s.skip("whether the agent is signed in inside the sandbox — pickle run --max-tickets 1 shows it")
	s.skip("whether GitHub's branch protection lets you push to the base branch directly — look at its rules on GitHub")
	fmt.Fprintf(s.out, "%d error(s), %d warning(s)\n", s.errors, s.warnings)
	return s.errors == 0, nil
}

func (s *setup) check(ctx context.Context, o Options) {
	cfg := s.checkout(o.Root)
	filesOK := s.errors == 0

	l, err := open(o)
	if err != nil {
		s.fail("", err, "")
		s.skip("GitHub, the remote, the sandbox and the project's commands, which need a clone of the origin")
		return
	}
	if err := l.checkGitHub(); err != nil {
		s.fail("", err, "")
	} else {
		s.ok("gh can open pull requests for %s", l.origin)
	}

	release, err := l.lockLocal()
	var pushed error // what is wrong with the files on the remote
	if err == nil {
		defer release()
		if err := l.identity(); err != nil {
			s.fail("", err, "")
		}
		pushed = l.prepare()
		if git := (gitError{}); errors.As(pushed, &git) {
			err = pushed
		}
	}
	if err != nil {
		s.fail("", err, "")
		s.skip("the remote, the sandbox and the project's commands, which need the loop's clones")
		return
	}
	l.cfg = cfg

	s.remote(l)
	if ctx.Err() == nil {
		s.sandbox(ctx, l)
	}
	if ctx.Err() == nil {
		s.commands(ctx, l)
	}
	if ctx.Err() != nil {
		return
	}
	if !filesOK {
		s.skip("what still has to be pushed, until the files in this checkout are right")
		return
	}
	s.pushed(l, pushed)
}

// checkout checks the files at root. It returns nil when there is no usable
// configuration, and otherwise one whose Unattended is set.
func (s *setup) checkout(root string) *config.Config {
	before := s.errors
	cfg, err := config.Load(filepath.Join(root, config.FileName))
	if errors.Is(err, config.ErrNoDirectory) {
		err = errNestedChild
	}
	if err != nil {
		s.fail("", err, "")
		s.skip("the board and the skill, which need a valid %s", config.FileName)
		return nil
	}
	if err := Supported(cfg); err != nil {
		s.fail("", err, "")
	}
	if cfg.Unattended == nil {
		cfg.Unattended = &config.Unattended{}
	}
	if err := lock.WithShared(root, func() error { return auditErr(root, cfg) }); err != nil {
		s.fail("", err, "")
	}
	if err := checkSkill(root, cfg); err != nil {
		s.fail("", err, "")
	}
	if s.errors == before {
		s.ok("%s, the board and the skill in this checkout", config.FileName)
	}

	if slices.Equal(cfg.Unattended.Sandbox, []string{"env"}) {
		s.warn(`sandbox = ["env"] runs sessions without isolation`)
	}
	for _, child := range cfg.Projects {
		var empty []string
		for _, c := range [][2]string{{"build", child.Build}, {"test", child.Test}, {"lint", child.Lint}, {"docs", child.Docs}} {
			if strings.TrimSpace(c[1]) == "" {
				empty = append(empty, c[0])
			}
		}
		if len(empty) > 0 {
			s.warn("child %q has no command for %s — the loop skips an empty one", child.Name, strings.Join(empty, ", "))
		}
		if child.Rick {
			s.warn("child %q has rick = true, which unattended brine does not support, so its tickets would wait", child.Name)
		}
	}
	return cfg
}

// remote checks what Run needs from the remote besides the files there.
func (s *setup) remote(l *loop) {
	before := s.errors
	if _, err := l.foreignLock(); err != nil {
		s.fail("", err, "")
	}
	if _, err := git(l.trusted, "push", "--quiet", "--dry-run", "origin", "HEAD:refs/heads/"+l.base); err != nil {
		s.fail("you cannot push to the origin: ", err, "")
	}
	if s.errors == before {
		s.ok("you can push to the origin, and no other loop holds the lock there")
	}
}

func (s *setup) sandbox(ctx context.Context, l *loop) {
	if l.cfg == nil || len(l.cfg.Unattended.Sandbox) == 0 {
		s.skip("the sandbox, which needs a valid %s that names one", config.FileName)
		return
	}
	err := l.freshWork(nil)
	if err == nil {
		err = l.checkTools(ctx)
	}
	if err == nil {
		// Supervise says what a sandbox does wrong with the two clones.
		var reason, output string
		if reason, output, err = l.runCommand(ctx, ":"); reason != "" {
			err = fmt.Errorf("the sandbox cannot run a command in the loop's clones: %s", withOutput(reason, output))
		}
	}
	if ctx.Err() != nil && !errors.Is(err, errKilled) { // which the user has to know
		return
	}
	if err != nil {
		s.fail("", err, "")
		s.skip("what the sandbox lets a session do, until it works")
		return
	}
	s.ok("the sandbox runs %s, git and this version of pickle, and can use the loop's clones", l.agent().command)

	var warnings bytes.Buffer
	l.Err = &warnings
	err = l.probe(ctx)
	for line := range strings.Lines(warnings.String()) {
		s.warn("%s", strings.TrimPrefix(line, "warning: "))
	}
	if err != nil {
		s.fail("", err, "")
	}
}

func withOutput(reason, output string) string {
	if said := tail(output); said != "" {
		return reason + ": " + said
	}
	return reason
}

// commands runs the project's commands as certify does, on the base.
func (s *setup) commands(ctx context.Context, l *loop) {
	if s.errors > 0 {
		s.skip("the project's commands in the sandbox, until the errors above are fixed")
		return
	}
	for _, child := range l.cfg.Projects {
		commands := commandsOf(child)
		if len(commands) == 0 {
			continue
		}
		limit := ""
		if l.Timeout > 0 {
			limit = fmt.Sprintf(", each for up to %s", l.Timeout)
		}
		fmt.Fprintf(s.progress, "running the project's commands in the sandbox%s\n", limit)
		failed, err := l.tryCommands(ctx, l.head, commands)
		if failed != nil {
			err = fmt.Errorf("%q fails on %s in the sandbox: %s", failed.command, l.base, withOutput(failed.reason, failed.output))
		}
		if ctx.Err() != nil && !errors.Is(err, errKilled) {
			return
		}
		if err != nil {
			s.fail("", err, "")
			return
		}
		s.ok("these commands pass on %s in the sandbox: %s", l.base, strings.Join(commands, "; "))
	}
}

// pushed compares the remote's base with the checkout, whose files are right.
// wrong is what prepare said about the remote's.
func (s *setup) pushed(l *loop, wrong error) {
	before := s.errors
	on := "on origin/" + l.base + ": "
	const advice = " (already right in this checkout: commit and push it, or pull)"
	if wrong != nil {
		s.fail(on, errors.New(strings.TrimPrefix(wrong.Error(), on)), advice)
	}
	if err := checkSkill(l.trusted, l.cfg); err != nil {
		s.fail(on, err, advice)
	}
	read := func(root string) []byte {
		b, _ := os.ReadFile(filepath.Join(root, config.FileName)) // unreadable counts as different
		return bytes.ReplaceAll(b, []byte("\r"), nil)
	}
	if !bytes.Equal(read(l.Root), read(l.trusted)) {
		s.fail("", fmt.Errorf("%s differs from the one on origin/%s, which the loop reads — commit and push it, or pull", config.FileName, l.base), "")
	}
	if s.errors == before {
		s.ok("origin/%s has the same %s, and a valid board and skill", l.base, config.FileName)
	}
}
