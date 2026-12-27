package run

import (
	"strings"
	"testing"

	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/ticket"
)

func history(bodies ...string) string {
	text := "## History\n\n"
	for _, b := range bodies {
		text += "- 2026-01-01 — " + b + "\n"
	}
	return text
}

func repeat(n int, body string) []string {
	var out []string
	for range n {
		out = append(out, body)
	}
	return out
}

func TestRecordRoundTrip(t *testing.T) {
	var lines []string
	for _, write := range []func(record) string{
		func(r record) string { return r.result("implement", "done", "abc") },
		func(r record) string { return r.failure("review", "bad\nthing → \x1b[31mhere") },
		func(r record) string { return r.result("implement", "sent back", "") },
		func(r record) string { return r.result("review", "clean", "def") },
	} {
		lines = append(lines, write(readRecord(flow.Default(), history(lines...))))
	}
	want := []string{
		"run: implement 1 done, leaves abc",
		"run: review failed, attempt 1: bad thing → [31mhere",
		"run: implement 2 sent back",
		"run: review 1 clean, leaves def",
	}
	if got := strings.Join(lines, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("lines:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
	r := readRecord(flow.Default(), history(lines...))
	if r.results["implement"] != 2 || r.failed["review"] != 1 || r.sentBack != 1 || r.cleanAt != "def" {
		t.Errorf("record = %+v", r)
	}
	if r = readRecord(flow.Default(), history(append(lines, "REWORK → IN REVIEW: fixed by hand")...)); r.cleanAt != "" || !r.byHand || r.leaves != "def" {
		t.Errorf("a clean review outlived a change by hand: %+v", r)
	}
	r = readRecord(flow.Default(), history(append(lines, `hold answered: "q" — yes`)...))
	if len(r.results)+len(r.failed)+r.sentBack != 0 || r.cleanAt != "" {
		t.Errorf("an answered hold did not reset the record: %+v", r)
	}
}

func TestLimits(t *testing.T) {
	for _, c := range []struct {
		action string
		line   string
		limit  int
		want   string
	}{
		{Refine, "run: refine failed, attempt 1: boom", maxFailed, "2 refine attempts failed, the last one: boom. Try again?"},
		{Validate, "run: review failed, attempt 1: boom", maxFailed, "2 review attempts failed"},
		{Refine, "run: implement 1 sent back", maxSentBack, "sent back at pickup 2 times, the last time: why it moved."},
		{Rework, "run: rework 1 done, leaves abc", maxRework, "3 rework rounds"},
		{Validate, "run: review 1 blocking, leaves abc", maxReview, "10 reviews"},
	} {
		moved := "IN REVIEW → REWORK: why it moved"
		at := readRecord(flow.Default(), history(append(repeat(c.limit, c.line), moved)...)).limit(c.action)
		if !strings.Contains(at, c.want) {
			t.Errorf("%s at its limit: %q, want %q", c.action, at, c.want)
		}
		if err := ticket.ValidateQuestion(at); err != nil {
			t.Errorf("%s: %v", c.action, err)
		}
		if below := readRecord(flow.Default(), history(repeat(c.limit-1, c.line)...)).limit(c.action); below != "" {
			t.Errorf("%s below its limit is held: %q", c.action, below)
		}
		answered := append(repeat(c.limit, c.line), `hold answered: "q" — yes`, c.line)
		if again := readRecord(flow.Default(), history(answered...)).limit(c.action); again != "" {
			t.Errorf("%s after an answer is held: %q", c.action, again)
		}
	}
	// A failure in one phase does not count in another.
	if q := readRecord(flow.Default(), history(repeat(2, "run: refine failed, attempt 1: x")...)).limit(Implement); q != "" {
		t.Errorf("implement held for refine's failures: %q", q)
	}
	long := "run: refine failed, attempt 1: " + strings.Repeat("é", 500)
	if err := ticket.ValidateQuestion(readRecord(flow.Default(), history(long, long)).limit(Refine)); err != nil {
		t.Error(err)
	}
}
