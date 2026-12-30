package run

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/codcod/pickle/internal/config"
)

func TestReadCopilotReply(t *testing.T) {
	const (
		start  = `{"type":"session.start","data":{"content":7}}` + "\n"
		done   = `{"type":"assistant.message","data":{"content":"Finished.\n{\"outcome\":\"done\",\"summary\":\"s\"}"}}` + "\n"
		text   = `{"type":"assistant.message","data":{"content":"Looking."}}` + "\n"
		tool   = `{"type":"assistant.message","data":{"content":"","toolRequests":[{}]}}` + "\n"
		ok     = `{"type":"result","exitCode":0}` + "\n"
		failed = `{"type":"result","exitCode":1}` + "\n"
		limit  = `{"type":"session.error","data":{"errorType":"rate_limit","message":"slow down"}}` + "\n"
		sub    = `{"type":"session.error","agentId":"a1","data":{"errorType":"query","message":"model_not_supported"}}` + "\n"
	)
	message := func(content string) string {
		return `{"type":"assistant.message","data":{"content":"` + content + `"}}` + "\n"
	}
	fail := func(errorType string) string {
		return `{"type":"session.error","data":{"errorType":"` + errorType + `","message":"it broke"}}` + "\n" + failed
	}
	for _, c := range []struct{ name, stdout, outcome, failed, err string }{
		{"success", start + tool + done + ok, "done", "", ""},
		{"tool calls after the outcome", done + tool + ok, "done", "", ""},
		{"wrong sign-in", failed, "", "", "copilot reported an error: on stderr"},
		{"no network", start + failed, "", "", "copilot reported an error: on stderr"},
		{"unavailable model", start + fail("query"), "", "", "copilot reported an error: it broke"},
		{"flag refused", "", "", "", "copilot gave no result (boom): on stderr"},
		{"cut off", start + done, "", "", "copilot gave no result (boom): on stderr"},
		{"empty last message", tool + failed, "", "ended with an error: on stderr", ""},
		{"SIGTERM", text + `{"type":"abort","data":{}}` + "\n" + `{"type":"result","exitCode":143}`, "", "ended with an error: on stderr", ""},

		{"authentication", text + fail("authentication"), "", "", "it broke"},
		{"authorization", text + fail("authorization"), "", "", "it broke"},
		{"quota", text + fail("quota"), "", "", "it broke"},
		{"rate limit", text + fail("rate_limit"), "", "", "it broke"},
		{"policy", text + fail("policy"), "", "ended with an error: it broke", ""},
		{"policy at the start", fail("policy"), "", "ended with an error: it broke", ""},
		{"context limit", text + fail("context_limit"), "", "ended with an error: it broke", ""},
		{"query", text + fail("query"), "", "ended with an error: it broke", ""},
		{"credits used up", text + fail("session_limits"), "", "used up its budget", ""},

		{"unknown outcome", message(`{\"outcome\":\"finished\",\"summary\":\"s\"}`) + ok, "", "reported no outcome", ""},
		{"no outcome", text + ok, "", "reported no outcome", ""},
		{"no message", ok, "", "reported no outcome", ""},
		{"outcome in an earlier message only", done + text + ok, "", "reported no outcome", ""},
		{"text after the object", message(`{\"outcome\":\"done\",\"summary\":\"s\"} as asked`) + ok, "", "reported no outcome", ""},
		{"stopped", message(`{\"outcome\":\"stopped\",\"summary\":\"why\"}`) + ok, "", "stopped: why", ""},
		{"code fence", message("```json\\n  {\\\"outcome\\\":\\\"clean\\\",\\\"summary\\\":\\\"s\\\"}\\n```") + ok, "clean", "", ""},
		{"failed sub-agent", sub + done + ok, "done", "", ""},
		{"recovered from a rate limit", text + limit + tool + failed, "", "ended with an error: on stderr", ""},
		{"recovered and finished", text + limit + done + ok, "done", "", ""},
		{"only a sub-agent's error", text + sub + failed, "", "ended with an error: on stderr", ""},
		{"sub-agent's message last", done + `{"type":"assistant.message","agentId":"a1","data":{"content":"{\"outcome\":\"held\"}"}}` + "\n" + ok, "done", "", ""},
	} {
		r, err := readCopilotReply([]byte(c.stdout), "on stderr", errors.New("boom"), strings.TrimSpace)
		if (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.err)
		}
		if r.outcome != c.outcome || r.failed != c.failed {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
}

func TestCopilotReplyIsMasked(t *testing.T) {
	t.Setenv("PIN_TOKEN", "12345678")
	l := &loop{work: "/w", trusted: "/t"}
	const ok = `{"type":"result","exitCode":0,"cost":12345678}`
	r, err := readCopilotReply([]byte(`{"type":"assistant.message","data":{"content":"{\"outcome\":\"clean\",\"summary\":\"pin 12345678\"}"}}`+"\n"+ok), "", nil, l.fitToCommit)
	if err != nil || r.outcome != "clean" || r.summary != "pin ***" {
		t.Errorf("reply %+v, err %v", r, err)
	}
	for _, record := range []string{
		`{"type":"session.error","data":{"errorType":"quota","message":"pin 12345678"}}` + "\n" + `{"type":"result","exitCode":1}`,
		`{"type":"result","exitCode":1}`,
		``,
	} {
		if _, err := readCopilotReply([]byte(record), "pin 12345678", nil, l.fitToCommit); err == nil || !strings.HasSuffix(err.Error(), "pin ***") {
			t.Errorf("%s: err = %v", record, err)
		}
	}
}

func TestAgentArguments(t *testing.T) {
	claude := []string{"-p", "refine ticket T-1, unattended", "--output-format", "json", "--json-schema",
		`{"type":"object","additionalProperties":false,"required":["outcome","summary"],"properties":{"outcome":{"type":"string","enum":["done","sent-back","clean","blocking","held","stopped"],"description":"How this phase ended. done: refine, implement or rework is complete and the ticket was moved on. sent-back: at pickup the applicability gate returned the ticket to 1-to-do. clean: the review, ordinary or certifying, has no blocking finding. blocking: it has one and the ticket is in 5-rework. held: you held the ticket with pickle ticket hold. stopped: anything else, the phase is not complete."},"summary":{"type":"string","description":"One sentence on what was done, or why the phase did not complete."}}}`,
		"--permission-mode", "bypassPermissions"}
	copilot := []string{"-p", "refine ticket T-1, unattended\n\n" + replyRequest, "--output-format", "json", "--allow-all", "--no-ask-user", "--trust-folder",
		"--no-auto-update", "--disable-builtin-mcps", "--secret-env-vars=COPILOT_GITHUB_TOKEN,GH_TOKEN,GITHUB_TOKEN"}
	for _, c := range []struct {
		agent  string
		budget float64
		want   []string
	}{
		{config.AgentClaude, 0, claude},
		{config.AgentClaude, 0.29, append(slices.Clone(claude), "--max-budget-usd", "0.29")},
		{config.AgentCopilot, 0, copilot},
		{config.AgentCopilot, 0.3, append(slices.Clone(copilot), "--max-ai-credits", "30")},
		{config.AgentCopilot, 10, append(slices.Clone(copilot), "--max-ai-credits", "1000")},
	} {
		if got := agents[c.agent].args("refine ticket T-1, unattended", c.budget); !slices.Equal(got, c.want) {
			t.Errorf("%s with budget %v:\n%q\nwant\n%q", c.agent, c.budget, got, c.want)
		}
	}
}

// Not cases of TestRun, because the claude that those share works.
func TestRunWithCopilot(t *testing.T) {
	bin := isolate(t)
	claudeEnd := `end() { echo "{\"subtype\":\"success\",\"structured_output\":{\"outcome\":\"$1\",\"summary\":\"$verb\"}}"; }`
	copilotEnd := `end() { printf '%s\n' "{\"type\":\"assistant.message\",\"data\":{\"content\":\"Finished.\\n{\\\"outcome\\\":\\\"$1\\\",\\\"summary\\\":\\\"$verb\\\"}\"}}" '{"type":"result","exitCode":0}'; }`
	if !strings.Contains(fakeClaude, claudeEnd) {
		t.Fatal("fakeClaude has another end")
	}
	write(t, filepath.Join(bin, "copilot"), strings.Replace(fakeClaude, claudeEnd, copilotEnd, 1))
	write(t, filepath.Join(bin, "claude"), "#!/bin/sh\nexit 1\n") // not needed

	setUp := func(t *testing.T, session string) *project {
		p := newProject(t, session, readyTicket())
		p.byHand(`sed -i.bak 's/^sandbox.*/&\nagent = "copilot"/' pickle.toml; rm pickle.toml.bak; rm -r .claude; mkdir -p .agents/skills/brine/resources; echo x > .agents/skills/brine/SKILL.md; echo x > .agents/skills/brine/resources/unattended.md`)
		return p
	}
	// refused checks that no session started and nothing was recorded.
	refused := func(p *project, change func(*Options), wants ...string) {
		p.t.Helper()
		before := p.git("rev-parse", "main")
		_, err := p.run(change)
		if err == nil {
			p.t.Fatal("want an error")
		}
		p.wantIn("the error", err.Error(), wants...)
		if strings.Contains(err.Error(), "--agent claude") {
			p.t.Errorf("advises Claude Code: %v", err)
		}
		if p.git("rev-parse", "main") != before {
			p.t.Error("something was recorded")
		}
		p.unlocked()
	}

	t.Run("to a certified pull request", func(t *testing.T) {
		p := setUp(t, cleanRun)
		report, err := p.run(nil)
		if err != nil {
			t.Fatal(err)
		}
		p.wantIn("the ticket", p.tickets()["T-001"].Text, "run: implement 1 done", "run: review 1 clean", "run: certify 1 clean", "run: certified "+p.tip())
		if len(report.Plan.Certified) != 1 {
			t.Errorf("plan: %+v", report.Plan)
		}
		p.unlocked()
	})
	t.Run("the skill is missing", func(t *testing.T) {
		p := setUp(t, cleanRun)
		p.byHand(`rm -r .agents`)
		refused(p, nil, ".agents/skills/brine/SKILL.md", "run pickle install and push it")
	})
	t.Run("the budget is too small", func(t *testing.T) {
		p := setUp(t, `touch "$(dirname "$origin")/started"; end stopped`)
		refused(p, func(o *Options) { o.Budget = 0.29 }, "--budget", "$0.30")
		if _, err := os.Stat(filepath.Join(p.dir, "started")); err == nil {
			t.Error("a session started")
		}
	})
	t.Run("a rate limit", func(t *testing.T) {
		p := setUp(t, `implement; save; printf '%s\n' '{"type":"assistant.message","data":{"content":"x"}}' '{"type":"session.error","data":{"errorType":"rate_limit","message":"slow down"}}' '{"type":"result","exitCode":1}'; exit 1`)
		refused(p, nil, "slow down")
		if text := p.tickets()["T-001"].Text; strings.Contains(text, "run:") {
			t.Errorf("an attempt was counted:\n%s", text)
		}
	})
}
