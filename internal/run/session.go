package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/install"
	"github.com/codcod/pickle/internal/vcs"
)

// stopGrace is how long a session may take to end after SIGTERM before finish
// ends it. A var, so that a test can shrink it.
var stopGrace = 30 * time.Second

// How often, and how far apart, finish then sends SIGQUIT before it kills.
const quitTries = 10

var quitPause = time.Second

// runningMark is in the work clone as long as Supervise runs, because a `docker
// run` can die and leave its container running. The session controls that clone,
// so the loop only looks for the mark there and never writes.
const runningMark = ".git/pickle-running"

// permitPrefix starts the names of the files newPermit makes.
const permitPrefix = "pickle-session-"

// probeTimeout bounds each question the probe asks inside the sandbox. A var, so
// that a test can shrink it.
var probeTimeout = time.Minute

// The outcomes a session can report.
const (
	outcomeDone     = "done"
	outcomeSentBack = "sent-back"
	outcomeClean    = "clean"
	outcomeBlocking = "blocking"
	outcomeHeld     = "held"
	outcomeStopped  = "stopped"
)

// outcomeHelp explains the outcomes to a session, and summaryHelp the summary.
const (
	outcomeHelp = `How this phase ended. done: refine, implement or rework is complete and the ticket was moved on. ` +
		`sent-back: at pickup the applicability gate returned the ticket to 1-to-do. ` +
		`clean: the review, ordinary or certifying, has no blocking finding. blocking: it has one and the ticket is in 5-rework. ` +
		`held: you held the ticket with pickle ticket hold. stopped: anything else, the phase is not complete.`
	summaryHelp = `One sentence on what was done, or why the phase did not complete.`
)

// replySchema is all a Claude Code session is told about reporting its result.
const replySchema = `{"type":"object","additionalProperties":false,"required":["outcome","summary"],"properties":{` +
	`"outcome":{"type":"string","enum":["done","sent-back","clean","blocking","held","stopped"],"description":"` + outcomeHelp + `"},` +
	`"summary":{"type":"string","description":"` + summaryHelp + `"}}}`

// replyRequest is the same for Copilot, which has no option for a schema.
const replyRequest = `When the phase has ended, report how. The last line of your last message must be a JSON object, ` +
	`on that one line, with nothing after it and no code fence around it:
{"outcome":"done","summary":"..."}
outcome is one of done, sent-back, clean, blocking, held, stopped. ` + outcomeHelp + `
summary: ` + summaryHelp

// agent is what differs between the agents that can run a session.
type agent struct {
	command string
	skill   string // where it finds the brine skill, below the project's root
	install string // the command that puts the skill there
	args    func(trigger string, budget float64) []string
	read    func(stdout []byte, stderr string, runErr error, mask func(string) string) (reply, error)
}

// agents has an entry for every agent that the configuration accepts.
var agents = map[string]agent{
	config.AgentClaude:  {"claude", ".claude/skills/brine/SKILL.md", "pickle install --agent claude", claudeArgs, readReply},
	config.AgentCopilot: {"copilot", install.SkillDir + "/SKILL.md", "pickle install", copilotArgs, readCopilotReply},
}

func (l *loop) agent() agent { return agents[l.cfg.Unattended.AgentName()] }

func claudeArgs(trigger string, budget float64) []string {
	args := []string{"-p", trigger, "--output-format", "json", "--json-schema", replySchema, "--permission-mode", "bypassPermissions"}
	if budget > 0 {
		args = append(args, "--max-budget-usd", strconv.FormatFloat(budget, 'f', -1, 64))
	}
	return args
}

// copilotArgs switches off the GitHub tools that use the sign-in token, and takes
// the token out of the environment of the commands a session runs: only the loop
// should reach GitHub. A session that looks for the token can still find it.
func copilotArgs(trigger string, budget float64) []string {
	args := []string{"-p", trigger + "\n\n" + replyRequest, "--output-format", "json", "--allow-all", "--no-ask-user", "--trust-folder",
		"--no-auto-update", "--disable-builtin-mcps", "--secret-env-vars=COPILOT_GITHUB_TOKEN,GH_TOKEN,GITHUB_TOKEN"}
	if budget > 0 {
		args = append(args, "--max-ai-credits", strconv.FormatFloat(credits(budget), 'f', -1, 64))
	}
	return args
}

// minCredits is the lowest limit Copilot accepts.
const minCredits = 30

// credits converts USD to Copilot's AI credits.
func credits(budget float64) float64 { return math.Round(budget * 100) }

// verbs are the skill's triggers.
var verbs = map[string]string{Refine: "refine", Implement: "implement", Validate: "validate", Rework: "rework", Certify: "certify"}

// reply is what a session came to. With failed set, the attempt failed for that
// reason and there is no outcome. stuck is set when the session may still run:
// the run must then end, or it would start another one beside it.
type reply struct {
	outcome, summary string
	failed           string
	stuck            error
}

// command is args behind the sandbox prefix, started in the work clone.
func (l *loop) command(ctx context.Context, args ...string) *exec.Cmd {
	paths := strings.NewReplacer("{work}", l.work, "{trusted}", l.trusted)
	var argv []string
	for _, a := range l.cfg.Unattended.Sandbox {
		argv = append(argv, paths.Replace(a))
	}
	argv = append(argv, args...)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = l.work
	cmd.Env = vcs.WithoutRepoEnv(os.Environ())
	ownGroup(cmd)
	cmd.WaitDelay = stopGrace + quitTries*quitPause + time.Second // finish comes first
	return cmd
}

// StopSignals are the signals that end a run.
func StopSignals() []os.Signal {
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) { // nohup
		// A session has no terminal of its own, so only we notice that ours closed.
		signals = append(signals, syscall.SIGHUP)
	}
	return signals
}

// finish runs a command made by l.command. When ctx ends it, finish returns only
// once nothing it started is left. The order of the signals is made for `docker
// run`, which cannot pass SIGKILL on and leaves its container running when it is
// killed or gets a third SIGTERM: SIGTERM once, then SIGQUIT and the end of the
// permit, which make Supervise end at once, then SIGKILL, which gives errKilled.
// permit is "" for a command without Supervise.
func finish(ctx context.Context, cmd *exec.Cmd, permit string) error {
	ended, stopped := make(chan struct{}), make(chan struct{})
	cancelled, killed := false, false
	cmd.Cancel = func() error { // runs once ctx is done, if the command started
		cancelled = true
		again := make(chan os.Signal, 1)
		signal.Notify(again, StopSignals()...)
		err := signalGroup(cmd, syscall.SIGTERM)
		go func() {
			defer close(stopped)
			defer signal.Stop(again)
			if !outlives(cmd, ended, stopGrace, again) { // a second Ctrl-C does not wait
				return
			}
			_ = os.Remove(permit)
			// More than once, because a container that is still starting misses it.
			for range quitTries {
				_ = signalGroup(cmd, syscall.SIGQUIT)
				if !outlives(cmd, ended, quitPause, nil) {
					return
				}
			}
			killed = true
			_ = signalGroup(cmd, syscall.SIGKILL)
		}()
		return err
	}
	err := cmd.Run()
	close(ended)
	if cancelled {
		<-stopped
	}
	_ = os.Remove(permit) // ends one that starts only now, or whose client died early
	if ctx.Err() != nil {
		_ = signalGroup(cmd, syscall.SIGKILL)
	}
	if killed {
		return errKilled
	}
	return err
}

// outlives reports whether anything cmd started still runs after limit, or when
// hurry fires. ended is closed once cmd is gone and nothing holds its output any
// more, but behind a pipe a `docker run` can outlive that, or its container both.
func outlives(cmd *exec.Cmd, ended <-chan struct{}, limit time.Duration, hurry <-chan os.Signal) bool {
	timeout := time.After(limit)
	for {
		select {
		case <-ended:
			_, err := os.Stat(filepath.Join(cmd.Dir, runningMark))
			if err != nil && !groupAlive(cmd) {
				return false
			}
		default:
		}
		select {
		case <-hurry:
			return true
		case <-timeout:
			return true
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// newPermit makes the file that lets one Supervise run. It is in the trusted
// clone, where a sandboxed session cannot write.
func (l *loop) newPermit() (string, error) {
	f, err := os.CreateTemp(filepath.Join(l.trusted, ".git"), permitPrefix)
	if err != nil {
		return "", err
	}
	return f.Name(), f.Close()
}

// Supervise runs args in the work clone inside the sandbox and returns the exit
// code. It passes SIGTERM on, and ends at once on SIGQUIT or when permit is gone: a
// container ends with its main process, however slow the session is to stop.
func Supervise(permit string, args []string) int {
	if _, err := os.Stat(permit); err != nil {
		fmt.Fprintln(os.Stderr, "the session was stopped before it started, or the sandbox cannot read {trusted}:", err)
		return 127
	}
	if err := os.WriteFile(runningMark, nil, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "the sandbox must start in {work} and be able to write there:", err)
		return 127
	}
	defer func() { _ = os.Remove(runningMark) }()
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGQUIT)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 127
	}
	ended := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(ended)
	}()
	for {
		select {
		case <-ended:
			if code := cmd.ProcessState.ExitCode(); code >= 0 {
				return code
			}
			return 1 // ended by a signal
		case s := <-signals:
			if s != syscall.SIGQUIT {
				_ = cmd.Process.Signal(s)
				continue
			}
		case <-time.After(200 * time.Millisecond):
			if _, err := os.Stat(permit); !errors.Is(err, fs.ErrNotExist) {
				continue
			}
		}
		_ = cmd.Process.Kill()
		return 137
	}
}

var errNoAnswer = errors.New("no answer in time")

// ask runs one short command in the sandbox and returns its trimmed stdout.
func (l *loop) ask(ctx context.Context, limit time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := l.command(ctx, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := finish(ctx, cmd, "")
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("%w (%s): %w", errNoAnswer, limit, err)
	}
	if err != nil {
		err = fmt.Errorf("%w: %s", err, tail(l.fitToCommit(stderr.String())))
	}
	return strings.TrimSpace(stdout.String()), err
}

// checkTools refuses a sandbox that lacks what a session needs, and names
// everything it lacks, unless it hangs. The pickle in there writes what the one
// out here judges, so the versions must be equal.
func (l *loop) checkTools(ctx context.Context) error {
	tools := [][]string{{l.agent().command, "--version"}, {"git", "--version"}, {"pickle", "version"}}
	var errs []error
	reasons := map[string]int{}
	for _, args := range tools {
		// The first command may have to fetch an image.
		out, err := l.ask(ctx, gitTimeout, args...)
		if ctx.Err() != nil && !errors.Is(err, errKilled) {
			return errInterrupted
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("the sandbox cannot run %s: %w", args[0], err))
			if errors.Is(err, errKilled) || errors.Is(err, errNoAnswer) {
				break // the next one would wait as long, and may leave another container
			}
			if reasons[err.Error()]++; reasons[err.Error()] == len(tools) {
				return errs[0] // the sandbox itself fails, not the tools
			}
			continue
		}
		if want := "pickle " + l.Version; args[0] == "pickle" && out != want {
			errs = append(errs, fmt.Errorf("the sandbox has %q, but this is %q — both must be the same version", OneLine(out), want))
		}
	}
	return errors.Join(errs...)
}

// probe warns about what the sandbox lets a session do that only the loop
// should. It needs no answer to go on, because a human merges. Its only error is
// errKilled after an interruption: then nothing else says that something may still run.
func (l *loop) probe(ctx context.Context) error {
	for _, p := range []struct {
		can  string
		args []string
	}{
		// env, because the sandbox may not pass our environment on.
		{"push to " + l.origin, []string{"env", "GIT_TERMINAL_PROMPT=0", "git", "push", "--dry-run", l.origin, "HEAD:refs/heads/pickle-probe"}},
		{"use your GitHub sign-in (gh)", []string{"gh", "auth", "status"}},
		{"write to the loop's trusted clone, " + l.trusted, []string{"test", "-w", l.trusted}},
	} {
		_, err := l.ask(ctx, probeTimeout, p.args...)
		switch {
		case err == nil:
			fmt.Fprintf(l.Err, "warning: the sandbox lets a session %s\n", OneLine(p.can))
		case ctx.Err() != nil && errors.Is(err, errKilled):
			return err
		case errors.Is(err, errNoAnswer):
			fmt.Fprintf(l.Err, "warning: cannot tell whether the sandbox lets a session %s: %s\n", OneLine(p.can), OneLine(err.Error()))
		}
	}
	return nil
}

// session runs one phase of ticket id in the work clone. An error means that
// the service or the sandbox failed, not the attempt, and ends the run.
func (l *loop) session(ctx context.Context, action, id string) (reply, error) {
	sctx, cancel := ctx, context.CancelFunc(func() {})
	if l.Timeout > 0 {
		sctx, cancel = context.WithTimeout(ctx, l.Timeout)
	}
	defer cancel()

	permit, err := l.newPermit()
	if err != nil {
		return reply{}, err
	}
	a := l.agent()
	args := []string{"pickle", "supervise", permit, a.command}
	cmd := l.command(sctx, append(args, a.args(fmt.Sprintf("%s ticket %s, unattended", verbs[action], id), l.Budget)...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := finish(sctx, cmd, permit)
	switch {
	case ctx.Err() != nil && errors.Is(runErr, errKilled):
		return reply{}, runErr
	case ctx.Err() != nil:
		return reply{}, errInterrupted
	case sctx.Err() != nil:
		r := reply{failed: fmt.Sprintf("timed out after %s", l.Timeout)}
		if errors.Is(runErr, errKilled) {
			r.stuck = runErr
		}
		return r, nil
	}
	return a.read(stdout.Bytes(), stderr.String(), runErr, l.fitToCommit)
}

// readReply reads what `claude --output-format json` printed. The exit code
// does not tell a used-up budget from a failed sign-in; only the JSON does. mask
// takes secrets out of its text, which would break the JSON itself.
func readReply(stdout []byte, stderr string, runErr error, mask func(string) string) (reply, error) {
	var out struct {
		Subtype    string `json:"subtype"`
		IsError    bool   `json:"is_error"`
		Reason     string `json:"terminal_reason"`
		Result     string `json:"result"`
		Structured *struct {
			Outcome string `json:"outcome"`
			Summary string `json:"summary"`
		} `json:"structured_output"`
	}
	if err := json.Unmarshal(stdout, &out); err != nil {
		why := "it printed no JSON"
		if runErr != nil {
			why += " (" + runErr.Error() + ")"
		}
		if stderr == "" {
			stderr = string(stdout)
		}
		return reply{}, fmt.Errorf("the session gave no result, %s: %s", why, tail(mask(stderr)))
	}
	switch {
	case out.Subtype == "error_max_budget_usd":
		return reply{failed: "used up its budget"}, nil
	case out.IsError && out.Reason == "api_error":
		return reply{}, fmt.Errorf("claude reported an API error: %s", OneLine(mask(out.Result)))
	case out.IsError:
		return reply{failed: "ended with an error: " + OneLine(mask(out.Subtype+" "+out.Result))}, nil
	case out.Structured == nil:
		return reply{failed: "reported no outcome"}, nil
	case out.Structured.Outcome == outcomeStopped:
		return reply{failed: "stopped: " + OneLine(mask(out.Structured.Summary))}, nil
	}
	return reply{outcome: out.Structured.Outcome, summary: OneLine(mask(out.Structured.Summary))}, nil
}

// readCopilotReply reads what `copilot --output-format json` printed, one record
// per line. The exit code is 1 for a failed sign-in and for a session that went
// wrong alike, so an error ends the run only when it says nothing about the ticket.
func readCopilotReply(stdout []byte, stderr string, runErr error, mask func(string) string) (reply, error) {
	var ended, worked bool
	var exitCode int
	var last, errType, errText string // the last message, and the error after it
	for line := range bytes.Lines(stdout) {
		var rec struct {
			Type     string          `json:"type"`
			AgentID  string          `json:"agentId"`
			ExitCode *int            `json:"exitCode"`
			Data     json.RawMessage `json:"data"`
		}
		// A sub-agent can fail in a session that succeeds.
		if json.Unmarshal(line, &rec) != nil || rec.AgentID != "" {
			continue
		}
		var data struct {
			Content   string `json:"content"`
			ErrorType string `json:"errorType"`
			Message   string `json:"message"`
		}
		switch rec.Type {
		case "assistant.message":
			worked, errType, errText = true, "", "" // it recovered from an earlier error
			if json.Unmarshal(rec.Data, &data) == nil && strings.TrimSpace(data.Content) != "" {
				last = data.Content
			}
		case "session.error":
			_ = json.Unmarshal(rec.Data, &data) // without its text it is still an error
			errType, errText = data.ErrorType, data.Message
		case "result":
			if rec.ExitCode != nil {
				ended, exitCode = true, *rec.ExitCode
			}
		}
	}
	why := errText
	if why == "" {
		why = stderr
	}
	why = tail(mask(why))
	switch {
	case !ended:
		text := "copilot gave no result"
		if runErr != nil {
			text += " (" + runErr.Error() + ")"
		}
		return reply{}, fmt.Errorf("%s: %s", text, tail(mask(stderr)))
	case exitCode == 0:
		return copilotOutcome(last, mask), nil
	case errType == "session_limits":
		return reply{failed: "used up its budget"}, nil
	case errType == "context_limit", errType == "policy":
		return reply{failed: "ended with an error: " + why}, nil
	case errType == "authentication", errType == "authorization", errType == "quota", errType == "rate_limit", !worked:
		return reply{}, fmt.Errorf("copilot reported an error: %s", why)
	}
	return reply{failed: "ended with an error: " + why}, nil
}

// copilotOutcome finds the outcome in a session's last message. Only the last
// line that can be one counts, and nothing is inferred from any other text.
func copilotOutcome(message string, mask func(string) string) reply {
	var found string
	for line := range strings.Lines(message) {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "{") {
			found = line
		}
	}
	var out struct {
		Outcome string `json:"outcome"`
		Summary string `json:"summary"`
	}
	if json.Unmarshal([]byte(found), &out) != nil {
		return reply{failed: "reported no outcome"}
	}
	summary := OneLine(mask(out.Summary))
	switch out.Outcome {
	case outcomeDone, outcomeSentBack, outcomeClean, outcomeBlocking, outcomeHeld:
		return reply{outcome: out.Outcome, summary: summary}
	case outcomeStopped:
		return reply{failed: "stopped: " + summary}
	}
	return reply{failed: "reported no outcome"}
}

// tail is the end of a command's error output, safe to print.
func tail(s string) string {
	r := []rune(OneLine(s))
	if len(r) > 1000 {
		r = append([]rune("…"), r[len(r)-1000:]...)
	}
	return string(r)
}

var errKilled = errors.New("the sandbox did not stop when asked and was killed; if it is a container, check with `docker ps` that it is gone before you run this again")

var errInterrupted = errors.New("interrupted; what was running is discarded, and the next run continues from the last recorded step")
