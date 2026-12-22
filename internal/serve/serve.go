// Package serve implements `pickle serve`: a local, read-only web view of the
// board. It renders the same ground truth the board is generated from — the
// ticket files plus pickle.toml — so it can never disagree with tickets/BOARD.md,
// and it never writes: no handler creates, moves, rewrites or regenerates
// anything, not even a stale board. The CLI (`ticket new|move`, `board sync`)
// remains the only writer in the flow.
//
// The stack is deliberately small: stdlib net/http and html/template, assets
// embedded with go:embed (so the single binary needs no network and no asset
// directory), goldmark for ticket bodies, and one vendored copy of htmx
// (v2.0.4, from https://unpkg.com/htmx.org@2.0.4/dist/htmx.min.js, with its
// 0BSD licence beside it in static/) to poll two fragment routes. No framework,
// no router, no bundler, no CDN.
//
// Freshness is by construction rather than by cache invalidation: every request
// re-reads the ticket tree, so a page always shows the tree as it is now, and the
// htmx polling only saves the human from pressing reload.
package serve

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/lock"
	"github.com/codcod/pickle/internal/ticket"
	"github.com/codcod/pickle/internal/vcs"
)

//go:embed templates static
var assets embed.FS

// Options configures a dashboard: which project root to read, with which config.
type Options struct {
	Root string         // overarching project root (the directory holding tickets/)
	Cfg  *config.Config // registered children, WIP limits
	// BasePath and Peers are both "" / nil in classic single-root mode (the
	// zero value, so every existing caller — the CLI's single-root path,
	// every pre-T-127 test — is unaffected). MultiHandler sets both when it
	// builds one Options per served root.

	// BasePath is this root's URL prefix under MultiHandler, e.g. "/p/pickle".
	BasePath string
	// Peers names every *other* root MultiHandler is serving alongside this
	// one, for the header switcher (T-127 decision 7).
	Peers []PeerLink

	// Local and Log serve GET /where/{key} (T-134), which only classic
	// single-root mode registers here; MultiHandler takes both as arguments
	// instead. Local is set by Serve from the bound listener; Log receives the
	// miss notices (nil discards).
	Local bool
	Log   io.Writer
}

// NamedRoot is one project root plus the slug MultiHandler serves it under
// (T-127) — "pickle serve --dir a --dir name=b" becomes two of these.
type NamedRoot struct {
	Slug    string
	Options Options
}

// mountStatic registers the embedded static/ subtree at "/static/", the one
// route every mode (classic Handler, MultiHandler) serves unprefixed and only
// once — it is the same bytes regardless of which root a request is for, so
// prefixing or re-registering it per project would only waste bytes (T-127
// decision 6).
func mountStatic(mux *http.ServeMux) error {
	static, err := fs.Sub(assets, "static")
	if err != nil {
		return fmt.Errorf("opening embedded static assets: %w", err)
	}
	// fs.Sub above is why this is not "/static/static/...": the embed is rooted at
	// the package directory, so the FileServer needs the subtree, and StripPrefix
	// removes the URL prefix the mux matched on.
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	return nil
}

// Handler builds the read-only dashboard's mux. Templates are parsed once, here,
// so a broken template is a startup error the user sees immediately instead of a
// 500 on some page they happen to visit later.
func Handler(opts Options) (http.Handler, error) {
	if opts.Cfg == nil {
		return nil, errors.New("serve: nil config")
	}
	tmpls, err := template.New("").Funcs(funcs).ParseFS(assets, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("parsing templates: %w", err)
	}
	h := &handler{opts: opts, tmpls: tmpls}

	mux := http.NewServeMux()
	// Method-qualified patterns: anything but GET/HEAD gets 405 from the mux, so
	// no write-shaped request ever reaches a handler.
	mux.HandleFunc("GET /", h.board)
	mux.HandleFunc("GET /activity", h.activity)
	mux.HandleFunc("GET /t/{id}", h.ticket)
	// Registered inside Handler's mux, never MultiHandler's top-level one (T-077
	// decision 1): that is what makes it inherit "/p/{slug}" automatically under
	// multi-root, the same way every other route here does.
	mux.HandleFunc("GET /specs/{key}/{name}", h.artifact)
	mux.HandleFunc("GET /fragments/board", h.boardFragment)
	mux.HandleFunc("GET /fragments/activity", h.activityFragment)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintln(w, "ok")
	})
	// Top level only: under MultiHandler (BasePath set) the one /where is
	// MultiHandler's own, over every root (T-134 decision 10).
	if opts.BasePath == "" {
		wh := &whereHandler{roots: []NamedRoot{{Slug: projectName(opts.Root), Options: opts}}, local: opts.Local, log: opts.Log}
		mux.HandleFunc("GET /where/{key}", wh.where)
	}
	if err := mountStatic(mux); err != nil {
		return nil, err
	}
	return mux, nil
}

// MultiHandler serves several project roots from one process (T-127): each
// root renders the exact same single-board page Handler would build for it
// alone, mounted at "/p/{slug}/" (StripPrefix, so the per-root mux still sees
// its familiar unprefixed paths internally) — nothing is ever aggregated
// across roots, so identically-numbered tickets in two different roots (every
// project defaults to ticket_prefix "T" starting at T-001) can never collide.
// "/" is a small index listing every served root. Static assets are mounted
// once, unprefixed, shared by every root (decision 6), and so is T-134's
// "/where/{key}" lookup, over all of them — local and log as in Options.
func MultiHandler(roots []NamedRoot, local bool, log io.Writer) (http.Handler, error) {
	seen := make(map[string]string, len(roots)) // slug -> this root's Root, for the error message
	for _, r := range roots {
		if prev, dup := seen[r.Slug]; dup {
			return nil, fmt.Errorf("serve: duplicate project name %q (from %s and %s)", r.Slug, prev, r.Options.Root)
		}
		seen[r.Slug] = r.Options.Root
	}

	tmpls, err := template.New("").Funcs(funcs).ParseFS(assets, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("parsing templates: %w", err)
	}

	mux := http.NewServeMux()
	if err := mountStatic(mux); err != nil {
		return nil, err
	}
	// A top-level liveness probe, independent of any single root (each
	// project's own sub-mux also answers at /p/{slug}/healthz, which is
	// harmless — neither reads project state).
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintln(w, "ok")
	})
	wh := &whereHandler{roots: roots, local: local, log: log}
	mux.HandleFunc("GET /where/{key}", wh.where)

	for _, r := range roots {
		opts := r.Options
		opts.BasePath = "/p/" + r.Slug
		for _, other := range roots {
			if other.Slug == r.Slug {
				continue
			}
			opts.Peers = append(opts.Peers, PeerLink{Slug: other.Slug, Name: projectName(other.Options.Root)})
		}
		sub, err := Handler(opts)
		if err != nil {
			return nil, fmt.Errorf("serve: building handler for %q: %w", r.Slug, err)
		}
		prefix := "/p/" + r.Slug
		// Method-qualified, like every other pattern this package registers: an
		// unqualified "/p/a/" would match every method on that subtree, which
		// ServeMux's precedence rule then finds ambiguous against "GET /" (the
		// index) — neither pattern's request set would be a strict subset of
		// the other's (its own documented "GET /" vs "/index.html" example),
		// and Handle panics at registration time rather than guess.
		mux.Handle("GET "+prefix+"/", http.StripPrefix(prefix, sub))
	}

	ih := &indexHandler{roots: roots, tmpls: tmpls}
	mux.HandleFunc("GET /", ih.index)
	return mux, nil
}

// indexHandler renders the "/" listing page in named-roots mode — kept
// separate from handler (which always speaks for exactly one root) rather
// than bolted onto it, since an index page has no single Options/root of its
// own.
type indexHandler struct {
	roots []NamedRoot
	tmpls *template.Template
}

func (ih *indexHandler) index(w http.ResponseWriter, r *http.Request) {
	// Same catch-all guard as handler.board: "GET /" matches every unmatched
	// path under this mux (favicon.ico, typos), which must 404 rather than
	// render the index with a 200.
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	idx := buildIndex(ih.roots)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	p := page{Title: "Boards", Project: "pickle", Index: &idx}
	if err := ih.tmpls.ExecuteTemplate(w, "index.html", p); err != nil {
		http.Error(w, "render error: "+err.Error(), http.StatusInternalServerError)
	}
}

// Serve runs the dashboard on an already-open listener until ctx is cancelled.
// Taking a net.Listener rather than an address keeps the caller in charge of
// binding (the CLI reports a bind failure with its own exit code; tests bind port
// 0 and never contend for a fixed port).
func Serve(ctx context.Context, ln net.Listener, opts Options) error {
	opts.Local = isLoopbackListener(ln)
	h, err := Handler(opts)
	if err != nil {
		return err
	}
	return serveHTTP(ctx, ln, h)
}

// ServeMulti is Serve's multi-root counterpart (T-127): same listener-driven,
// context-cancelled lifecycle, built over MultiHandler instead of Handler.
// log receives /where miss notices (T-134), like Options.Log.
func ServeMulti(ctx context.Context, ln net.Listener, roots []NamedRoot, log io.Writer) error {
	h, err := MultiHandler(roots, isLoopbackListener(ln), log)
	if err != nil {
		return err
	}
	return serveHTTP(ctx, ln, h)
}

// serveHTTP is Serve/ServeMulti's shared body — factored out so the two entry
// points can never drift on shutdown behaviour (T-127).
func serveHTTP(ctx context.Context, ln net.Listener, h http.Handler) error {
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       15 * time.Second,
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		// A fresh context: the shutdown must outlive the cancelled one, but not
		// hang forever on a wedged connection.
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	err := srv.Serve(ln)
	<-done
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

type handler struct {
	opts  Options
	tmpls *template.Template
}

// load re-reads the ticket tree for one request. There is no cache to invalidate:
// re-reading is what makes the dashboard live, and a board-sized tree is a few
// hundred small files.
//
// Structural load problems (a bad filename, a missing frontmatter block) are
// deliberately not an error here: one malformed file must not blank the whole
// dashboard. The audit banner reports them, because audit.Audit re-runs the same
// load and lists each one.
//
// T-101 decision 8: this traversal runs behind the tree's shared lock, so a
// concurrent pickle writer's atomic rename (internal/atomicfile) is either
// fully visible or not visible yet — never half-written. lock.WithShared
// never creates the lock file: if no pickle writer has ever run against this
// tree, the load proceeds unlocked, which is what keeps serve a strict
// non-writer (TestServeNeverWrites). The lock is taken once per traversal,
// here — not once per request — and buildHealth's own, separate traversal
// (audit.Audit) takes it again around itself for the same reason.
func (h *handler) load() []*ticket.Ticket {
	return loadTickets(h.opts)
}

// loadTickets is handler.load's body, factored out (T-127) so the named-roots
// index page (buildIndex) can do the identical locked, per-root read without
// duplicating it or going through a *handler at all — the index has no single
// root of its own to be one.
func loadTickets(opts Options) []*ticket.Ticket {
	def := flow.ForName(opts.Cfg.FlowName())
	var tickets []*ticket.Ticket
	// See buildHealth's identical comment: a lock-timeout error is
	// deliberately not surfaced here either, for the same availability
	// reason — it degrades to an empty ticket slice, not a broken page.
	_ = lock.WithShared(opts.Root, func() error {
		tickets, _ = ticket.LoadAll(def, opts.Root)
		return nil
	})
	return tickets
}

func (h *handler) render(w http.ResponseWriter, name string, data page) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpls.ExecuteTemplate(w, name, data); err != nil {
		// Templates stream, so by the time one fails the status line and part of
		// the body are usually already on the wire: this http.Error then appends
		// its text to a half-rendered page and the stdlib logs a "superfluous
		// WriteHeader" — which is also what a client that hangs up mid-response
		// produces. Both are cosmetic (nothing is written to disk, and a template
		// that parses at startup rarely fails at execution); rendering into a
		// bytes.Buffer first is the fix if it ever stops being cosmetic.
		// Recorded as finding N3 of the T-053 review.
		http.Error(w, "render error: "+err.Error(), http.StatusInternalServerError)
	}
}

// newPage assembles the shared parts of every page: the header label, the
// health banner, and the T-108 stale-board warning.
func (h *handler) newPage(title string, tickets []*ticket.Ticket) page {
	def := flow.ForName(h.opts.Cfg.FlowName())
	return page{
		Title:      title,
		Project:    projectName(h.opts.Root),
		Health:     buildHealth(def, h.opts.Root, tickets, h.opts.Cfg),
		StaleBoard: staleBoardBranch(h.opts.Root, h.opts.Cfg),
		BasePath:   h.opts.BasePath,
		Roots:      h.opts.Peers,
	}
}

// staleBoardBranch names the checked-out branch when it may be showing a
// stale copy of an in-tree board (T-108 decision 8): the layout is "in-tree"
// and the branch is either detached or matches a registered child's
// configured branch_prefix. It deliberately never guesses a *base*-branch
// name (contrast internal/hook/prepush.go's "main"/"master" list) — instead
// it checks the shape of a *feature* branch, which every registered child
// already names via its own configured prefix, so nothing here is guessed.
//
// A git failure (no repository, git absent, timeout) degrades to no warning:
// this is advisory, and a broken git probe must not turn a healthy dashboard
// into one that looks wrong. The umbrella layout never even reaches the git
// call, since no board in that layout can be forked by a code branch to begin
// with (T-108's whole premise).
//
// The git-plumbing mechanics (symbolic-ref vs. rev-parse, the unborn-branch
// and detached-HEAD cases) live on vcs.FeatureBranchHead (T-128), which this
// delegates to.
func staleBoardBranch(root string, cfg *config.Config) string {
	if cfg.ResolvedLayout() != config.LayoutInTree {
		return ""
	}
	prefixes := make([]string, 0, len(cfg.Projects))
	for _, p := range cfg.Projects {
		prefix := p.BranchPrefix
		if prefix == "" {
			prefix = config.DefaultBranchPrefix
		}
		prefixes = append(prefixes, prefix)
	}
	return vcs.FeatureBranchHead(root, prefixes)
}

func (h *handler) board(w http.ResponseWriter, r *http.Request) {
	// "GET /" is a catch-all pattern: without this guard, /favicon.ico and every
	// mistyped path would render the board with a 200.
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	tickets := h.load()
	reports := buildRickReports(h.opts.Cfg, h.opts.Root)
	p := h.newPage("Board", tickets)
	p.Board = buildBoard(flow.ForName(h.opts.Cfg.FlowName()), tickets, h.opts.Cfg, h.opts.BasePath, reports)
	h.render(w, "board.html", p)
}

func (h *handler) activity(w http.ResponseWriter, _ *http.Request) {
	tickets := h.load()
	p := h.newPage("Activity", tickets)
	p.Activity = buildActivity(flow.ForName(h.opts.Cfg.FlowName()), tickets, h.opts.BasePath)
	h.render(w, "activity.html", p)
}

func (h *handler) ticket(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !ticket.ValidID(id) {
		http.NotFound(w, r)
		return
	}
	tickets := h.load()
	reports := buildRickReports(h.opts.Cfg, h.opts.Root)
	view, ok := buildTicket(flow.ForName(h.opts.Cfg.FlowName()), tickets, id, h.opts.BasePath, reports, h.opts.Cfg.ProcessName())
	if !ok {
		http.NotFound(w, r)
		return
	}
	p := h.newPage(view.ID, tickets)
	p.Ticket = view
	h.render(w, "ticket.html", p)
}

// artifact renders one rick artifact's body, read-only, through the same
// escaped markdown pipeline as a ticket's own body (decision 8). resolveArtifact
// is the route's entire security model (decision 2): only a name this same
// request's fresh rickstatus.Query actually reported is ever servable, so an
// unknown key shape, a name outside the whitelist, or a whitelisted file
// deleted underneath since (rick's own [D]iscard, T-075 invariant 3) all 404
// rather than 500 — no htmx polling here (decision 9), since a stale render on
// reload is expected, not silently swapped out from under the reader.
func (h *handler) artifact(w http.ResponseWriter, r *http.Request) {
	key, name := r.PathValue("key"), r.PathValue("name")
	path, ok := resolveArtifact(h.opts.Cfg, h.opts.Root, key, name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	tickets := h.load()
	body, err := renderMarkdown(string(data), buildIDStates(flow.ForName(h.opts.Cfg.FlowName()), tickets))
	if err != nil {
		body = template.HTML("<pre>" + template.HTMLEscapeString(stripFrontmatter(string(data))) + "</pre>")
	}
	p := h.newPage(name, tickets)
	p.Artifact = &ArtifactPage{TicketID: key, Name: name, Body: body}
	h.render(w, "artifact.html", p)
}

// The fragment routes exist for htmx polling. They execute the very same template
// blocks the full pages embed, so a poll can never drift from a reload.
func (h *handler) boardFragment(w http.ResponseWriter, _ *http.Request) {
	tickets := h.load()
	reports := buildRickReports(h.opts.Cfg, h.opts.Root)
	p := h.newPage("Board", tickets)
	p.Board = buildBoard(flow.ForName(h.opts.Cfg.FlowName()), tickets, h.opts.Cfg, h.opts.BasePath, reports)
	h.render(w, "board-fragment", p)
}

func (h *handler) activityFragment(w http.ResponseWriter, _ *http.Request) {
	tickets := h.load()
	p := h.newPage("Activity", tickets)
	p.Activity = buildActivity(flow.ForName(h.opts.Cfg.FlowName()), tickets, h.opts.BasePath)
	h.render(w, "activity-fragment", p)
}
