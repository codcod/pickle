package serve

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/codcod/pickle/internal/board"
	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/ticket"
)

// testDef is the flow definition every test in this package renders against —
// brine, since that is what every fixture below is written for.
var testDef = flow.Default()

// --- fixtures ---------------------------------------------------------------

func testCfg() *config.Config {
	return &config.Config{Projects: []config.Project{
		{Name: "demo", Path: ".", WIPInDevelopment: 1, WIPInReview: 1},
	}}
}

type fixture struct {
	dir, id, title, impact string
	depends, spawned       string
	family                 string // umbrella id, "" for none (T-059)
	history                []string
	body                   string
}

func (f fixture) text() string {
	dep, spawn := f.depends, f.spawned
	if dep == "" {
		dep = "[]"
	}
	if spawn == "" {
		spawn = "[]"
	}
	familyLine := ""
	if f.family != "" {
		familyLine = "family: " + f.family + "\n"
	}
	hist := strings.Join(f.history, "\n")
	// The Implementation Plan and Review sections below are filled in
	// (T-081) so a fixture landing in ANY status dir — not only 1-to-do —
	// satisfies the gate table's Blocking rows; without them, standardTree's
	// own 3-in-development fixture (T-004) would trip "board audit clean"
	// assertions across this file.
	return fmt.Sprintf(`---
id: %s
title: %s
project: demo
depends-on: %s
spawned-by: %s
%simpact: %s
complexity: medium
cost: M
---

# %s — %s

## Outcome

Fixture ticket; exercises serve rendering only, not T-083's check.

## Description

%s

## Implementation Plan

### 0. Feature branch (mandatory)

feat/demo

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

summary + suggested commit message

## Review

N1 | blocking | fixed the thing

## History

%s
`, f.id, f.title, dep, spawn, familyLine, f.impact, f.id, f.title, f.body, hist)
}

// newTree writes a fixture tickets/ tree plus a *rendered* BOARD.md.
//
// The board matters: audit.Audit (behind the health banner) compares BOARD.md to a
// fresh render, so a fixture without one reports a board error on every page and
// every "an audit error is shown" assertion would pass for the wrong reason.
func newTree(t *testing.T, fixtures ...fixture) string {
	t.Helper()
	root := t.TempDir()
	for _, s := range testDef.States() {
		dir := filepath.Join(root, "tickets", s.Dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		// T-040: an empty status dir with no .gitkeep now warns (predicts the
		// fresh-clone defect git not tracking empty dirs), which would otherwise
		// turn the health banner's "board audit clean" fixtures unclean.
		if err := os.WriteFile(filepath.Join(dir, ".gitkeep"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range fixtures {
		p := filepath.Join(root, "tickets", f.dir, f.id+"-slug.md")
		if err := os.WriteFile(p, []byte(f.text()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tickets, issues := ticket.LoadAll(testDef, root)
	if len(issues) > 0 {
		t.Fatalf("fixture load issues: %v", issues)
	}
	text := board.Render(testDef, tickets, testCfg(), time.Now().Format("2006-01-02"))
	if err := os.WriteFile(filepath.Join(root, "tickets", "BOARD.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// standardTree is the tree most tests use: a dependency pair, a spawned ticket, a
// dropped one with a reason, and a done one with a merge line.
func standardTree(t *testing.T) string {
	t.Helper()
	return newTree(t,
		fixture{dir: "1-to-do", id: "T-001", title: "low impact idea", impact: "low",
			history: []string{"- 2026-07-20 — created (TO DO). source: test"}},
		fixture{dir: "1-to-do", id: "T-002", title: "critical idea", impact: "critical",
			depends: "[T-004]", body: "## Sub-heading\n\n- a list item\n",
			history: []string{"- 2026-07-21 — created (TO DO). source: test"}},
		fixture{dir: "1-to-do", id: "T-003", title: "medium idea", impact: "medium",
			spawned: "[T-002]",
			history: []string{"- 2026-07-22 — created (TO DO). source: review of T-002"}},
		fixture{dir: "3-in-development", id: "T-004", title: "being built", impact: "high",
			history: []string{
				"- 2026-07-19 — created (TO DO). source: test",
				"- 2026-07-23 — TO DO → READY: plan complete",
				"- 2026-07-24 — READY → IN DEVELOPMENT: picked up",
			}},
		fixture{dir: "6-done", id: "T-005", title: "shipped", impact: "medium",
			history: []string{
				"- 2026-07-18 — created (TO DO). source: test",
				"- 2026-07-25 — IN REVIEW → DONE: review clean",
				"- 2026-07-26 — merged to main (abc1234)",
			}},
	)
}

func newHandler(t *testing.T, root string) http.Handler {
	t.Helper()
	h, err := Handler(Options{Root: root, Cfg: testCfg()})
	if err != nil {
		t.Fatalf("Handler: %v", err)
	}
	return h
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

// --- routes -----------------------------------------------------------------

func TestBoardPage(t *testing.T) {
	h := newHandler(t, standardTree(t))
	rec := get(t, h, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"T-001", "T-002", "T-003", "T-004", "T-005", "IN DEVELOPMENT", "TO DO", "demo"} {
		if !strings.Contains(body, want) {
			t.Errorf("GET / is missing %q", want)
		}
	}
	// TO DO is impact-ordered, exactly as BOARD.md renders it.
	if got := indexOrder(body, "T-002", "T-003", "T-001"); !got {
		t.Error("TO DO tickets are not in impact order (want T-002 critical, T-003 medium, T-001 low)")
	}
	// WIP badge for the one in-development ticket, at its limit of 1.
	if !strings.Contains(body, "1/1") {
		t.Error("board is missing the in-development WIP badge 1/1")
	}
	// A merged DONE ticket shows its merge line.
	if !strings.Contains(body, "merged to main (abc1234)") {
		t.Error("board is missing the DONE merge line")
	}
}

// TestBoardFilterBar: the child-project filter bar renders one button per child
// plus an All default, each child block is tagged with data-child, and the bar
// lives on the page but NOT in the polled fragment (so the selection survives the
// 5s swap — T-061).
func TestBoardFilterBar(t *testing.T) {
	h := newHandler(t, standardTree(t))
	body := get(t, h, "/").Body.String()

	for _, want := range []string{
		`class="filter-bar"`,
		`class="filter-btn is-active" data-child="all"`, // All, active by default
		`data-child="demo"`,                             // one button per registered child
		`class="child" data-child="demo"`,               // child blocks are tagged for filtering
	} {
		if !strings.Contains(body, want) {
			t.Errorf("board page is missing %q", want)
		}
	}

	// The bar must be outside #board: the fragment is what the 5s poll swaps in,
	// and if it carried the bar the swap would reset the active button.
	frag := get(t, h, "/fragments/board").Body.String()
	if strings.Contains(frag, "filter-bar") {
		t.Error("filter bar leaked into the polled fragment; it must live outside #board")
	}
	// But the fragment still carries the child blocks it filters.
	if !strings.Contains(frag, `data-child="demo"`) {
		t.Error("fragment dropped the data-child tag the filter needs")
	}
}

// TestBoardLaneLayout: T-104. The active states (READY, IN DEVELOPMENT, IN
// REVIEW, REWORK) render as four .lane columns, in lifecycle order, each
// tagged with its status slug; they sit inside one .child.lane-row per
// registered child-project. Every other state (TO DO, DONE, DROPPED) keeps
// rendering as a stacked .status section, unchanged from before this ticket.
func TestBoardLaneLayout(t *testing.T) {
	body := get(t, newHandler(t, standardTree(t)), "/").Body.String()

	for _, want := range []string{
		`class="child lane-row" data-child="demo"`,
		`class="lane" data-status="ready"`,
		`class="lane" data-status="in-development"`,
		`class="lane" data-status="in-review"`,
		`class="lane" data-status="rework"`,
		`class="status"`, // TO DO/DONE/DROPPED still render the old section shape
	} {
		if !strings.Contains(body, want) {
			t.Errorf("board page is missing %q", want)
		}
	}

	if !indexOrder(body, `data-status="ready"`, `data-status="in-development"`,
		`data-status="in-review"`, `data-status="rework"`) {
		t.Error("lanes are not in lifecycle order (want READY, IN DEVELOPMENT, IN REVIEW, REWORK left-to-right)")
	}

	// TO DO/DONE/DROPPED must not also render as lanes — they are not in
	// def.ActiveStates(), so exactly four .lane sections should exist.
	if n := strings.Count(body, `class="lane"`); n != 4 {
		t.Errorf("got %d .lane sections, want exactly 4 (one per active state)", n)
	}
	// T-004 (fixture's in-development ticket) renders as exactly one ticket row
	// — inside its lane, not duplicated into a stacked section too. Counting
	// data-search (set only on the row's own <li>) rather than the bare id
	// avoids double-counting T-002's "depends on T-004" edge link, which also
	// renders class="tid" href="/t/T-004".
	if n := strings.Count(body, `data-search="t-004`); n != 1 {
		t.Errorf(`got %d ticket rows for T-004, want exactly 1`, n)
	}
}

// TestBoardSearchMarkup: T-104. The search box lives outside #board (so it
// survives the 5s htmx swap, like the child filter already does — T-061), and
// every ticket row, in both the lanes and the stacked sections, carries a
// data-search attribute the client-side filter matches against.
func TestBoardSearchMarkup(t *testing.T) {
	h := newHandler(t, standardTree(t))

	page := get(t, h, "/").Body.String()
	if !strings.Contains(page, `id="board-search"`) {
		t.Error("board page is missing the search input")
	}
	if !strings.Contains(page, `data-search="t-004`) {
		t.Error("board page's T-004 row is missing a lowercased data-search attribute")
	}

	frag := get(t, h, "/fragments/board").Body.String()
	if strings.Contains(frag, `id="board-search"`) {
		t.Error("search input leaked into the polled fragment; it must live outside #board")
	}
	if !strings.Contains(frag, `data-search="t-004`) {
		t.Error("fragment dropped the data-search attribute the search box needs")
	}
}

// TestWIPBadgeHighlightedAtLimit: T-104 task 6, absorbing T-055 ("the board's
// at-limit WIP badge is never highlighted"). A child at its in-development
// limit must render the combined `count wip-full` class, and the served
// stylesheet must carry a rule that actually highlights that combination —
// .wip-full alone is declared before .count and loses the cascade.
func TestWIPBadgeHighlightedAtLimit(t *testing.T) {
	h := newHandler(t, standardTree(t)) // T-004 is demo's one in-development ticket, at its 1/1 limit
	body := get(t, h, "/").Body.String()
	if !strings.Contains(body, `class="count wip-full"`) {
		t.Errorf("board page does not mark the at-limit lane badge with both count and wip-full:\n%s", body)
	}

	css := get(t, h, "/static/styles.css").Body.String()
	if !strings.Contains(css, ".count.wip-full") {
		t.Error("stylesheet has no .count.wip-full rule; the at-limit badge cannot render as a warning")
	}
}

func TestTicketPage(t *testing.T) {
	h := newHandler(t, standardTree(t))
	rec := get(t, h, "/t/T-002")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /t/T-002 = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	// goldmark rendered the body's markdown.
	if !strings.Contains(body, "<h2") || !strings.Contains(body, "Sub-heading") {
		t.Error("ticket body markdown was not rendered to HTML")
	}
	if !strings.Contains(body, "<li>a list item</li>") {
		t.Error("ticket body list was not rendered")
	}
	// Forward edge (depends-on) as a link, and the frontmatter is not dumped as prose.
	if !strings.Contains(body, `href="/t/T-004"`) {
		t.Error("depends-on T-004 is not a link")
	}
	if strings.Contains(body, "complexity: medium") {
		t.Error("frontmatter block leaked into the rendered body (it should be stripped)")
	}
	// Reverse edges: T-003 was spawned by T-002.
	if !strings.Contains(body, `href="/t/T-003"`) {
		t.Error("reverse lineage edge (spawned T-003) is missing")
	}
}

func TestTicketPageReverseBlocksEdge(t *testing.T) {
	h := newHandler(t, standardTree(t))
	body := get(t, h, "/t/T-004").Body.String()
	// T-002 depends on T-004, so T-004 "blocks" T-002 — a fact no ticket file states.
	if !strings.Contains(body, "blocks") || !strings.Contains(body, `href="/t/T-002"`) {
		t.Error("T-004 page does not show that it blocks T-002")
	}
}

// TestTicketPageFamilyEdges: the umbrella's page lists its members (reverse edge,
// a fact no file states), and a member's page links its umbrella (T-059).
func TestTicketPageFamilyEdges(t *testing.T) {
	root := newTree(t,
		fixture{dir: "1-to-do", id: "T-001", title: "umbrella", impact: "high",
			history: []string{"- 2026-07-28 — created (TO DO). source: test"}},
		fixture{dir: "1-to-do", id: "T-002", title: "member", impact: "medium", family: "T-001",
			history: []string{"- 2026-07-28 — created (TO DO). source: test"}},
	)
	h := newHandler(t, root)

	umbrella := get(t, h, "/t/T-001").Body.String()
	if !strings.Contains(umbrella, "members") || !strings.Contains(umbrella, `href="/t/T-002"`) {
		t.Errorf("umbrella page does not list member T-002:\n%s", umbrella)
	}
	member := get(t, h, "/t/T-002").Body.String()
	if !strings.Contains(member, "family") || !strings.Contains(member, `href="/t/T-001"`) {
		t.Errorf("member page does not link umbrella T-001:\n%s", member)
	}
}

func TestActivityPage(t *testing.T) {
	h := newHandler(t, standardTree(t))
	rec := get(t, h, "/activity")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /activity = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	// Newest first: the 07-26 merge precedes the 07-18 creation.
	if !indexOrder(body, "2026-07-26", "2026-07-24", "2026-07-18") {
		t.Error("activity timeline is not newest-first")
	}
	if !strings.Contains(body, "merged to main (abc1234)") {
		t.Error("activity timeline dropped the merge line")
	}
	if !strings.Contains(body, "review of T-002") {
		t.Error("activity timeline dropped a created line's source")
	}
}

// TestMergeLineLinkification: T-089. A URL in a merge History line renders as a
// clickable anchor on the board, the ticket page, and the activity timeline —
// the three views that render History text as a plain, auto-escaped string
// rather than through the markdown renderer (which already autolinks via
// goldmark's GFM Linkify extension, covered by TestTicketPage's body assertions).
func TestMergeLineLinkification(t *testing.T) {
	root := newTree(t,
		fixture{dir: "6-done", id: "T-001", title: "shipped with a link", impact: "medium",
			history: []string{
				"- 2026-07-18 — created (TO DO). source: test",
				"- 2026-07-25 — IN REVIEW → DONE: review clean",
				"- 2026-07-26 — merged to main (MR !1, https://example.com/commit/abc123)",
			}},
	)
	h := newHandler(t, root)
	want := `<a href="https://example.com/commit/abc123" rel="noopener noreferrer" target="_blank">https://example.com/commit/abc123</a>`
	for _, path := range []string{"/", "/t/T-001", "/activity"} {
		body := get(t, h, path).Body.String()
		if !strings.Contains(body, want) {
			t.Errorf("%s did not linkify the merge line's URL:\n%s", path, body)
		}
	}
}

// TestMergeLineWithoutURLStaysPlain guards against linkifyURLs inventing an
// anchor where the plan never asked for one: a merge line with no URL (this
// repo's own convention today, and the pre-T-089 default) must render exactly
// as before — still escaped, no stray <a>.
func TestMergeLineWithoutURLStaysPlain(t *testing.T) {
	h := newHandler(t, standardTree(t))
	for _, path := range []string{"/", "/t/T-005", "/activity"} {
		body := get(t, h, path).Body.String()
		if !strings.Contains(body, "merged to main (abc1234)") {
			t.Errorf("%s: merge line without a URL should render unchanged", path)
		}
		if strings.Contains(body, `href="abc1234"`) {
			t.Errorf("%s: linkified a bare commit hash, not a URL", path)
		}
	}
}

// TestLinkifyURLsEscapesSurroundingText guards against linkifyURLs weakening
// TestEscapingIsTheTemplatesJob's guarantee: markup next to a URL in the same
// free-text line must still come out escaped, and trailing punctuation right
// after a URL must not be pulled into its href.
func TestLinkifyURLsEscapesSurroundingText(t *testing.T) {
	got := linkifyURLs(`<script>alert(1)</script> merged to main (MR !1, https://example.com/x/y),`)
	if strings.Contains(string(got), "<script>alert(1)</script>") {
		t.Errorf("linkifyURLs left raw markup unescaped: %s", got)
	}
	if !strings.Contains(string(got), "&lt;script&gt;") {
		t.Errorf("linkifyURLs did not escape surrounding text: %s", got)
	}
	if !strings.Contains(string(got), `<a href="https://example.com/x/y" rel="noopener noreferrer" target="_blank">https://example.com/x/y</a>),`) {
		t.Errorf("linkifyURLs pulled trailing punctuation into the href, or mis-rendered the anchor: %s", got)
	}
}

// TestLinkifyURLsHardenedEdgeCases: T-090. Each case guards one sharp edge
// found in T-089's review — an ampersand and an entity tail inside a URL (F1),
// a host-less URL (F4), two adjacent URLs (F5), and the ordinary single-URL
// case that must keep working once the matching algorithm changes to fix the
// other three. Every `want` also pins `rel="noopener noreferrer"` (F7).
func TestLinkifyURLsHardenedEdgeCases(t *testing.T) {
	for _, tc := range []struct {
		name, in, want string
	}{
		{
			name: "ampersand inside URL escapes in both href and text",
			in:   `https://x.com/a&b`,
			want: `<a href="https://x.com/a&amp;b" rel="noopener noreferrer" target="_blank">https://x.com/a&amp;b</a>`,
		},
		{
			name: "entity tail keeps its terminating semicolon",
			in:   `https://x.com/<script>`,
			want: `<a href="https://x.com/&lt;script&gt;" rel="noopener noreferrer" target="_blank">https://x.com/&lt;script&gt;</a>`,
		},
		{
			name: "host-less URL is not linkified",
			in:   `https://).`,
			want: `https://).`,
		},
		{
			name: "adjacent URLs do not collapse into one anchor",
			in:   `https://a.com/1,https://b.com/2`,
			want: `<a href="https://a.com/1" rel="noopener noreferrer" target="_blank">https://a.com/1</a>,<a href="https://b.com/2" rel="noopener noreferrer" target="_blank">https://b.com/2</a>`,
		},
		{
			name: "ordinary single URL still links",
			in:   `https://a.com`,
			want: `<a href="https://a.com" rel="noopener noreferrer" target="_blank">https://a.com</a>`,
		},
		{
			// F1 (review rework): a byte-widened unicode.IsSpace check stopped
			// the run scan mid-rune on any UTF-8 continuation byte satisfying
			// IsSpace (0x85, 0xA0), truncating the href and emitting invalid
			// UTF-8. à encodes to C3 A0; A0 alone would have split it.
			name: "multi-byte rune in the host survives intact",
			in:   `https://x.com/à/commit`,
			want: `<a href="https://x.com/à/commit" rel="noopener noreferrer" target="_blank">https://x.com/à/commit</a>`,
		},
		{
			// A literal NBSP (U+00A0, bytes C2 A0) must still delimit a run —
			// the fix must decode runes, not merely stop treating A0 as space.
			name: "NBSP after a URL still terminates the run",
			in:   "https://x.com/a\u00a0tail",
			want: `<a href="https://x.com/a" rel="noopener noreferrer" target="_blank">https://x.com/a</a>` + "\u00a0tail",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := string(linkifyURLs(tc.in))
			if got != tc.want {
				t.Errorf("linkifyURLs(%q) = %q, want %q", tc.in, got, tc.want)
			}
			if !utf8.ValidString(got) {
				t.Errorf("linkifyURLs(%q) produced invalid UTF-8: %q", tc.in, got)
			}
		})
	}
}

func TestFragmentsMatchPagesAndAreNotWholeDocuments(t *testing.T) {
	h := newHandler(t, standardTree(t))
	for _, tc := range []struct{ frag, page string }{
		{"/fragments/board", "/"},
		{"/fragments/activity", "/activity"},
	} {
		rec := get(t, h, tc.frag)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", tc.frag, rec.Code)
		}
		frag := rec.Body.String()
		if strings.Contains(frag, "<html") || strings.Contains(frag, "<!DOCTYPE") {
			t.Errorf("%s returned a whole document, not a fragment", tc.frag)
		}
		if !strings.Contains(frag, "hx-get="+`"`+tc.frag+`"`) {
			t.Errorf("%s does not re-arm its own polling", tc.frag)
		}
		// The fragment is the same block the page embeds: every id on the page's
		// fragment area must appear in the fragment too.
		for _, id := range []string{"T-001", "T-005"} {
			if !strings.Contains(frag, id) {
				t.Errorf("%s is missing %s (page and fragment have drifted)", tc.frag, id)
			}
		}
	}
}

func TestStaticAssetsAndHealthz(t *testing.T) {
	h := newHandler(t, standardTree(t))
	for _, tc := range []struct {
		path, wantSubstr string
	}{
		{"/static/styles.css", "--accent"},
		{"/static/htmx.min.js", "htmx"},
		{"/static/board-filter.js", "htmx:afterSwap"},
		{"/healthz", "ok"},
		// The color-scheme meta is what paints browser chrome correctly before
		// the stylesheet loads, and what survives it failing to load — so it
		// needs its own assertion, not just the stylesheet's.
		{"/", `name="color-scheme"`},
	} {
		rec := get(t, h, tc.path)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", tc.path, rec.Code)
			continue
		}
		if !strings.Contains(rec.Body.String(), tc.wantSubstr) {
			t.Errorf("GET %s does not contain %q", tc.path, tc.wantSubstr)
		}
	}
}

// --- stylesheet palettes (T-054) --------------------------------------------

// cssComment matches a /* … */ comment. Every scan below runs on a
// comment-stripped copy: a comment naming the media query, or one containing a
// brace or a "--foo:" token, otherwise steers the extraction and makes this
// test report confident nonsense. The file's own header comment already
// discusses theming, so this is not hypothetical.
var cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)

// cssVarDecl matches a custom-property declaration, capturing the name and the
// value up to the terminating ";" or "}". Custom properties are case-sensitive
// and uppercase is legal, so the name class is not lowercase-only.
var cssVarDecl = regexp.MustCompile(`(--[A-Za-z0-9_-]+)\s*:\s*([^;}]*)`)

// lightMedia matches the light palette's query without pinning its formatting:
// "@media(prefers-color-scheme:light)" and "@media screen and (…)" are both
// legitimate CSS and must not read as "there is no light palette".
var lightMedia = regexp.MustCompile(`@media[^{]*prefers-color-scheme\s*:\s*light`)

// colorSchemeDecl captures a color-scheme value, up to ";" or the end of its
// block — so a value may legally omit its final semicolon.
var colorSchemeDecl = regexp.MustCompile(`color-scheme\s*:\s*([^;}]+)`)

// cssVars maps every custom property declared in a region to its value.
func cssVars(region string) map[string]string {
	out := map[string]string{}
	for _, m := range cssVarDecl.FindAllStringSubmatch(region, -1) {
		out[m[1]] = strings.TrimSpace(m[2])
	}
	return out
}

// braceBlock returns the text between the first "{" at or after start and its
// matching "}", counting nesting: the light palette wraps a :root block, so a
// scan to the first "}" would stop one level too early. Callers must pass
// comment-stripped CSS. A brace inside a string value (`content: "}"`) would
// still fool it; this stylesheet has no content property, and a CSS parser
// would be a disproportionate dependency for one hand-written sheet.
func braceBlock(s string, start int) string {
	open := strings.Index(s[start:], "{")
	if open < 0 {
		return ""
	}
	open += start
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return s[open+1 : i]
			}
		}
	}
	return ""
}

// rootBlocksAtDepth returns the bodies of every ":root" rule sitting at the
// given brace depth in comment-stripped CSS. Depth is what separates a top-level
// palette (depth 0) from one nested in an at-rule (depth 1), so the caller can
// ask precisely for the one it means.
func rootBlocksAtDepth(css string, want int) []string {
	var out []string
	depth := 0
	for i := 0; i < len(css); i++ {
		switch css[i] {
		case '{':
			depth++
		case '}':
			depth--
		case ':':
			if depth == want && strings.HasPrefix(css[i:], ":root") {
				if body := braceBlock(css, i); body != "" {
					out = append(out, body)
				}
			}
		}
	}
	return out
}

// TestStylesheetServesBothPalettes is T-054's regression guard. There is no
// browser here, so it asserts what can be checked mechanically and would
// plausibly break: that the served sheet carries a light palette behind
// prefers-color-scheme, that color-scheme is declared in step with it, and that
// neither palette has drifted a variable the other lacks.
func TestStylesheetServesBothPalettes(t *testing.T) {
	rec := get(t, newHandler(t, standardTree(t)), "/static/styles.css")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /static/styles.css = %d, want 200", rec.Code)
	}
	css := cssComment.ReplaceAllString(rec.Body.String(), " ")

	loc := lightMedia.FindStringIndex(css)
	if loc == nil {
		t.Fatal("stylesheet declares no prefers-color-scheme: light block — the dashboard is hardcoded to one palette")
	}
	light := braceBlock(css, loc[1])
	if light == "" {
		t.Fatal("the light palette's @media block is unterminated")
	}
	// The base palette is every *top-level* :root block — plural, and not merely
	// "the text before the light query": a :root added after it would otherwise
	// escape the parity check while still winning the cascade. Depth-0 only, so a
	// :root scoped to some other at-rule (@media print, say) is correctly ignored
	// rather than demanding a light-mode counterpart.
	base := strings.Join(rootBlocksAtDepth(css, 0), "\n")
	if base == "" {
		t.Fatal("stylesheet declares no top-level :root block")
	}
	// The light palette must target :root too: a block styling something else
	// would leave the variables at their dark values everywhere that matters.
	if !strings.Contains(light, ":root") {
		t.Error("the light @media block does not target :root, so it overrides nothing document-wide")
	}

	// color-scheme must track the palette exactly. An exact-value comparison is
	// the point: "dark light" would let the browser paint dark chrome under the
	// light palette, which is what decision 2 forbids.
	for _, tc := range []struct{ region, want, where string }{
		{base, "dark", ":root"},
		{light, "light", "the light @media block"},
	} {
		m := colorSchemeDecl.FindStringSubmatch(tc.region)
		switch {
		case m == nil:
			t.Errorf("%s declares no color-scheme — browser-painted chrome (scrollbars, the <details> marker) will not match the palette", tc.where)
		case strings.TrimSpace(m[1]) != tc.want:
			t.Errorf("%s declares color-scheme: %q, want exactly %q — a two-value list lets the browser paint the wrong scheme's chrome",
				tc.where, strings.TrimSpace(m[1]), tc.want)
		}
	}

	// Parity: --mono is a font stack, not a colour, and is deliberately declared
	// once. Every other variable must exist in both palettes.
	baseVars, lightVars := cssVars(base), cssVars(light)
	delete(baseVars, "--mono")
	for name := range baseVars {
		if _, ok := lightVars[name]; !ok {
			t.Errorf("%s is declared in :root but not in the light palette — light mode will inherit a dark value", name)
		}
	}
	for name := range lightVars {
		if name == "--mono" {
			t.Error("--mono is a font stack, not a colour; it should not be overridden per palette")
			continue
		}
		if _, ok := baseVars[name]; !ok {
			t.Errorf("%s is declared only in the light palette — it has no dark-mode value at all", name)
		}
	}

	// A light palette that merely repeats the dark values is not a light
	// palette. --bg is the page itself: if that matches, nothing was re-authored.
	if baseVars["--bg"] != "" && baseVars["--bg"] == lightVars["--bg"] {
		t.Errorf("both palettes set --bg to %s — the light block is a copy, not a light palette", baseVars["--bg"])
	}
}

func TestNotFoundAndMethodGuards(t *testing.T) {
	h := newHandler(t, standardTree(t))
	cases := []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/t/T-999", http.StatusNotFound},    // well-formed but unknown
		{http.MethodGet, "/t/nonsense", http.StatusNotFound}, // not an id shape
		{http.MethodGet, "/nope", http.StatusNotFound},       // "GET /" is a catch-all pattern
		{http.MethodGet, "/favicon.ico", http.StatusNotFound},
		{http.MethodPost, "/", http.StatusMethodNotAllowed},
		{http.MethodPut, "/t/T-001", http.StatusMethodNotAllowed},
		{http.MethodDelete, "/activity", http.StatusMethodNotAllowed},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != c.want {
			t.Errorf("%s %s = %d, want %d", c.method, c.path, rec.Code, c.want)
		}
	}
}

// --- health banner ----------------------------------------------------------

func TestHealthBannerReportsAuditErrors(t *testing.T) {
	root := newTree(t, fixture{dir: "1-to-do", id: "T-001", title: "bad grade", impact: "spicy",
		history: []string{"- 2026-07-20 — created (TO DO). source: test"}})
	body := get(t, newHandler(t, root), "/").Body.String()
	if !strings.Contains(body, "illegal impact value") {
		t.Errorf("health banner does not report the specific audit error\n%s", body)
	}
}

func TestHealthBannerIsCleanForACleanTree(t *testing.T) {
	body := get(t, newHandler(t, standardTree(t)), "/").Body.String()
	if !strings.Contains(body, "board audit clean") {
		t.Errorf("health banner is not clean for a clean fixture — the banner does not discriminate\n%s", body)
	}
	if strings.Contains(body, "BOARD.md is stale") {
		t.Error("fixture board was reported stale; newTree must render BOARD.md")
	}
}

// --- guarantees -------------------------------------------------------------

// TestServeNeverWrites is decision 1's proof: hit every route, then assert the
// tree is byte-for-byte what it was, with no file added or removed.
func TestServeNeverWrites(t *testing.T) {
	root := standardTree(t)
	h, err := Handler(Options{Root: root, Cfg: testCfg(), Local: true})
	if err != nil {
		t.Fatalf("Handler: %v", err)
	}
	before := snapshot(t, root)

	for _, p := range []string{
		"/", "/activity", "/t/T-001", "/t/T-002", "/t/T-004", "/t/T-005", "/t/T-999",
		"/nope", "/fragments/board", "/fragments/activity", "/healthz",
		"/static/styles.css", "/static/htmx.min.js", "/where/T", "/where/nope",
	} {
		get(t, h, p)
	}
	// Non-GET verbs too: the mux must reject them without a handler ever running.
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(m, "/", nil))
	}

	after := snapshot(t, root)
	if len(before) != len(after) {
		t.Fatalf("file count changed: %d → %d", len(before), len(after))
	}
	for path, sum := range before {
		got, ok := after[path]
		if !ok {
			t.Errorf("%s disappeared", path)
			continue
		}
		if got != sum {
			t.Errorf("%s was modified — serve must be read-only", path)
		}
	}
}

// snapshot maps every file under root to a hash of its contents.
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		out[rel] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	return out
}

// TestEscapingIsTheTemplatesJob guards decision 4: the board's markdown-table
// sanitisation (pipes → ¦, the 120-rune cap) is not applied to HTML, so the
// escaping has to be real.
func TestEscapingIsTheTemplatesJob(t *testing.T) {
	long := strings.Repeat("x", 200)
	root := newTree(t, fixture{
		dir: "1-to-do", id: "T-001",
		title:   `<script>alert(1)</script> pipe | and ` + long,
		impact:  "high",
		history: []string{"- 2026-07-20 — created (TO DO). source: test"},
	})
	for _, path := range []string{"/", "/t/T-001"} {
		body := get(t, newHandler(t, root), path).Body.String()
		if strings.Contains(body, "<script>alert(1)</script>") {
			t.Errorf("%s emitted a raw <script> from a ticket title", path)
		}
		if !strings.Contains(body, "&lt;script&gt;") {
			t.Errorf("%s did not escape the title's markup", path)
		}
		if strings.Contains(body, "¦") {
			t.Errorf("%s applied the board's pipe substitution to HTML", path)
		}
		if !strings.Contains(body, long) {
			t.Errorf("%s truncated a long title; the 120-rune cap is a markdown-table rule only", path)
		}
	}
}

func TestMarkdownDoesNotRenderRawHTML(t *testing.T) {
	root := newTree(t, fixture{
		dir: "1-to-do", id: "T-001", title: "raw html body", impact: "low",
		body:    "<img src=x onerror=alert(1)>\n",
		history: []string{"- 2026-07-20 — created (TO DO). source: test"},
	})
	body := get(t, newHandler(t, root), "/t/T-001").Body.String()
	if strings.Contains(body, "onerror=alert(1)") && !strings.Contains(body, "&lt;img") {
		t.Error("goldmark rendered raw HTML from a ticket body (WithUnsafe must stay off)")
	}
}

func TestActivityCapReportsTruncation(t *testing.T) {
	var fixtures []fixture
	for i := 1; i <= 60; i++ {
		var hist []string
		for d := 1; d <= 5; d++ {
			hist = append(hist, fmt.Sprintf("- 2026-07-%02d — created (TO DO). source: test %d", d, d))
		}
		fixtures = append(fixtures, fixture{
			dir: "1-to-do", id: fmt.Sprintf("T-%03d", i), title: fmt.Sprintf("t %d", i),
			impact: "low", history: hist,
		})
	}
	root := newTree(t, fixtures...)
	tickets, _ := ticket.LoadAll(testDef, root)
	view := buildActivity(testDef, tickets, "")
	if view.Total != 300 {
		t.Errorf("Total = %d, want 300", view.Total)
	}
	if len(view.Events) != activityCap || !view.Truncated {
		t.Errorf("got %d events (truncated=%v), want %d and truncated", len(view.Events), view.Truncated, activityCap)
	}
	body := get(t, newHandler(t, root), "/activity").Body.String()
	if !strings.Contains(body, "most recent") {
		t.Error("activity page does not say it is truncated")
	}
}

// --- rick artifacts (T-077) --------------------------------------------------

// testRickCfg is testCfg with the sole project opted into rick interop.
func testRickCfg() *config.Config {
	return &config.Config{Projects: []config.Project{
		{Name: "demo", Path: ".", WIPInDevelopment: 1, WIPInReview: 1, Rick: true},
	}}
}

// newRickTree is newTree's rick-enabled counterpart: same fixture-tree/BOARD.md
// shape, rendered against testRickCfg() instead of testCfg() so the health
// banner's own audit (which re-renders BOARD.md from the same cfg it is given)
// stays agreeing with the tree.
func newRickTree(t *testing.T, fixtures ...fixture) string {
	t.Helper()
	root := t.TempDir()
	for _, s := range testDef.States() {
		dir := filepath.Join(root, "tickets", s.Dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".gitkeep"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range fixtures {
		p := filepath.Join(root, "tickets", f.dir, f.id+"-slug.md")
		if err := os.WriteFile(p, []byte(f.text()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tickets, issues := ticket.LoadAll(testDef, root)
	if len(issues) > 0 {
		t.Fatalf("fixture load issues: %v", issues)
	}
	text := board.Render(testDef, tickets, testRickCfg(), time.Now().Format("2006-01-02"))
	if err := os.WriteFile(filepath.Join(root, "tickets", "BOARD.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func newRickHandler(t *testing.T, root string) http.Handler {
	t.Helper()
	h, err := Handler(Options{Root: root, Cfg: testRickCfg()})
	if err != nil {
		t.Fatalf("Handler: %v", err)
	}
	return h
}

// rickFixtureJSON reports two `solution-design` instances for T-001: an
// older approved one and a newer draft one — the newer wins the
// effective-instance tie-break (filename date descending) while not being
// approved, so it is both Duplicate and Mismatch.
const rickFixtureJSON = `{
  "schemaVersion": 2,
  "workflow": {
    "tickets": [
      {
        "id": "T-001",
        "artifacts": [
          {"path": "docs/specs/T-001/solution-design-2026-06-10-x.md", "kind": "solution-design", "status": "approved", "date": "2026-06-10"},
          {"path": "docs/specs/T-001/solution-design-2026-06-14-x.md", "kind": "solution-design", "status": "draft", "date": "2026-06-14"}
        ]
      }
    ]
  }
}`

// stubRickHTTP writes a fake `rick` answering `status --json` with
// rickFixtureJSON, and puts dir first on PATH (mirrors internal/rickstatus's
// own test helpers; this package keeps its own copy per that package's
// convention).
func stubRickHTTP(t *testing.T, dir string) {
	t.Helper()
	body := "#!/bin/sh\ncat <<'RICKEOF'\n" + rickFixtureJSON + "\nRICKEOF\n"
	if err := os.WriteFile(filepath.Join(dir, "rick"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// rickHTTPTestTree builds a rick-enabled tree with one ticket (T-001) and
// writes the two artifact files rickFixtureJSON names, the newer one
// carrying a raw-HTML body — reused by both the ticket-page and the
// /specs/{key}/{name} route assertions below.
func rickHTTPTestTree(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	stubRickHTTP(t, bin)

	root := newRickTree(t, fixture{dir: "1-to-do", id: "T-001", title: "has artifacts", impact: "low",
		history: []string{"- 2026-07-20 — created (TO DO). source: test"}})

	specs := filepath.Join(root, "docs", "specs", "T-001")
	if err := os.MkdirAll(specs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(specs, "solution-design-2026-06-10-x.md"), []byte("# approved design\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(specs, "solution-design-2026-06-14-x.md"), []byte("<img src=x onerror=alert(1)>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// TestTicketPageShowsRickArtifactsAndOneMismatchWarning covers item 2 of
// T-077's acceptance test: both artifacts render with their badges, and the
// warning appears exactly once — on the effective (newer, non-approved)
// instance — not once per artifact in the duplicate kind.
func TestTicketPageShowsRickArtifactsAndOneMismatchWarning(t *testing.T) {
	root := rickHTTPTestTree(t)
	body := get(t, newRickHandler(t, root), "/t/T-001").Body.String()

	for _, want := range []string{
		"solution-design-2026-06-10-x.md", "solution-design-2026-06-14-x.md",
		"rick-status-approved", "rick-status-draft",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("ticket page missing %q:\n%s", want, body)
		}
	}
	if n := strings.Count(body, "rick-mismatch"); n != 1 {
		t.Errorf("rick-mismatch warning appears %d times, want exactly 1:\n%s", n, body)
	}
	if strings.Contains(body, "rick-dup") {
		t.Error("both a duplicate and a mismatch warning rendered for the same kind; want only the mismatch")
	}
}

// TestArtifactRouteRendersEscapedMarkdown: item 2's GET /specs/{key}/{name}
// case, reusing TestMarkdownDoesNotRenderRawHTML's escaping assertion
// against this route too (decision 8).
func TestArtifactRouteRendersEscapedMarkdown(t *testing.T) {
	root := rickHTTPTestTree(t)
	body := get(t, newRickHandler(t, root), "/specs/T-001/solution-design-2026-06-14-x.md").Body.String()
	if strings.Contains(body, "onerror=alert(1)") && !strings.Contains(body, "&lt;img") {
		t.Error("goldmark rendered raw HTML from an artifact body (WithUnsafe must stay off)")
	}
}

// TestArtifactRouteNonWhitelistedNameIs404: a name rick did not report is
// never servable, even under a valid ticket id (decision 2).
func TestArtifactRouteNonWhitelistedNameIs404(t *testing.T) {
	root := rickHTTPTestTree(t)
	rec := get(t, newRickHandler(t, root), "/specs/T-001/does-not-exist.md")
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET /specs/T-001/does-not-exist.md = %d, want 404", rec.Code)
	}
}

// TestTicketPageNonRickProjectShowsNoArtifacts: fail-open passthrough from
// T-076 — a project that never opted in renders its ticket page with zero
// artifacts and no error.
func TestTicketPageNonRickProjectShowsNoArtifacts(t *testing.T) {
	body := get(t, newHandler(t, standardTree(t)), "/t/T-001").Body.String()
	if strings.Contains(body, "rick-badge") || strings.Contains(body, "artifacts") {
		t.Errorf("ticket page for a non-rick project rendered rick chrome:\n%s", body)
	}
}

// TestArtifactRouteIsGetOnly mirrors TestMultiHandlerRoutesArePrefixed's
// shape: the route is registered GET-only in both the classic mux and
// MultiHandler's per-root mux (decision 1).
func TestArtifactRouteIsGetOnly(t *testing.T) {
	root := rickHTTPTestTree(t)

	rec := httptest.NewRecorder()
	newRickHandler(t, root).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/specs/T-001/solution-design-2026-06-14-x.md", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /specs/T-001/... under classic Handler = %d, want 405", rec.Code)
	}

	mh, err := MultiHandler([]NamedRoot{{Slug: "a", Options: Options{Root: root, Cfg: testRickCfg()}}}, false, nil)
	if err != nil {
		t.Fatalf("MultiHandler: %v", err)
	}
	recMulti := httptest.NewRecorder()
	mh.ServeHTTP(recMulti, httptest.NewRequest(http.MethodPost, "/p/a/specs/T-001/solution-design-2026-06-14-x.md", nil))
	if recMulti.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /p/a/specs/T-001/... under MultiHandler = %d, want 405", recMulti.Code)
	}
}

// --- end to end -------------------------------------------------------------

// TestServeOnRealListener exercises the actual server: bind port 0 (never a fixed
// port), serve, request, then cancel and require a clean return.
func TestServeOnRealListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() { errCh <- Serve(ctx, ln, Options{Root: standardTree(t), Cfg: testCfg()}) }()

	base := "http://" + ln.Addr().String()
	var body string
	for i := 0; i < 50; i++ {
		resp, err := http.Get(base + "/healthz") //nolint:noctx // local test request
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			body = string(b)
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if strings.TrimSpace(body) != "ok" {
		t.Fatalf("/healthz body = %q, want ok", body)
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Errorf("Serve returned %v, want nil after context cancellation", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("Serve did not return after the context was cancelled")
	}
}

func TestHandlerRejectsNilConfig(t *testing.T) {
	if _, err := Handler(Options{Root: t.TempDir()}); err == nil {
		t.Error("Handler(nil cfg) = nil error, want a startup error")
	}
}

// --- multi-root (T-127) ------------------------------------------------------

// TestClassicModeUnaffected pins T-127 decision 2: plain Handler (BasePath and
// Peers left at their zero value) must render byte-identical HTML to the
// pre-T-127 baseline for every route that gained a {{.BasePath}} prefix. This
// is the regression guard for someone who never passes --dir.
func TestClassicModeUnaffected(t *testing.T) {
	h := newHandler(t, standardTree(t))
	for _, path := range []string{"/", "/t/T-002", "/activity"} {
		body := get(t, h, path).Body.String()
		for _, unwanted := range []string{`href="/p/`, `hx-get="/p/`} {
			if strings.Contains(body, unwanted) {
				t.Errorf("GET %s contains %q in classic mode", path, unwanted)
			}
		}
		// The links a classic-mode single-root page has always emitted must still
		// be bare, not empty-prefixed ("{{.BasePath}}" resolving to "" must yield
		// exactly "/t/...", never "//t/..." or similar).
		if strings.Contains(body, `href="//`) || strings.Contains(body, `hx-get="//`) {
			t.Errorf("GET %s has a doubled-slash link, BasePath is not empty in classic mode", path)
		}
	}
}

// twoRoots builds two independent fixture trees and wires them into
// MultiHandler under fixed slugs — the shape every multi-root test below
// starts from.
func twoRoots(t *testing.T) (h http.Handler, rootA, rootB string) {
	t.Helper()
	rootA = standardTree(t)
	rootB = newTree(t,
		fixture{dir: "1-to-do", id: "T-001", title: "root b own idea", impact: "low",
			history: []string{"- 2026-07-20 — created (TO DO). source: test"}},
	)
	h, err := MultiHandler([]NamedRoot{
		{Slug: "a", Options: Options{Root: rootA, Cfg: testCfg()}},
		{Slug: "b", Options: Options{Root: rootB, Cfg: testCfg()}},
	}, false, nil)
	if err != nil {
		t.Fatalf("MultiHandler: %v", err)
	}
	return h, rootA, rootB
}

// TestMultiHandlerRoutesArePrefixed is the id-collision regression the
// Description names: both fixture roots have their own T-001, and each must
// resolve to *its own* ticket under its own "/p/{slug}/" namespace rather than
// colliding or leaking into the other.
func TestMultiHandlerRoutesArePrefixed(t *testing.T) {
	h, _, _ := twoRoots(t)

	recA := get(t, h, "/p/a/")
	if recA.Code != http.StatusOK || !strings.Contains(recA.Body.String(), "low impact idea") {
		t.Errorf("GET /p/a/ = %d, want 200 containing root a's own T-001 title", recA.Code)
	}
	recB := get(t, h, "/p/b/")
	if recB.Code != http.StatusOK || !strings.Contains(recB.Body.String(), "root b own idea") {
		t.Errorf("GET /p/b/ = %d, want 200 containing root b's own T-001 title", recB.Code)
	}
	// The defining case: T-001 exists in both roots, and each namespace's page
	// must show only its own T-001's title, never the other's.
	if strings.Contains(recA.Body.String(), "root b own idea") {
		t.Error("GET /p/a/ leaks root b's T-001 title")
	}
	if strings.Contains(recB.Body.String(), "low impact idea") {
		t.Error("GET /p/b/ leaks root a's T-001 title")
	}

	ticketA := get(t, h, "/p/a/t/T-001")
	if ticketA.Code != http.StatusOK || !strings.Contains(ticketA.Body.String(), "low impact idea") {
		t.Errorf("GET /p/a/t/T-001 = %d, want 200 for root a's own T-001", ticketA.Code)
	}
	ticketB := get(t, h, "/p/b/t/T-001")
	if ticketB.Code != http.StatusOK || !strings.Contains(ticketB.Body.String(), "root b own idea") {
		t.Errorf("GET /p/b/t/T-001 = %d, want 200 for root b's own T-001", ticketB.Code)
	}

	// Internal links stay inside their own namespace.
	if !strings.Contains(ticketA.Body.String(), `href="/p/a/`) {
		t.Error("root a's ticket page has no /p/a/-prefixed link")
	}
	if strings.Contains(ticketA.Body.String(), `href="/p/b/t/`) {
		t.Error("root a's ticket page links into root b's namespace")
	}

	// The switcher reaches the other namespace.
	if !strings.Contains(ticketA.Body.String(), `href="/p/b/"`) {
		t.Error("root a's page has no switcher link to /p/b/")
	}
}

// TestSwitcherLinksAreSeparated: switcher names must not run together as page
// text ("bc") — CSS spacing alone leaves copy/paste and screen readers broken.
func TestSwitcherLinksAreSeparated(t *testing.T) {
	// Only slugs must be unique, so all three can share one fixture tree.
	opts := Options{Root: standardTree(t), Cfg: testCfg()}
	h, err := MultiHandler([]NamedRoot{{Slug: "a", Options: opts}, {Slug: "b", Options: opts}, {Slug: "c", Options: opts}}, false, nil)
	if err != nil {
		t.Fatalf("MultiHandler: %v", err)
	}
	_, nav, _ := strings.Cut(get(t, h, "/p/a/").Body.String(), `<nav class="switcher"`)
	nav, _, _ = strings.Cut(nav, "</nav>")
	if !strings.Contains(nav, `href="/p/b/"`) || !strings.Contains(nav, `href="/p/c/"`) {
		t.Fatalf("switcher missing peer links: %q", nav)
	}
	if strings.Contains(nav, "</a><a") {
		t.Errorf("switcher links run together: %q", nav)
	}
}

// TestMultiHandlerIndexListsEveryRoot: "/" in named-roots mode is the index,
// not any one project's board.
func TestMultiHandlerIndexListsEveryRoot(t *testing.T) {
	h, _, _ := twoRoots(t)
	rec := get(t, h, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{`href="/p/a/"`, `href="/p/b/"`, "tickets"} {
		if !strings.Contains(body, want) {
			t.Errorf("GET / (index) is missing %q", want)
		}
	}
	// The index is not a board: it must not render either root's tickets
	// directly (that would be aggregation, decision 6/7 rules out).
	if strings.Contains(body, "low impact idea") || strings.Contains(body, "root b own idea") {
		t.Error("the index page renders ticket content directly instead of linking to each board")
	}
}

// TestMultiHandlerIndexNeverFabricatesCleanHealth is the T-127 review's F2
// regression guard. The index page has no single project's health to report
// (page.Health is left at its zero value there), and HealthView{}.OK() reads
// as true, so rendering the shared "health" block unconditionally shipped a
// fabricated top-level "board audit clean" banner directly above a project
// row correctly reporting a real error — the two contradicted each other on
// the same page. The banner must be absent on the index entirely (it is
// per-project chrome, not global chrome — the per-project row already carries
// the real count), while an ordinary per-project board page must keep it.
func TestMultiHandlerIndexNeverFabricatesCleanHealth(t *testing.T) {
	bad := newTree(t, fixture{dir: "1-to-do", id: "T-001", title: "bad grade", impact: "spicy",
		history: []string{"- 2026-07-20 — created (TO DO). source: test"}})
	h, err := MultiHandler([]NamedRoot{{Slug: "broken", Options: Options{Root: bad, Cfg: testCfg()}}}, false, nil)
	if err != nil {
		t.Fatalf("MultiHandler: %v", err)
	}

	body := get(t, h, "/").Body.String()
	if strings.Contains(body, "health-ok") || strings.Contains(body, "board audit clean") {
		t.Errorf("GET / (index) still renders a fabricated clean health banner:\n%s", body)
	}
	if !strings.Contains(body, "1 audit error(s)") {
		t.Error("GET / (index) lost the real per-project error count it must still show")
	}

	// The per-project board page for the same root is unaffected: it still
	// reports its own real health, not the index's absence of one.
	boardBody := get(t, h, "/p/broken/").Body.String()
	if !strings.Contains(boardBody, "illegal impact value") {
		t.Error("GET /p/broken/ lost its own health banner detail")
	}

	// Classic mode (a plain Handler, not behind MultiHandler) must keep the
	// banner — this fix scopes to the index page, not to health reporting
	// generally.
	classicBody := get(t, newHandler(t, standardTree(t)), "/").Body.String()
	if !strings.Contains(classicBody, "board audit clean") {
		t.Error("classic mode board page lost its health banner")
	}
}

// TestMultiHandlerDuplicateSlugRejected: two roots resolving to the same slug
// is a startup error, never a silent overwrite (decision 5).
func TestMultiHandlerDuplicateSlugRejected(t *testing.T) {
	_, err := MultiHandler([]NamedRoot{
		{Slug: "dup", Options: Options{Root: standardTree(t), Cfg: testCfg()}},
		{Slug: "dup", Options: Options{Root: standardTree(t), Cfg: testCfg()}},
	}, false, nil)
	if err == nil {
		t.Fatal("MultiHandler with duplicate slugs = nil error, want one")
	}
	if !strings.Contains(err.Error(), "dup") {
		t.Errorf("MultiHandler error %q does not name the duplicate slug", err)
	}
}

// TestMultiHandlerSharesStaticAndHealthzUnprefixed: decision 6 — static
// assets and the top-level healthz probe are shared, unprefixed, once, not
// duplicated per root.
func TestMultiHandlerSharesStaticAndHealthzUnprefixed(t *testing.T) {
	h, _, _ := twoRoots(t)
	for _, tc := range []struct{ path, wantSubstr string }{
		{"/static/styles.css", "--accent"},
		{"/healthz", "ok"},
	} {
		rec := get(t, h, tc.path)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", tc.path, rec.Code)
			continue
		}
		if !strings.Contains(rec.Body.String(), tc.wantSubstr) {
			t.Errorf("GET %s does not contain %q", tc.path, tc.wantSubstr)
		}
	}
}

// TestServeMultiOnRealListener is ServeMulti's TestServeOnRealListener
// counterpart: bind port 0, serve two roots, request the shared /healthz and
// one root's board, then cancel and require a clean return.
func TestServeMultiOnRealListener(t *testing.T) {
	rootA := standardTree(t)
	rootB := standardTree(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	roots := []NamedRoot{
		{Slug: "a", Options: Options{Root: rootA, Cfg: testCfg()}},
		{Slug: "b", Options: Options{Root: rootB, Cfg: testCfg()}},
	}
	errCh := make(chan error, 1)
	go func() { errCh <- ServeMulti(ctx, ln, roots, nil) }()

	base := "http://" + ln.Addr().String()
	var body string
	for i := 0; i < 50; i++ {
		resp, err := http.Get(base + "/p/a/healthz") //nolint:noctx // local test request
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			body = string(b)
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if strings.TrimSpace(body) != "ok" {
		t.Fatalf("/p/a/healthz body = %q, want ok", body)
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Errorf("ServeMulti returned %v, want nil after context cancellation", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("ServeMulti did not return after the context was cancelled")
	}
}

// --- helpers ----------------------------------------------------------------

// indexOrder reports whether the substrings appear in the given order.
func indexOrder(body string, subs ...string) bool {
	prev := -1
	for _, s := range subs {
		i := strings.Index(body, s)
		if i < 0 || i < prev {
			return false
		}
		prev = i
	}
	return true
}

// TestDoneAndDroppedIDsAreMarked: T-142. Every mention of a DONE ticket's id is
// struck through and a DROPPED one dimmed — idlist links, the ticket page's own
// id, activity text and rendered bodies — while open ids, shape-alikes (UTF-8)
// and code spans stay plain, and a DONE-section row's own id is not styled.
func TestDoneAndDroppedIDsAreMarked(t *testing.T) {
	root := newTree(t,
		fixture{dir: "6-done", id: "T-001", title: "shipped", impact: "low",
			history: []string{"- 2026-07-20 — created (TO DO). source: test"}},
		fixture{dir: "7-dropped", id: "T-002", title: "abandoned", impact: "low",
			history: []string{"- 2026-07-20 — created (TO DO). source: test"}},
		fixture{dir: "1-to-do", id: "T-003", title: "citer", impact: "low",
			depends: "[T-001, T-002]", family: "T-001",
			body: "see T-001, T-002, T-003 and UTF-8; `T-001` in code\nnext line T-001\nafter\n\n" +
				"not cited: http://localhost:8080/t/T-001 feat/T-001-slug snake_T-001",
			history: []string{"- 2026-07-21 — created (TO DO). source: superseded by T-001"}},
	)
	h := newHandler(t, root)
	done := `<span class="tid-ref is-done" title="done">T-001</span>`
	dropped := `<span class="tid-ref is-dropped" title="dropped">T-002</span>`

	page := get(t, h, "/t/T-003").Body.String()
	for _, want := range []string{
		`<a class="tid is-done" title="done" href="/t/T-001">T-001</a>`,
		`<a class="tid is-dropped" title="dropped" href="/t/T-002">T-002</a>`,
		`<a class="is-done" title="done" href="/t/T-001">T-001</a>`, // family link
		"see " + done + ", " + dropped + ", T-003 and UTF-8;",
		"<code>T-001</code>",
		"next line " + done + "\nafter", // the soft line break after a split survives
		// A bare URL GFM does not autolink, a hyphenated token headed by an id,
		// and an id glued on by `_` are not citations (T-142 review F1–F3).
		"not cited: http://localhost:8080/t/T-001 feat/T-001-slug snake_T-001",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("/t/T-003 missing %q:\n%s", want, page)
		}
	}

	if own := get(t, h, "/t/T-001").Body.String(); !strings.Contains(own, `<h1 class="page-title"><span class="is-done" title="done">T-001</span> — shipped</h1>`) {
		t.Errorf("/t/T-001 page-title id is not marked done:\n%s", own)
	}

	board := get(t, h, "/").Body.String()
	if !strings.Contains(board, `<a class="tid" href="/t/T-001">T-001</a>`) {
		t.Error("the DONE-section row's own id must stay unstyled")
	}
	if !strings.Contains(board, `depends on <a class="tid is-done" title="done" href="/t/T-001">T-001</a>, <a class="tid is-dropped"`) {
		t.Errorf("T-003's board row does not mark its depends-on ids:\n%s", board)
	}

	activity := get(t, h, "/activity").Body.String()
	if !strings.Contains(activity, "superseded by "+done) {
		t.Error("activity text does not mark the cited done id")
	}
	if !strings.Contains(activity, `<a class="tid is-done" title="done" href="/t/T-001">T-001</a>`) {
		t.Error("the done ticket's own activity event id is not marked")
	}

	// An id inside a URL is never touched; only the free-standing one is wrapped.
	got := string(linkifyWith("https://x/T-001 T-001", IDStates{"T-001": "done"}))
	want := `<a href="https://x/T-001" rel="noopener noreferrer" target="_blank">https://x/T-001</a> ` + done
	if got != want {
		t.Errorf("linkifyWith = %s, want %s", got, want)
	}
	// Free text agrees with the markdown path on the non-citations above.
	plain := "merged feat/T-001-slug snake_T-001"
	if got := string(linkifyWith(plain, IDStates{"T-001": "done"})); got != plain {
		t.Errorf("linkifyWith(%q) = %s, want it unchanged", plain, got)
	}
}

// TestArtifactPageMarksDoneIDs: the rick artifact page renders its body
// through the same id-marking markdown path as a ticket body (T-142 review F4).
func TestArtifactPageMarksDoneIDs(t *testing.T) {
	root := rickHTTPTestTree(t)
	done := fixture{dir: "6-done", id: "T-002", title: "shipped", impact: "low",
		history: []string{"- 2026-07-20 — created (TO DO). source: test"}}
	if err := os.WriteFile(filepath.Join(root, "tickets", "6-done", "T-002-slug.md"), []byte(done.text()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "specs", "T-001", "solution-design-2026-06-10-x.md"), []byte("builds on T-002\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	body := get(t, newRickHandler(t, root), "/specs/T-001/solution-design-2026-06-10-x.md").Body.String()
	if want := `builds on <span class="tid-ref is-done" title="done">T-002</span>`; !strings.Contains(body, want) {
		t.Errorf("artifact page missing %q:\n%s", want, body)
	}
}

// TestHoldAndProcessShown: the board row and the ticket page carry T-153's two
// marks, with the question escaped.
func TestHoldAndProcessShown(t *testing.T) {
	root := newTree(t, fixture{dir: "1-to-do", id: "T-001", title: "idea", impact: "high",
		history: []string{"- 2026-07-20 — created (TO DO). source: test"}})
	path := filepath.Join(root, "tickets", "1-to-do", "T-001-slug.md")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(b), "impact:", "process: unattended\nhold: keep <b> or #12?\nimpact:", 1)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	h := newHandler(t, root)
	for _, page := range []string{"/", "/t/T-001"} {
		body := get(t, h, page).Body.String()
		for _, want := range []string{"keep &lt;b&gt; or #12?", "unattended", "held"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: missing %q", page, want)
			}
		}
	}
}
