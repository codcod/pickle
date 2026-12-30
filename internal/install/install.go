// Package install implements `pickle install`: it lays the brine flow into a
// project — the embedded skill payload, the tickets/ board scaffold, the
// AGENTS.md/CLAUDE.md marker blocks, the Claude view symlink, and a pickle.toml
// registering the first child-project. It is per-project (never writes to ~/ or
// outside root), idempotent, and safe to re-run: the marker blocks are
// refreshed in place, the skill payload is replaced wholesale (T-120 — see
// copyPayload), and instance data (BOARD.md, tickets, pickle.toml) is
// preserved once present, apart from pickle.toml's payload_version line, which
// always names the payload just written (T-161).
package install

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/codcod/pickle/internal/atomicfile"
	"github.com/codcod/pickle/internal/board"
	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/hook"
	"github.com/codcod/pickle/internal/ticket"
)

// hookLabel names a hook path for the created/removed lists: relative to root
// when it lives inside the project (the normal .git/hooks case), absolute when
// core.hooksPath points somewhere else entirely.
func hookLabel(root, path string) string {
	if rel, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return path
}

// Marker delimiters for the injected AGENTS.md/CLAUDE.md block. Anything between
// them is pickle-managed and replaced on re-run; text outside is preserved.
const (
	MarkerBegin = "<!-- pickle:begin -->"
	MarkerEnd   = "<!-- pickle:end -->"
	// MarkerTitle is the H1 injectMarker writes above the marker block when it
	// creates AGENTS.md/CLAUDE.md from scratch (the file does not yet exist).
	// The single call site for the flow's on-disk name (T-074 F1): every
	// injectMarker call site names this constant instead of a literal, so a
	// freshly-created file never falls back to a name the marker block inside
	// it (MarkerBlock, "## Brine (start here)") has already moved past.
	MarkerTitle = "Brine"

	// SkillDir is the installed skill payload location (relative to the project root).
	SkillDir = ".agents/skills/brine"
	// ClaudeSkillLink is the Claude Code view of the skill; ClaudeSkillTarget is the
	// relative symlink target it points at (SkillDir, from inside .claude/skills/).
	ClaudeSkillLink   = ".claude/skills/brine"
	ClaudeSkillTarget = "../../.agents/skills/brine"
	// ClaudeMDTarget is what CLAUDE.md points at under --claude-symlink.
	ClaudeMDTarget = "AGENTS.md"
	// ClaudeImportBlock is the body of CLAUDE.md's marker block: a Claude Code
	// import of AGENTS.md, so the guidance lives in one file instead of being
	// copied into both (T-146).
	ClaudeImportBlock = "@" + ClaudeMDTarget
	// ClaudeViewSentinel marks a Claude view directory as pickle's copy, written
	// where symlinks are unavailable (T-143 decision 4).
	ClaudeViewSentinel = ".pickle-copy"

	// OpencodeConfigFile is the opencode config `--agent opencode` scaffolds
	// (whole-file, only when absent — pickle never parses or merges JSONC);
	// OpencodeAsset is the embedded template it is written from.
	OpencodeConfigFile = "opencode.jsonc"
	OpencodeAsset      = "agents/opencode/opencode.jsonc"
	// PiExtensionsDir holds the pi extension files `--agent pi` scaffolds.
	PiExtensionsDir = ".pi/extensions"
)

// Legacy install paths from before T-074 renamed the installed skill directory
// to brine. install/upgrade never write these paths; Upgrade and Uninstall
// call sweepLegacySkill to remove them (or, for a self-host symlink, re-link it
// at the new name — see sweepLegacySkill), and doctor errors while either is
// still present. Delete this block, sweepLegacySkill, checkLegacyPaths and
// their call sites and tests at 1.0 (T-074).
const (
	LegacySkillDir        = ".agents/skills/ticket-flow"
	LegacyClaudeSkillLink = ".claude/skills/ticket-flow"
)

// SkillLinked reports whether the installed skill directory is a symlink: the
// dev/self-host arrangement in which .agents/skills/brine points at the
// payload source (this repo's skill/) instead of holding a copy of it. install
// and upgrade never write *or delete* through such a link — copyPayload
// short-circuits on this predicate before the os.RemoveAll that replaces the
// directory wholesale (T-120), so a linked tree is never followed and wiped —
// and uninstall removes the
// link itself rather than RemoveAll-ing the tree it points at; doctor uses it
// to skip the payload_version comparison, which would otherwise compare against
// an installed copy that does not exist.
//
// A broken link still counts — it is still not an installed copy, and doctor
// reports the breakage separately. Note the asymmetry: false means "not a
// link", which covers both a real directory and a path that could not be
// stat'ed at all, so a caller using !SkillLinked to guard a destructive branch
// should be sure that is what it wants (Upgrade is: RemoveAll of a missing
// path is a no-op).
func SkillLinked(root string) bool {
	fi, err := os.Lstat(filepath.Join(root, filepath.FromSlash(SkillDir)))
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

// AgentAsset pairs an installed agent-scaffold path (relative to the project
// root, slash-separated) with its source inside the embedded payload.
type AgentAsset struct {
	Installed string
	Asset     string
}

// PiScaffolds are the pi extension files `--agent pi` lays down. Unlike
// opencode.jsonc they are pickle-owned: refreshed by upgrade (when present),
// removed by uninstall, drift-checked by doctor. User customizations belong in
// sibling extension files, never in these.
var PiScaffolds = []AgentAsset{
	{Installed: ".pi/extensions/docs-readability.ts", Asset: "agents/pi/extensions/docs-readability.ts"},
	{Installed: ".pi/extensions/pickle-guardrails.ts", Asset: "agents/pi/extensions/pickle-guardrails.ts"},
}

// Agents selects which coding agents install wires up (the --agent flag).
// Claude gets the .claude view + CLAUDE.md's @AGENTS.md import; opencode gets opencode.jsonc
// (docs-readability subagent + bash guardrails); pi gets .pi/extensions/*.
// There is no autodetection — the set is exactly what the user names.
type Agents struct {
	Claude   bool
	Opencode bool
	Pi       bool
}

// ParseAgents parses a --agent value: a comma-separated subset of "claude",
// "opencode", "pi". Empty tokens (an empty flag, stray commas) and unknown
// names are errors — callers apply the "claude" default before parsing.
func ParseAgents(s string) (Agents, error) {
	var a Agents
	for _, tok := range strings.Split(s, ",") {
		switch strings.TrimSpace(tok) {
		case "claude":
			a.Claude = true
		case "opencode":
			a.Opencode = true
		case "pi":
			a.Pi = true
		default:
			return Agents{}, fmt.Errorf("unknown agent %q (legal: claude, opencode, pi)", strings.TrimSpace(tok))
		}
	}
	return a, nil
}

// Options configures a single install run.
type Options struct {
	// ProjectName and ProjectPath register the first child-project. Leaving
	// ProjectPath empty (T-108) registers no child at all — the umbrella
	// layout's default, fresh-install state, with children added afterwards
	// via `pickle project add`. ProjectName is required only when ProjectPath
	// is non-empty.
	ProjectName string
	ProjectPath string
	Build       string // optional child commands
	Test        string
	Lint        string
	Docs        string
	// TicketPrefix is the first child's ticket_prefix; empty means
	// config.DefaultTicketPrefix (T-150).
	TicketPrefix string
	// InTree records the layout explicitly chosen by the caller (T-108
	// decision 1: install never infers it). true writes layout = "in-tree";
	// false writes layout = "umbrella" — always written explicitly, never left
	// for ResolvedLayout's inference to fill in later.
	InTree     bool
	Agents     Agents // which agents to wire up (no autodetection)
	ClaudeLink bool   // make CLAUDE.md a symlink to AGENTS.md instead of an @AGENTS.md import
}

// Result records what the run created, left in place, or removed, for the CLI
// summary. Removed is populated by Uninstall (and, under UninstallOptions.DryRun,
// records what would be removed without mutating the tree).
type Result struct {
	Created []string
	Skipped []string
	Removed []string
	// Notes carries longer, human-directed guidance (e.g. the opencode blocks to
	// merge by hand when opencode.jsonc already exists) for the CLI to print
	// after the created/skipped lists.
	Notes []string
	// PrevVersion is the payload_version Upgrade read from pickle.toml before
	// making any change, so callers (runUpgrade) don't need their own separate
	// config.Load just to report the before/after version line (T-013 item 7).
	// Zero value (empty Result, or a Run result, which never sets it).
	PrevVersion string
}

// labelSkillDir records the skill-payload outcome in the one vocabulary both
// install and upgrade report it with, from a (existed, changed) pair captured
// *before* the tree was touched. Both callers replace the directory wholesale
// unconditionally (T-120 decision 1); this only names what that replacement
// amounted to, so "(current)" means replacing it would have changed nothing
// observable on disk — not that nothing was written. Shared so the two paths
// cannot drift into describing the same outcome differently (T-013 review, N6).
func (r *Result) labelSkillDir(existed, changed bool) {
	switch {
	case !existed:
		r.created(SkillDir + "/")
	case changed:
		r.created(SkillDir + "/ (refreshed)")
	default:
		r.skipped(SkillDir + "/ (current)")
	}
}

func (r *Result) created(f string) { r.Created = append(r.Created, f) }
func (r *Result) skipped(f string) { r.Skipped = append(r.Skipped, f) }
func (r *Result) removed(f string) { r.Removed = append(r.Removed, f) }
func (r *Result) note(n string)    { r.Notes = append(r.Notes, n) }

// Run performs the install into root using the embedded payload FS (rooted at
// the binary's "skill" tree) and payloadVersion (stamped into pickle.toml, an
// existing one included).
func Run(payload fs.FS, root, payloadVersion string, opts Options) (Result, error) {
	var res Result
	// A project name is only required when a child is actually being
	// registered (T-108 decision 2): ProjectPath == "" is the umbrella
	// layout's fresh-install state, with no child yet. ProjectPath is no
	// longer defaulted to "." here — the CLI resolves that default itself,
	// from an explicit --in-tree, so Run never has to guess it either.
	if opts.ProjectPath != "" && opts.ProjectName == "" {
		return res, fmt.Errorf("project name is required")
	}
	// Before anything is written (T-148 decision 3): a refused install leaves
	// the tree byte-identical.
	if err := checkExistingConfig(root, payloadVersion, opts, &res); err != nil {
		return res, err
	}
	// A bad --ticket-prefix is refused here too, not in writeConfig after the
	// payload and tickets/ are already on disk (T-150).
	if opts.ProjectPath != "" {
		if err := (&config.Config{}).AddProject(firstChild(opts)); err != nil {
			return res, err
		}
	}

	if err := copyPayload(payload, root, &res); err != nil {
		return res, err
	}
	if err := scaffoldTickets(root, &res); err != nil {
		return res, err
	}
	cfg, err := writeConfig(root, payloadVersion, opts, &res)
	if err != nil {
		return res, err
	}
	if err := writeBoard(root, cfg, &res); err != nil {
		return res, err
	}
	if err := writeNotes(root, &res); err != nil {
		return res, err
	}
	if err := writeTicketsReadme(root, &res); err != nil {
		return res, err
	}
	if err := injectMarker(filepath.Join(root, "AGENTS.md"), MarkerTitle, MarkerBlock(cfg), &res); err != nil {
		return res, err
	}
	if opts.Agents.Claude {
		if err := ensureClaudeView(root, &res); err != nil {
			return res, err
		}
		claudeMD := filepath.Join(root, "CLAUDE.md")
		writeMarker := func() error { return injectMarker(claudeMD, MarkerTitle, ClaudeImportBlock, &res) }
		switch {
		case IsLinkPlaceholder(claudeMD, ClaudeMDTarget):
			res.skipped("CLAUDE.md (symlink placeholder — left alone)")
		case opts.ClaudeLink && regularWithMarker(claudeMD):
			res.note("CLAUDE.md is already a regular file with a marker block; refreshed it rather than linking (delete it and re-run for a symlink)")
			if err := writeMarker(); err != nil {
				return res, err
			}
		case opts.ClaudeLink:
			// The import block is the fallback, not a copy of AGENTS.md: doctor,
			// RefreshMarkers and uninstall already handle a marker-carrying
			// CLAUDE.md, so a refused symlink costs nothing downstream (T-143).
			if err := ensureSymlink(claudeMD, ClaudeMDTarget, &res, func(err error) error {
				res.note("CLAUDE.md: symlink unavailable (" + linkErr(err) + "); wrote an @AGENTS.md import instead")
				return writeMarker()
			}); err != nil {
				return res, err
			}
		default:
			if err := writeMarker(); err != nil {
				return res, err
			}
		}
	} else if IsClaudeViewCopy(root) || claudeRefreshKilled(root) {
		// Not asked for, but a stale copy must not outlive the stamp below.
		if err := ensureClaudeView(root, &res); err != nil {
			return res, err
		}
	}
	if opts.Agents.Opencode {
		if err := installOpencode(payload, root, &res); err != nil {
			return res, err
		}
	}
	if opts.Agents.Pi {
		if err := installPi(payload, root, &res); err != nil {
			return res, err
		}
	}
	// Last, as in Upgrade: a run that fails halfway keeps the old version on
	// record, so doctor still warns.
	if cfg.PayloadVersion != payloadVersion {
		if err := stampVersion(cfg.Path(), payloadVersion, config.SetPayloadVersionInPlace, &res); err != nil {
			return res, err
		}
	}
	return res, nil
}

// ErrConfigMismatch is returned by Run when an existing pickle.toml contradicts
// what the install flags state (T-148). Install changes nothing but the
// payload_version line of an existing config, so silently keeping the rest
// would drop the flags.
var ErrConfigMismatch = errors.New("existing pickle.toml contradicts the install flags")

// checkExistingConfig refuses an install whose flags state something an
// existing pickle.toml contradicts (T-148 decision 2): --in-tree over a
// non-in-tree layout, a child not registered at the given path, or a child
// command differing from the registered one. Flags that state nothing never
// mismatch; with no layout/child flag at all, it only notes what is kept. It
// also refuses, as upgrade does, a payload_version line Run could not stamp at
// the end (T-161 decision 3).
func checkExistingConfig(root, payloadVersion string, opts Options, res *Result) error {
	cfg, err := config.Load(filepath.Join(root, config.FileName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if cfg.PayloadVersion != payloadVersion {
		if err := config.PayloadVersionStampable(cfg.Path(), payloadVersion); err != nil {
			return err
		}
	}
	if !opts.InTree && opts.ProjectPath == "" {
		res.note(fmt.Sprintf("%s exists: keeping layout %q with %d registered child(ren); install flags never change an existing config",
			config.FileName, cfg.ResolvedLayout(), len(cfg.Projects)))
		return nil
	}

	var bad []string
	if layout := cfg.ResolvedLayout(); opts.InTree && layout != config.LayoutInTree {
		bad = append(bad, fmt.Sprintf("layout is %q, but --in-tree was given", layout))
	}
	if opts.ProjectPath != "" {
		p, ok := cfg.Project(opts.ProjectName)
		switch {
		case !ok:
			// Worded from the path (T-152 decision 1): without --project the
			// CLI already resolved the name by path, so a defaulted name only
			// lands here when nothing is registered at the path at all.
			msg := fmt.Sprintf("no child is registered at path %q", opts.ProjectPath)
			for _, q := range cfg.Projects {
				if filepath.Clean(q.Path) == filepath.Clean(opts.ProjectPath) {
					msg = fmt.Sprintf("path %q is registered to child %q, not %q", opts.ProjectPath, q.Name, opts.ProjectName)
					break
				}
			}
			bad = append(bad, msg)
		case filepath.Clean(p.Path) != filepath.Clean(opts.ProjectPath):
			bad = append(bad, fmt.Sprintf("child %q is registered at %q, not %q", p.Name, p.Path, opts.ProjectPath))
		default:
			if opts.TicketPrefix != "" && opts.TicketPrefix != p.Prefix() {
				bad = append(bad, fmt.Sprintf("child %q has ticket_prefix = %q, but --ticket-prefix %q was given", p.Name, p.Prefix(), opts.TicketPrefix))
			}
			for _, c := range []struct{ flag, have, want string }{
				{"build", p.Build, opts.Build}, {"test", p.Test, opts.Test},
				{"lint", p.Lint, opts.Lint}, {"docs", p.Docs, opts.Docs},
			} {
				if c.want != "" && c.want != c.have {
					bad = append(bad, fmt.Sprintf("child %q has %s = %q, but --%s %q was given", p.Name, c.flag, c.have, c.flag, c.want))
				}
			}
		}
	}
	if len(bad) == 0 {
		return nil
	}
	return fmt.Errorf("%w:\n  - %s\ninstall never changes these settings in an existing %s. To start over: pickle uninstall --purge, then re-run install; to register a further child: pickle project add",
		ErrConfigMismatch, strings.Join(bad, "\n  - "), config.FileName)
}

// installOpencode lays down opencode.jsonc — whole-file, only when absent.
// OpenCode picks up AGENTS.md and .agents/skills/ natively, so this config
// (the docs-readability subagent + bash guardrails) is the only
// opencode-specific artifact. An existing opencode.jsonc is user-owned JSONC
// that pickle never parses or merges: it is left untouched and the template is
// returned as a note so the user can merge the blocks by hand.
func installOpencode(payload fs.FS, root string, res *Result) error {
	tmpl, err := fs.ReadFile(payload, OpencodeAsset)
	if err != nil {
		return fmt.Errorf("read embedded %s: %w", OpencodeAsset, err)
	}
	dst := filepath.Join(root, OpencodeConfigFile)
	if _, err := os.Lstat(dst); err == nil {
		res.skipped(OpencodeConfigFile + " (exists — left untouched; merge the pickle blocks by hand)")
		res.note(OpencodeConfigFile + " already exists and pickle never merges JSONC. Add the\n" +
			"docs-readability agent and the guardrail rules yourself — the template to copy from:\n\n" +
			string(tmpl))
		return nil
	}
	if err := os.WriteFile(dst, tmpl, 0o644); err != nil {
		return err
	}
	res.created(OpencodeConfigFile)
	return nil
}

// installPi writes the pi extension scaffolds (guardrails + docs-readability
// reviewer). They are pickle-owned: created or refreshed in place.
func installPi(payload fs.FS, root string, res *Result) error {
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(PiExtensionsDir)), 0o755); err != nil {
		return err
	}
	for _, f := range PiScaffolds {
		data, err := fs.ReadFile(payload, f.Asset)
		if err != nil {
			return fmt.Errorf("read embedded %s: %w", f.Asset, err)
		}
		dst := filepath.Join(root, filepath.FromSlash(f.Installed))
		if cur, err := os.ReadFile(dst); err == nil && bytes.Equal(cur, data) {
			res.skipped(f.Installed + " (current)")
			continue
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return err
		}
		res.created(f.Installed)
	}
	return nil
}

// RefreshMarkers regenerates the pickle-managed marker block in AGENTS.md from
// cfg and, when CLAUDE.md is a regular file rather than a CLAUDE.md -> AGENTS.md
// symlink, rewrites its block to ClaudeImportBlock, which converts a full block
// left by an older install (T-146). It is the single entry point every mutator of
// pickle.toml's [[project]] registry re-injects through — pickle upgrade and
// pickle project add|remove — so the block can never describe a config state
// other than the one on disk. (pickle install injects the same block from Run
// instead: only there does --agent decide whether CLAUDE.md becomes a regular
// file or a symlink, which is the one thing this probe-what-exists policy
// cannot infer.) The block interior is
// pickle-owned; hand-written content belongs outside the markers (MarkerBlock's
// doc comment).
func RefreshMarkers(root string, cfg *config.Config) (Result, error) {
	var res Result
	if err := injectMarker(filepath.Join(root, "AGENTS.md"), MarkerTitle, MarkerBlock(cfg), &res); err != nil {
		return res, err
	}
	claude := filepath.Join(root, "CLAUDE.md")
	if IsLinkPlaceholder(claude, ClaudeMDTarget) {
		// Writing a marker into a checked-out placeholder would turn a tracked
		// symlink into a modified regular file (T-143).
		res.skipped("CLAUDE.md (symlink placeholder — left alone)")
	} else if fi, err := os.Lstat(claude); err == nil && fi.Mode()&os.ModeSymlink == 0 {
		if err := injectMarker(claude, MarkerTitle, ClaudeImportBlock, &res); err != nil {
			return res, err
		}
	}
	return res, nil
}

// legacySweep reports what sweepLegacySkill found and removed. LinkTarget is
// non-empty when the legacy skill dir was itself a self-host symlink (so the
// caller can re-create it at the new name instead of letting copyPayload
// write a real directory over it); ClaudeLink reports whether the legacy
// Claude view was present and removed, so a caller can decide whether the new
// Claude view needs (re)creating even though it never existed under the new
// name. Delete alongside sweepLegacySkill at 1.0 (T-074).
type legacySweep struct {
	Found      bool
	LinkTarget string
	ClaudeLink bool
}

// sweepLegacySkill removes the pre-brine install paths (LegacySkillDir,
// LegacyClaudeSkillLink) left by a pickle older than T-074. A legacy real
// directory is RemoveAll'd; a legacy symlink is removed and its target
// reported in LinkTarget rather than deleted-and-recopied, protecting a
// self-host arrangement (SkillLinked) from being silently converted into an
// installed copy. dryRun mirrors Uninstall's convention: labels are recorded
// and nothing is mutated. Delete this function, its call sites, the Legacy*
// constants and their tests at 1.0 (T-074).
func sweepLegacySkill(root string, dryRun bool, res *Result) (legacySweep, error) {
	var sw legacySweep

	legacyDir := filepath.Join(root, filepath.FromSlash(LegacySkillDir))
	if fi, err := os.Lstat(legacyDir); err == nil {
		sw.Found = true
		switch {
		case dryRun:
			res.removed(LegacySkillDir + " (dry-run)")
		case fi.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(legacyDir)
			if err != nil {
				return sw, fmt.Errorf("read legacy skill symlink: %w", err)
			}
			if err := os.Remove(legacyDir); err != nil {
				return sw, fmt.Errorf("remove legacy skill symlink: %w", err)
			}
			sw.LinkTarget = target
			res.removed(LegacySkillDir + " (symlink)")
		default:
			if err := os.RemoveAll(legacyDir); err != nil {
				return sw, fmt.Errorf("remove legacy skill dir: %w", err)
			}
			res.removed(LegacySkillDir + "/")
		}
	}

	legacyClaudeLink := filepath.Join(root, filepath.FromSlash(LegacyClaudeSkillLink))
	if _, err := os.Lstat(legacyClaudeLink); err == nil {
		sw.Found = true
		sw.ClaudeLink = true
		if dryRun {
			res.removed(LegacyClaudeSkillLink + " (dry-run)")
		} else {
			if err := os.Remove(legacyClaudeLink); err != nil {
				return sw, fmt.Errorf("remove legacy claude skill symlink: %w", err)
			}
			res.removed(LegacyClaudeSkillLink)
		}
	}

	return sw, nil
}

// UpgradeOptions configures a single Upgrade run. The zero value (and the
// variadic form Upgrade accepts, called with no argument) writes
// payload_version with the real config.SetPayloadVersionInPlace everywhere;
// StampPayloadVersion exists only so a test can substitute a write that
// reports success without actually changing the file, exercising the
// verifyStampedVersion re-read stampVersion performs immediately after (T-013
// item 8, R9 finding 1: that re-read was 100% unit-tested but 0% bound —
// deleting its call site failed no test before this seam
// existed). Production code never sets this field.
type UpgradeOptions struct {
	StampPayloadVersion func(path, want string) error
}

// Upgrade refreshes the installed skill payload and the AGENTS.md/CLAUDE.md
// marker block(s) to payloadVersion, and stamps payloadVersion into pickle.toml
// by rewriting that single line, leaving the rest of the file (comments
// included) untouched. The skill directory, by contrast, is pickle-owned and
// replaced wholesale.
// It never reads or writes anything under tickets/ or the board. Idempotent:
// re-running at the current version still refreshes payload/markers (so drift
// is corrected) and reports the version as unchanged rather than erroring.
// It also sweeps away any pre-brine install left by an older pickle
// (sweepLegacySkill, T-074) before refreshing the current-name payload.
func Upgrade(payload fs.FS, root, payloadVersion string, opts ...UpgradeOptions) (Result, error) {
	var res Result
	stampWrite := config.SetPayloadVersionInPlace
	if len(opts) > 0 && opts[0].StampPayloadVersion != nil {
		stampWrite = opts[0].StampPayloadVersion
	}

	cfg, err := config.Load(filepath.Join(root, config.FileName))
	if err != nil {
		return res, err
	}
	res.PrevVersion = cfg.PayloadVersion

	// Sweep the legacy install first, so the refresh below writes into a tree
	// with no stale duplicate under the old name.
	swept, err := sweepLegacySkill(root, false, &res)
	if err != nil {
		return res, err
	}

	// Refresh the skill payload: a real dir is wiped and re-copied so files
	// removed from the new payload don't linger; a self-host symlink is left
	// alone (copyPayload already skips it via the Lstat/ModeSymlink guard). A
	// legacy self-host symlink is re-created at the new name instead — the
	// same protection, one name later. The real-directory case is not handled
	// inline here: copyPayload does the same compare-wipe-write sequence Run
	// does, so the two commands cannot drift in either wording or behaviour
	// (decision 4, T-013 review N6) — see its doc comment for why the compare
	// happens before the wipe, and why the wipe is never gated on it.
	dst := filepath.Join(root, filepath.FromSlash(SkillDir))
	switch {
	case swept.LinkTarget != "":
		if err := ensureSymlink(dst, swept.LinkTarget, &res, nil); err != nil {
			return res, err
		}
		if err := copyPayload(payload, root, &res); err != nil { // now a symlink: reports "(existing symlink)"
			return res, err
		}
	case SkillLinked(root):
		if err := copyPayload(payload, root, &res); err != nil { // reports "(existing symlink)"
			return res, err
		}
	default:
		if err := copyPayload(payload, root, &res); err != nil {
			return res, err
		}
	}

	refreshed, err := RefreshMarkers(root, cfg)
	if err != nil {
		return res, err
	}
	res.Created = append(res.Created, refreshed.Created...)
	res.Skipped = append(res.Skipped, refreshed.Skipped...)

	// The new Claude view is (re)created when it already exists under the new
	// name, or when the legacy Claude view just got swept away — an upgraded
	// legacy install must not lose its Claude view entirely.
	claudeLink := filepath.Join(root, filepath.FromSlash(ClaudeSkillLink))
	// A parked copy with no view beside it is a refresh that was killed
	// mid-way: the view existed, so it is re-created (re-review D2).
	if _, err := os.Lstat(claudeLink); err == nil || swept.ClaudeLink || exists(claudeViewScratch(root, "old")) {
		if err := ensureClaudeView(root, &res); err != nil {
			return res, err
		}
	}

	// Agent scaffolds: install choices are not persisted anywhere, so upgrade
	// probes the filesystem (T-006 decision D6) — it refreshes exactly the pi
	// files that are already present. opencode.jsonc is user-owned after
	// creation and is never touched.
	for _, f := range PiScaffolds {
		dst := filepath.Join(root, filepath.FromSlash(f.Installed))
		if _, err := os.Lstat(dst); err != nil {
			continue // not installed — not upgrade's business
		}
		data, err := fs.ReadFile(payload, f.Asset)
		if err != nil {
			return res, fmt.Errorf("read embedded %s: %w", f.Asset, err)
		}
		if cur, err := os.ReadFile(dst); err == nil && bytes.Equal(cur, data) {
			res.skipped(f.Installed + " (current)")
			continue
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return res, err
		}
		res.created(f.Installed + " (refreshed)")
	}

	// Hooks: refresh every pickle-owned shim an older binary wrote. Never
	// installs one that is absent (each hook is opt-in) and never touches a
	// foreign hook. A tree that is not a git repository is a no-op, not an error.
	if hresults, err := hook.RefreshAll(root); err != nil {
		return res, err
	} else {
		for _, hres := range hresults {
			if hres.Changed {
				res.created(hookLabel(root, hres.Path) + " (refreshed)")
			}
		}
	}

	// Back-fill layout when absent (T-108 decision 6), independent of whether
	// the payload_version itself needs a bump below — a project already at the
	// current version must still gain the key the first time it upgrades on a
	// binary that knows about it. The recorded value always wins (decision 5),
	// so this never touches a config that already has the key, of any value.
	layoutBackfilled := ""
	if cfg.Layout == "" {
		resolved := cfg.ResolvedLayout()
		if err := config.SetLayoutInPlace(cfg.Path(), resolved); err != nil {
			return res, err
		}
		if err := verifyLayoutBackfilled(cfg.Path(), resolved); err != nil {
			return res, err
		}
		layoutBackfilled = resolved
		res.created(config.FileName + " (layout -> " + resolved + ")")
	}

	if cfg.PayloadVersion == payloadVersion {
		if layoutBackfilled == "" {
			res.skipped(config.FileName + " (already at " + payloadVersion + ")")
		}
		return res, nil
	}
	if err := stampVersion(cfg.Path(), payloadVersion, stampWrite, &res); err != nil {
		return res, err
	}
	return res, nil
}

// stampVersion records version in the pickle.toml at path, using write. It
// edits the one line rather than re-rendering: pickle.toml is the user's file,
// and neither install nor upgrade has any business touching their comments.
func stampVersion(path, version string, write func(path, version string) error, res *Result) error {
	if err := write(path, version); err != nil {
		return err
	}
	// Report the stamp only once it is confirmed on disk. A successful write is
	// not the same as an achieved effect, and a version this command claims to
	// have set but did not would stay wrong on every later run.
	if err := verifyStampedVersion(path, version); err != nil {
		return err
	}
	res.created(config.FileName + " (payload_version -> " + version + ")")
	return nil
}

// verifyStampedVersion re-reads the config and confirms it now carries want.
func verifyStampedVersion(path, want string) error {
	after, err := config.Load(path)
	if err != nil {
		return fmt.Errorf("re-read %s after stamping %s: %w", config.FileName, want, err)
	}
	if after.PayloadVersion != want {
		return fmt.Errorf("%s still reads payload_version = %q after stamping %q; set it by hand",
			config.FileName, after.PayloadVersion, want)
	}
	return nil
}

// verifyLayoutBackfilled re-reads the config and confirms it now carries
// want, mirroring verifyStampedVersion (T-108).
func verifyLayoutBackfilled(path, want string) error {
	after, err := config.Load(path)
	if err != nil {
		return fmt.Errorf("re-read %s after back-filling layout %s: %w", config.FileName, want, err)
	}
	if after.Layout != want {
		return fmt.Errorf("%s still has no layout = %q after back-filling it; set it by hand",
			config.FileName, want)
	}
	return nil
}

// UninstallOptions configures a single uninstall run.
type UninstallOptions struct {
	// DryRun computes and records what would be removed/stripped without
	// mutating the tree.
	DryRun bool
	// Purge also removes pickle.toml and the untouched tickets/ scaffold
	// (T-148), refusing up front if any work is found under tickets/.
	Purge bool
}

// Uninstall removes the installed skill dir, Claude symlinks and agent
// scaffolds, and strips the pickle marker block(s), leaving tickets/ and
// pickle.toml untouched so a later install/upgrade re-attaches cleanly. The
// payload is needed only to recognise a pristine opencode.jsonc (removed iff
// still byte-identical to the shipped template — a user-modified one is theirs
// and stays). Idempotent: re-running on an already-clean tree reports nothing
// removed.
func Uninstall(payload fs.FS, root string, opts UninstallOptions) (Result, error) {
	var res Result

	// The work check runs before any removal (T-148 decision 6): a refused
	// purge removes nothing, not even the skill dir.
	if opts.Purge {
		blockers, err := purgeBlockers(root)
		if err != nil {
			return res, err
		}
		if len(blockers) > 0 {
			return res, fmt.Errorf("--purge refused: tickets/ holds work install did not create (nothing was removed):\n  - %s",
				strings.Join(blockers, "\n  - "))
		}
	}

	// Sweep any pre-brine install left by an older pickle, so a new binary can
	// still fully remove an install made by an old one (T-074).
	if _, err := sweepLegacySkill(root, opts.DryRun, &res); err != nil {
		return res, err
	}

	skillDir := filepath.Join(root, filepath.FromSlash(SkillDir))
	if fi, err := os.Lstat(skillDir); err == nil {
		if opts.DryRun {
			// Name what the real run below would actually do to it, not just
			// that something will be removed: a symlink is unlinked, a real
			// directory is removed wholesale (T-042).
			if fi.Mode()&os.ModeSymlink != 0 {
				res.removed(SkillDir + " (dry-run, symlink)")
			} else {
				res.removed(SkillDir + "/ (dry-run)")
			}
		} else if fi.Mode()&os.ModeSymlink != 0 {
			// Never RemoveAll a symlink: that would delete the real skill/ tree
			// it points at (self-host). Remove the link itself only.
			if err := os.Remove(skillDir); err != nil {
				return res, fmt.Errorf("remove skill symlink: %w", err)
			}
			res.removed(SkillDir + " (symlink)")
		} else {
			if err := os.RemoveAll(skillDir); err != nil {
				return res, fmt.Errorf("remove skill dir: %w", err)
			}
			res.removed(SkillDir + "/")
		}
	}

	claudeLink := filepath.Join(root, filepath.FromSlash(ClaudeSkillLink))
	if _, err := os.Lstat(claudeLink); err == nil {
		isCopy := IsClaudeViewCopy(root)
		switch {
		case opts.DryRun && isCopy:
			res.removed(ClaudeSkillLink + " (dry-run, copy)")
		case opts.DryRun:
			res.removed(ClaudeSkillLink + " (dry-run)")
		case isCopy:
			if err := os.RemoveAll(claudeLink); err != nil {
				return res, fmt.Errorf("remove claude skill copy: %w", err)
			}
			res.removed(ClaudeSkillLink + " (copy)")
		default: // a symlink, or a checked-out placeholder file
			if err := os.Remove(claudeLink); err != nil {
				return res, fmt.Errorf("remove claude skill symlink: %w", err)
			}
			res.removed(ClaudeSkillLink)
		}
	}

	if !opts.DryRun && claudeViewParentInRoot(root) {
		for _, kind := range []string{"tmp", "old"} { // leftovers of a killed copy refresh
			if p := claudeViewScratch(root, kind); exists(p) {
				if err := os.RemoveAll(p); err != nil {
					return res, err
				}
				res.removed(filepath.ToSlash(filepath.Join(".claude", filepath.Base(p))))
			}
		}
	}

	if err := uninstallMarkerFile(filepath.Join(root, "AGENTS.md"), opts, &res); err != nil {
		return res, err
	}
	if err := uninstallMarkerFile(filepath.Join(root, "CLAUDE.md"), opts, &res); err != nil {
		return res, err
	}

	// Pi scaffolds (pickle-owned): removed when present. The .pi tree is pruned
	// only when left empty — user-written extensions keep their directories.
	for _, f := range PiScaffolds {
		dst := filepath.Join(root, filepath.FromSlash(f.Installed))
		if _, err := os.Lstat(dst); err != nil {
			continue
		}
		if opts.DryRun {
			res.removed(f.Installed + " (dry-run)")
			continue
		}
		if err := os.Remove(dst); err != nil {
			return res, fmt.Errorf("remove %s: %w", f.Installed, err)
		}
		res.removed(f.Installed)
	}
	if !opts.DryRun {
		// os.Remove fails on a non-empty dir — exactly the contract wanted here.
		_ = os.Remove(filepath.Join(root, filepath.FromSlash(PiExtensionsDir)))
		_ = os.Remove(filepath.Join(root, ".pi"))
	}

	// Hooks (pickle-owned, recognised by their marker). Absent, foreign and
	// non-git trees are all normal here: uninstall runs on trees that never had
	// a hook, so only an owned one is reported.
	if hresults, err := hook.UninstallAll(root, opts.DryRun); err != nil {
		return res, err
	} else {
		for _, hres := range hresults {
			switch {
			case hres.Would:
				res.removed(hookLabel(root, hres.Path) + " (dry-run)")
			case hres.Changed:
				res.removed(hookLabel(root, hres.Path))
			case hres.Kind == hook.KindForeign:
				res.skipped(hookLabel(root, hres.Path) + " (not pickle's, left in place)")
			}
		}
	}

	// opencode.jsonc: removed only while still byte-identical to the shipped
	// template. Anything else is the user's config — pickle wrote it whole at
	// most once and never merges, so an edited file must survive.
	ocDst := filepath.Join(root, OpencodeConfigFile)
	if cur, err := os.ReadFile(ocDst); err == nil {
		tmpl, terr := fs.ReadFile(payload, OpencodeAsset)
		if terr == nil && bytes.Equal(cur, tmpl) {
			if opts.DryRun {
				res.removed(OpencodeConfigFile + " (dry-run)")
			} else if err := os.Remove(ocDst); err != nil {
				return res, fmt.Errorf("remove %s: %w", OpencodeConfigFile, err)
			} else {
				res.removed(OpencodeConfigFile)
			}
		} else {
			res.skipped(OpencodeConfigFile + " (user-modified, left in place)")
		}
	}

	if opts.Purge {
		if err := purgeScaffold(root, opts, &res); err != nil {
			return res, err
		}
	}
	return res, nil
}

// purgeAllowed reports whether rel (slash-separated, under tickets/) is a file
// install itself created and nobody has touched since (T-148 decision 6).
// BOARD.md is generated, so any content is regenerable; NOTES.md and README.md
// count only while byte-identical to what install wrote. Finder's .DS_Store is
// allowed too, directly in tickets/ or a status dir (T-152), though install never
// wrote it.
func purgeAllowed(root, rel string) bool {
	// Finder's .DS_Store, directly in tickets/ or a status dir only (T-152): one
	// inside an unknown dir leaves that dir a blocker.
	if dir, base := path.Split(rel); base == ".DS_Store" {
		if dir == "tickets/" {
			return true
		}
		for _, s := range flow.Default().States() {
			if dir == "tickets/"+s.Dir+"/" {
				return true
			}
		}
		return false
	}
	switch rel {
	case "tickets/BOARD.md":
		return true
	case "tickets/NOTES.md", "tickets/README.md":
		want := notesScaffold
		if rel == "tickets/README.md" {
			want = ticketsReadme
		}
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		return err == nil && string(b) == want
	}
	for _, s := range flow.Default().States() {
		if rel == "tickets/"+s.Dir || rel == "tickets/"+s.Dir+"/.gitkeep" {
			return true
		}
	}
	return false
}

// purgeBlockers lists every path under tickets/ that --purge may not delete:
// tickets, an edited NOTES.md/README.md, or any unknown file.
func purgeBlockers(root string) ([]string, error) {
	var blockers []string
	tdir := filepath.Join(root, "tickets")
	// A symlink anywhere in tickets/ (tickets/ itself included) points the
	// removals outside the tree install created, so it is never purged.
	if fi, err := os.Lstat(tdir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	} else if !fi.IsDir() {
		return []string{"tickets (not a plain directory)"}, nil
	}
	err := filepath.WalkDir(tdir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.Type()&fs.ModeSymlink != 0 {
			blockers = append(blockers, rel+" (symlink)")
			return nil
		}
		if path == tdir || purgeAllowed(root, rel) {
			return nil
		}
		if d.IsDir() {
			// An unknown dir is reported once, by the files inside it; an
			// empty one is still a blocker of its own.
			if entries, _ := os.ReadDir(path); len(entries) > 0 {
				return nil
			}
		}
		blockers = append(blockers, rel)
		return nil
	})
	return blockers, err
}

// purgeScaffold removes, on top of plain uninstall, what install created
// (T-148 decision 7): pickle.toml, the allowlisted tickets/ scaffold, and an
// AGENTS.md/CLAUDE.md left empty (or holding only injectMarker's title header)
// once the marker is stripped. purgeBlockers has already vouched for tickets/.
// The agent dirs are pruned with os.Remove only, so a non-empty one survives.
func purgeScaffold(root string, opts UninstallOptions, res *Result) error {
	rm := func(label string, path string) error {
		if _, err := os.Lstat(path); err != nil {
			return nil
		}
		if opts.DryRun {
			res.removed(label + " (dry-run)")
			return nil
		}
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("remove %s: %w", label, err)
		}
		res.removed(label)
		return nil
	}

	if err := rm(config.FileName, filepath.Join(root, config.FileName)); err != nil {
		return err
	}
	for _, f := range []string{"BOARD.md", "NOTES.md", "README.md"} {
		if err := rm("tickets/"+f, filepath.Join(root, "tickets", f)); err != nil {
			return err
		}
	}
	tdir := filepath.Join(root, "tickets")
	if exists(tdir) {
		states := flow.Default().States()
		if !opts.DryRun {
			for _, s := range states {
				dir := filepath.Join(tdir, s.Dir)
				_ = os.Remove(filepath.Join(dir, ".gitkeep"))
				_ = os.Remove(filepath.Join(dir, ".DS_Store"))
				if err := os.Remove(dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
					return err
				}
			}
		}
		if !opts.DryRun {
			_ = os.Remove(filepath.Join(tdir, ".DS_Store"))
		}
		if err := rm(fmt.Sprintf("tickets/ (%d status dirs)", len(states)), tdir); err != nil {
			return err
		}
	}

	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		path := filepath.Join(root, name)
		fi, err := os.Lstat(path)
		if err != nil || !fi.Mode().IsRegular() {
			continue // absent, or a symlink plain uninstall already handled
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(b)
		if bi, ei, ok := markerSpan(text); ok {
			text = stripMarkerText(text, bi, ei)
		}
		if t := strings.TrimSpace(text); t == "" || t == "# "+MarkerTitle {
			if err := rm(name, path); err != nil {
				return err
			}
		}
	}

	if !opts.DryRun {
		for _, d := range []string{".agents/skills", ".agents", ".claude/skills", ".claude"} {
			_ = os.Remove(filepath.Join(root, filepath.FromSlash(d)))
		}
	}
	return nil
}

// uninstallMarkerFile handles one AGENTS.md/CLAUDE.md: a symlink (CLAUDE.md ->
// AGENTS.md) is removed outright; a regular file has its marker block stripped
// (leaving the rest of the file, and the file itself, in place). Absent files
// are skipped.
func uninstallMarkerFile(path string, opts UninstallOptions, res *Result) error {
	rel := filepath.Base(path)
	fi, err := os.Lstat(path)
	if err != nil {
		return nil // absent — nothing to do
	}
	// A checked-out placeholder stands in for the symlink, so it goes the same way.
	if fi.Mode()&os.ModeSymlink != 0 || IsLinkPlaceholder(path, ClaudeMDTarget) {
		if opts.DryRun {
			res.removed(rel + " (symlink, dry-run)")
			return nil
		}
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("remove %s symlink: %w", rel, err)
		}
		res.removed(rel + " (symlink)")
		return nil
	}
	if opts.DryRun {
		existing, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if _, _, ok := markerSpan(string(existing)); ok {
			res.removed(rel + " (marker, dry-run)")
		} else {
			res.skipped(rel + " (no marker)")
		}
		return nil
	}
	return stripMarker(path, res)
}

// SkillDrift lists where an installed skill directory differs from the payload,
// as slash-separated paths relative to it; a directory ends in "/". A missing or
// extra directory is listed once, without its contents.
type SkillDrift struct{ Changed, Missing, Extra []string }

// Any reports whether there is any difference at all.
func (d SkillDrift) Any() bool {
	return len(d.Changed)+len(d.Missing)+len(d.Extra) > 0
}

// CompareSkill reports whether root's skill directory exists and, if so, what
// replacing it wholesale — the wipe-then-recopy install and upgrade perform
// unconditionally — would change on disk (T-120 decision 1): file contents,
// but also entry *type* (a payload file swapped for a symlink, or a file where
// a payload directory belongs, or vice versa) and directory presence. It
// writes nothing. copyPayload picks its label from the answer and doctor names
// the paths (T-161), so doctor warns exactly when upgrade would change
// something.
//
// Two things are deliberately not compared. Permission bits: writeSkillPayload
// creates every entry at 0o644/0o755 *before* umask, so there is no stable
// mode to compare against — asserting one would report a difference forever
// on a machine with a stricter umask. Mtimes: the wipe and rewrite happen
// whatever this reports, so a run labelled "current" still changes them; that
// is the one documented exception to what "current" means (see the user
// manual).
//
// An entry on disk that cannot be read is Changed, never an error (T-013
// review, B4): this runs before the wipe, so an error escaping here would
// abort the whole upgrade over an entry the wipe is about to remove. err is
// only ever a problem with the embedded payload.
func CompareSkill(payload fs.FS, root string) (existed bool, drift SkillDrift, err error) {
	dst := filepath.Join(root, filepath.FromSlash(SkillDir))
	info, statErr := os.Lstat(dst)
	if os.IsNotExist(statErr) {
		return false, drift, nil
	}
	if statErr != nil || !info.IsDir() {
		// Unreadable, or not a directory: nothing to compare inside it. If the
		// tree really is unusable, RemoveAll reports that against the operation
		// the user asked for.
		drift.Changed = append(drift.Changed, "./")
		return true, drift, nil
	}

	sub, err := fs.Sub(payload, "skill")
	if err != nil {
		return true, drift, fmt.Errorf("locate embedded skill: %w", err)
	}

	// shipped holds every payload entry, "." included, and whether it is a
	// directory, so the disk walk below can tell what does not belong.
	shipped := map[string]bool{}
	err = fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		shipped[p] = d.IsDir()
		if p == "." {
			return nil // dst itself — already confirmed to be a directory
		}
		target := filepath.Join(dst, filepath.FromSlash(p))
		// Lstat, so entry type comes before contents: a symlink is a change
		// whatever the bytes behind it read back as.
		ti, statErr := os.Lstat(target)
		if d.IsDir() {
			switch {
			case os.IsNotExist(statErr):
				drift.Missing = append(drift.Missing, p+"/")
			case statErr != nil || !ti.IsDir():
				drift.Changed = append(drift.Changed, p+"/")
			default:
				return nil
			}
			return fs.SkipDir
		}
		if os.IsNotExist(statErr) {
			drift.Missing = append(drift.Missing, p)
			return nil
		}
		if statErr != nil || !ti.Mode().IsRegular() {
			drift.Changed = append(drift.Changed, p)
			return nil
		}
		data, err := fs.ReadFile(sub, p)
		if err != nil {
			return err
		}
		cur, readErr := os.ReadFile(target)
		if readErr != nil || !bytes.Equal(cur, data) {
			drift.Changed = append(drift.Changed, p)
		}
		return nil
	})
	if err != nil {
		return true, drift, err
	}

	// The callback never returns a real error, so neither does the walk.
	_ = filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(dst, p) // p is always under dst
		rel = filepath.ToSlash(rel)
		if err != nil { // a shipped directory that cannot be listed
			drift.Changed = append(drift.Changed, rel+"/")
			return nil
		}
		shippedDir, ok := shipped[rel]
		if !d.IsDir() {
			if !ok {
				drift.Extra = append(drift.Extra, rel)
			}
			return nil
		}
		if !ok {
			drift.Extra = append(drift.Extra, rel+"/")
		}
		if !shippedDir { // extra, or already Changed: a file belongs here
			return fs.SkipDir
		}
		return nil
	})
	return true, drift, nil
}

// writeSkillPayload copies the embedded skill tree into dst, creating
// directories as needed. It performs no comparison against what (if
// anything) is already there — callers determine the created/refreshed/
// current label via CompareSkill themselves, calling it before any mutation
// of dst.
func writeSkillPayload(payload fs.FS, dst string) error {
	sub, err := fs.Sub(payload, "skill")
	if err != nil {
		return fmt.Errorf("locate embedded skill: %w", err)
	}
	return fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dst, filepath.FromSlash(p))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := fs.ReadFile(sub, p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// copyPayload replaces root/.agents/skills/brine wholesale with the embedded
// skill tree — comparing first, then wiping, then writing — so the summary
// can honestly say created, refreshed, or current (T-013 item 2) while the
// tree itself always ends up an exact copy of the payload, whatever drifted
// state it started in. If that path already exists as a symlink (a
// dev/self-host link), it is left untouched entirely: this is what protects
// a self-hosted skill/ tree from being deleted through the link.
//
// The comparison runs *before* the wipe, never after (T-013 item 8's
// mechanism constraint): once dst is removed, a presence check can no longer
// tell a byte-identical no-op run from a fresh install, so the diff has to be
// captured here, not inferred from an already-emptied directory.
//
// The wipe itself is never gated on that comparison (T-013 review, B1): it is
// not an optimisation to skip when the bytes happen to match, it is what
// removes files the new payload dropped and repairs a tampered tree — a
// stale directory, a payload entry swapped for a symlink, a file left where a
// directory belongs. CompareSkill now sees all of that (T-120), but
// the wipe would still run unconditionally even if it did not: the captured
// (existed, drift) decides the label only, never whether the write
// happens. Both Run and Upgrade call this one function for the real-directory
// case, so the two commands cannot drift in either the wording or the
// behaviour (decision 4, T-013 review N6) — Upgrade's symlink branches call
// it too, for the label alone, since SkillLinked already made it a no-op.
func copyPayload(payload fs.FS, root string, res *Result) error {
	dst := filepath.Join(root, filepath.FromSlash(SkillDir))
	// SkillLinked(root) is an in-package call to the exact same predicate
	// (same dst, same Lstat-then-mode test); copyPayload needs only the mode
	// answer, never Lstat's FileInfo for anything else (T-042 item 4).
	if SkillLinked(root) {
		res.skipped(SkillDir + " (existing symlink)")
		return nil
	}
	existed, drift, err := CompareSkill(payload, root)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dst); err != nil {
		return fmt.Errorf("refresh skill payload: %w", err)
	}
	if err := writeSkillPayload(payload, dst); err != nil {
		return fmt.Errorf("copy payload: %w", err)
	}
	res.labelSkillDir(existed, drift.Any())
	return nil
}

// scaffoldTickets creates every status dir the definition names, each with a
// .gitkeep so empty dirs survive git. Install always scaffolds the default
// flow (brine): there is no flow-selection option yet, and pickle.toml has not
// been written at this point in Run, so there is no configured flow to resolve.
func scaffoldTickets(root string, res *Result) error {
	def := flow.Default()
	anyCreated := false
	for _, s := range def.States() {
		dir := filepath.Join(root, "tickets", s.Dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		keep := filepath.Join(dir, ".gitkeep")
		if _, err := os.Stat(keep); err == nil {
			continue
		}
		if err := os.WriteFile(keep, nil, 0o644); err != nil {
			return err
		}
		anyCreated = true
	}
	if anyCreated {
		res.created(fmt.Sprintf("tickets/ (%d status dirs)", len(def.States())))
	} else {
		res.skipped(fmt.Sprintf("tickets/ (%d status dirs, already scaffolded)", len(def.States())))
	}
	return nil
}

// writeBoard seeds tickets/BOARD.md as a fresh render of the (normally empty)
// ticket tree — only if absent, to preserve instance data. The board is a
// generated artifact (T-044): there is no skeleton to copy.
func writeBoard(root string, cfg *config.Config, res *Result) error {
	dst := filepath.Join(root, "tickets", "BOARD.md")
	if _, err := os.Stat(dst); err == nil {
		res.skipped("tickets/BOARD.md (exists)")
		return nil
	}
	def := flow.ForName(cfg.FlowName())
	tickets, _ := ticket.LoadAll(def, root)
	out := board.Render(def, tickets, cfg, time.Now().Format("2006-01-02"))
	if err := os.WriteFile(dst, []byte(out), 0o644); err != nil {
		return err
	}
	res.created("tickets/BOARD.md")
	return nil
}

// notesScaffold is the initial tickets/NOTES.md: the home for the hand-written
// prose the generated board cannot carry.
const notesScaffold = "# Notes\n\n" +
	"Hand-written planning notes live here — triage records, parked-ticket notes,\n" +
	"cross-ticket decisions, dependency rationale. `BOARD.md` is generated from the\n" +
	"ticket files (run `pickle board sync`), so nothing hand-written survives there.\n"

// writeNotes scaffolds tickets/NOTES.md — only if absent, like the board.
func writeNotes(root string, res *Result) error {
	dst := filepath.Join(root, "tickets", "NOTES.md")
	if _, err := os.Stat(dst); err == nil {
		res.skipped("tickets/NOTES.md (exists)")
		return nil
	}
	if err := os.WriteFile(dst, []byte(notesScaffold), 0o644); err != nil {
		return err
	}
	res.created("tickets/NOTES.md")
	return nil
}

// writeTicketsReadme writes the short pointer README into tickets/ — only if absent.
func writeTicketsReadme(root string, res *Result) error {
	dst := filepath.Join(root, "tickets", "README.md")
	if _, err := os.Stat(dst); err == nil {
		res.skipped("tickets/README.md (exists)")
		return nil
	}
	if err := os.WriteFile(dst, []byte(ticketsReadme), 0o644); err != nil {
		return err
	}
	res.created("tickets/README.md")
	return nil
}

// writeConfig writes pickle.toml with the first child registered — only if absent.
// It returns a config to render the marker block from (loaded from disk when the
// file already existed). An existing file at another version is left for Run to
// stamp and report.
func writeConfig(root, payloadVersion string, opts Options, res *Result) (*config.Config, error) {
	dst := filepath.Join(root, config.FileName)
	if _, err := os.Stat(dst); err == nil {
		cfg, err := config.Load(dst)
		if err == nil && cfg.PayloadVersion == payloadVersion {
			res.skipped(config.FileName + " (exists)")
		}
		return cfg, err
	}
	layout := config.LayoutUmbrella
	if opts.InTree {
		layout = config.LayoutInTree
	}
	cfg := &config.Config{
		PayloadVersion: payloadVersion,
		Layout:         layout,
		Commit: config.CommitPolicy{
			OverarchingAuto:   config.DefaultOverarchingAuto,
			ChildPublishGated: config.DefaultChildPublishGated,
		},
	}
	// ProjectPath == "" (T-108 decision 2): the umbrella layout's fresh-install
	// state registers no child at all; `pickle project add` registers the
	// first one afterwards.
	if opts.ProjectPath != "" {
		if err := cfg.AddProject(firstChild(opts)); err != nil {
			return nil, err
		}
	}
	if err := cfg.Save(dst); err != nil {
		return nil, err
	}
	res.created(config.FileName)
	return cfg, nil
}

// symlink is os.Symlink, swappable so tests can stand in for a filesystem —
// or a Windows account without Developer Mode — that refuses symlinks.
var symlink = os.Symlink

// ensureSymlink creates or repairs a relative symlink at link pointing to target.
// It errors if a real (non-symlink) file or directory blocks the path. When the
// symlink itself cannot be created and fallback is non-nil, fallback(err) runs
// instead and its result is returned (T-143).
func ensureSymlink(link, target string, res *Result, fallback func(error) error) error {
	rel := link
	if wd, err := os.Getwd(); err == nil {
		if r, err := filepath.Rel(wd, link); err == nil {
			rel = r
		}
	}
	if fi, err := os.Lstat(link); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			// Windows stores the target with backslashes.
			if cur, _ := os.Readlink(link); filepath.ToSlash(cur) == target {
				res.skipped(rel + " (symlink ok)")
				return nil
			}
			if err := os.Remove(link); err != nil {
				return err
			}
		} else {
			return fmt.Errorf("%s exists and is not a symlink; refusing to replace", rel)
		}
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	if err := symlink(target, link); err != nil {
		if fallback != nil {
			return fallback(err)
		}
		return err
	}
	res.created(rel + " -> " + target)
	return nil
}

// ensureClaudeView creates or refreshes the Claude view of the skill: a
// symlink to SkillDir where the OS allows one, otherwise a sentinel-marked
// copy of it (T-143 decision 4). An existing copy is moved aside and the
// symlink tried again, so a project that gains symlink support converges on
// the link; the old copy is restored if no new view lands. A checked-out link
// placeholder is replaced. Nothing is touched unless the view's parent
// resolves inside root.
func ensureClaudeView(root string, res *Result) (err error) {
	link := filepath.Join(root, filepath.FromSlash(ClaudeSkillLink))
	refreshed := false
	switch {
	case IsClaudeViewCopy(root):
		aside := claudeViewScratch(root, "old")
		if err := os.RemoveAll(aside); err != nil {
			return err
		}
		// A rename moves the whole copy or nothing (a locked file on Windows
		// fails it cleanly), where RemoveAll could stop halfway with the
		// sentinel already gone (re-review D2).
		if err := os.Rename(link, aside); err != nil {
			return fmt.Errorf("move %s aside: %w", ClaudeSkillLink, err)
		}
		refreshed = true
		defer func() {
			if _, lerr := os.Lstat(link); err != nil && os.IsNotExist(lerr) {
				if rerr := os.Rename(aside, link); rerr != nil {
					err = fmt.Errorf("%w (restoring the previous copy from %s also failed: %v)", err, aside, rerr)
				}
			}
		}()
	case claudeViewParentInRoot(root) && IsLinkPlaceholder(link, ClaudeSkillTarget):
		if err := os.Remove(link); err != nil {
			return err
		}
		res.note(ClaudeSkillLink + " was a symlink placeholder (checked out without core.symlinks); replaced")
	}
	defer func() {
		if err == nil && claudeViewParentInRoot(root) {
			// A new view landed: drop the parked copy, and anything a killed
			// run left behind. A leftover that will not go is retried next run.
			_ = os.RemoveAll(claudeViewScratch(root, "old"))
		}
	}()
	return ensureSymlink(link, ClaudeSkillTarget, res, func(err error) error {
		if cerr := writeClaudeViewCopy(root, link); cerr != nil {
			return fmt.Errorf("%s: symlink unavailable (%s), and copying failed: %w", ClaudeSkillLink, linkErr(err), cerr)
		}
		label := " (copy — symlink unavailable: "
		if refreshed {
			// ponytail: re-copied on every run, so this reports a refresh even
			// when nothing changed; compare first (as copyPayload does) if that noise matters.
			label = " (copy refreshed — symlink unavailable: "
		}
		res.created(ClaudeSkillLink + label + linkErr(err) + ")")
		return nil
	})
}

// writeClaudeViewCopy copies SkillDir to link by way of a staging directory
// (claudeViewScratch "tmp"), writing the sentinel last and renaming the result
// into place, so a copy
// that fails partway never carries the sentinel and is never taken for
// pickle's (T-143 decision 4).
func writeClaudeViewCopy(root, link string) error {
	if !claudeViewParentInRoot(root) {
		return fmt.Errorf("%s resolves outside the project; refusing to write there", filepath.Dir(ClaudeSkillLink))
	}
	tmp := claudeViewScratch(root, "tmp")
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	err := os.CopyFS(tmp, os.DirFS(filepath.Join(root, filepath.FromSlash(SkillDir))))
	if err == nil {
		err = os.WriteFile(filepath.Join(tmp, ClaudeViewSentinel), []byte(claudeViewSentinelBody), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp, link)
	}
	if err != nil {
		_ = os.RemoveAll(tmp)
	}
	return err
}

// claudeViewScratch is where ensureClaudeView stages a new copy ("tmp") or
// parks the old one ("old"). It sits in .claude/, not .claude/skills/, so a
// leftover from a killed run is never picked up as a second skill.
func claudeViewScratch(root, kind string) string {
	return filepath.Join(root, ".claude", ".brine.pickle-"+kind)
}

// claudeRefreshKilled reports whether a refresh of pickle's copy stopped
// between moving the old one aside and landing the new one. Anything now at the
// view path, or a parent that leads outside root, is not pickle's to touch.
func claudeRefreshKilled(root string) bool {
	return exists(claudeViewScratch(root, "old")) &&
		!exists(filepath.Join(root, filepath.FromSlash(ClaudeSkillLink))) &&
		claudeViewParentInRoot(root)
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

const claudeViewSentinelBody = "Written by pickle: this directory is a copy of " + SkillDir + ", made because\n" +
	"symlinks are unavailable here. `pickle upgrade` replaces it wholesale; do not edit it.\n"

// claudeViewParentInRoot reports whether the Claude view's parent directory
// (.claude/skills), with every symlink resolved, lies inside root. A view
// reached through a symlinked parent belongs to whatever the link points at,
// so pickle never removes or replaces it (T-143 decision 4).
func claudeViewParentInRoot(root string) bool {
	parent, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(filepath.Dir(ClaudeSkillLink))))
	if err != nil {
		return false
	}
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(base, parent)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// linkErr trims a symlink failure to its cause; os.LinkError's own text
// repeats both paths, which the caller's message already names.
func linkErr(err error) string {
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Err.Error()
	}
	return err.Error()
}

// IsClaudeViewCopy reports whether root's Claude view is pickle's copy: a
// real directory carrying ClaudeViewSentinel, under a parent that resolves
// inside root. Anything else at that path is not pickle's to remove.
func IsClaudeViewCopy(root string) bool {
	link := filepath.Join(root, filepath.FromSlash(ClaudeSkillLink))
	fi, err := os.Lstat(link)
	if err != nil || !fi.IsDir() || !claudeViewParentInRoot(root) {
		return false
	}
	_, err = os.Lstat(filepath.Join(link, ClaudeViewSentinel))
	return err == nil
}

// IsLinkPlaceholder reports whether path is a regular file standing in for a
// symlink to target: what git checks out for a committed link under
// core.symlinks=false (Git for Windows' default) — a small file whose only
// content is the link target (T-143 decision 9).
func IsLinkPlaceholder(path, target string) bool {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 4096 {
		return false
	}
	b, err := os.ReadFile(path)
	return err == nil && filepath.ToSlash(strings.TrimSpace(string(b))) == target
}

// regularWithMarker reports whether path is a regular file (not a symlink)
// that already carries the pickle marker block.
func regularWithMarker(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	_, ok := InstalledMarkerBody(path)
	return ok
}

// markerSpan locates the pickle-managed block within text, returning the byte
// offsets of MarkerBegin and MarkerEnd. ok is false when either delimiter is
// absent, or when they are present but out of order (MarkerEnd before
// MarkerBegin) — a malformed file has no marker block, not a backwards one.
// This is the single predicate every marker-scanning site routes through, so a
// dry-run and its real run can never disagree about whether a block exists.
func markerSpan(text string) (bi, ei int, ok bool) {
	bi = strings.Index(text, MarkerBegin)
	ei = strings.Index(text, MarkerEnd)
	return bi, ei, bi >= 0 && ei > bi
}

// InstalledMarkerBody reads path and returns the trimmed content of its
// pickle-managed block (between MarkerBegin and MarkerEnd, exclusive, with
// leading/trailing newlines trimmed) — exactly what MarkerBlock would need to
// equal for the file to be current. ok is false when the file is unreadable or
// carries no valid marker pair (see markerSpan); doctor uses this for both the
// presence check and the drift comparison.
func InstalledMarkerBody(path string) (body string, ok bool) {
	existing, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	text := string(existing)
	bi, ei, spanOK := markerSpan(text)
	if !spanOK {
		return "", false
	}
	return strings.Trim(text[bi+len(MarkerBegin):ei], "\n"), true
}

// injectMarker replaces the pickle-managed block in path (between markerBegin and
// markerEnd) with block, or appends it if the markers are absent. When the file
// does not exist it is created with a minimal title header.
func injectMarker(path, title, block string, res *Result) error {
	rel := filepath.Base(path)
	wrapped := MarkerBegin + "\n" + block + "\n" + MarkerEnd

	existing, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		content := "# " + title + "\n\n" + wrapped + "\n"
		if err := atomicfile.WriteFile(path, []byte(content)); err != nil {
			return err
		}
		res.created(rel + " (marker)")
		return nil
	}
	if err != nil {
		return err
	}

	text := string(existing)
	if bi, ei, ok := markerSpan(text); ok {
		out := text[:bi] + wrapped + text[ei+len(MarkerEnd):]
		if out == text {
			res.skipped(rel + " (marker current)")
			return nil
		}
		if err := atomicfile.WriteFile(path, []byte(out)); err != nil {
			return err
		}
		res.created(rel + " (marker updated)")
		return nil
	}

	out := strings.TrimRight(text, "\n") + "\n\n" + wrapped + "\n"
	if err := atomicfile.WriteFile(path, []byte(out)); err != nil {
		return err
	}
	res.created(rel + " (marker appended)")
	return nil
}

// stripMarker removes the pickle-managed block (MarkerBegin…MarkerEnd, inclusive)
// from path, along with any blank line(s) left orphaned immediately around it —
// the inverse of injectMarker. An absent file, or one without a marker pair, is
// left untouched (skipped, not an error). The file itself is never deleted, even
// if stripping the marker leaves it empty.
func stripMarker(path string, res *Result) error {
	rel := filepath.Base(path)
	existing, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		res.skipped(rel + " (absent)")
		return nil
	}
	if err != nil {
		return err
	}

	text := string(existing)
	bi, ei, ok := markerSpan(text)
	if !ok {
		res.skipped(rel + " (no marker)")
		return nil
	}
	out := stripMarkerText(text, bi, ei)
	if err := atomicfile.WriteFile(path, []byte(out)); err != nil {
		return err
	}
	res.removed(rel + " (marker stripped)")
	return nil
}

// stripMarkerText returns text with the marker span [bi, ei+len(MarkerEnd))
// removed, along with the blank lines it orphans.
func stripMarkerText(text string, bi, ei int) string {
	before := strings.TrimRight(text[:bi], "\n")
	after := strings.TrimLeft(text[ei+len(MarkerEnd):], "\n")
	switch {
	case before == "" && after == "":
		return ""
	case before == "":
		return after
	case after == "":
		return before + "\n"
	default:
		return before + "\n\n" + after
	}
}

// MarkerBlock builds the pickle-managed AGENTS.md content from cfg (CLAUDE.md's
// block is ClaudeImportBlock instead, T-146). It
// is exported so internal/doctor can render the canonical form to compare
// against what is actually installed (drift detection).
//
// Everything the block states about the children — their commands, branch
// prefixes, WIP limits — is rendered from pickle.toml rather than hardcoded, so
// regenerating the block cannot silently drop project-specific facts. Content
// that is *not* derivable from the config does not belong between the markers;
// it belongs in the surrounding file, which pickle never touches.
func MarkerBlock(cfg *config.Config) string {
	px := markerPrefix(cfg)
	var names []string
	for _, p := range cfg.Projects {
		names = append(names, "`"+p.Name+"`")
	}
	children := strings.Join(names, ", ")
	if children == "" {
		children = "(none yet — register with `pickle project add`)"
	}

	// One line per child throughout: uniform for any number of children, and
	// no wording that only reads correctly when there happens to be one.
	def := flow.ForName(cfg.FlowName())
	wipStates := def.WIPStates()
	var commands, branches, wip strings.Builder
	for _, p := range cfg.Projects {
		var cmds []string
		for _, c := range []struct{ label, cmd string }{
			{"build", p.Build}, {"test", p.Test}, {"lint", p.Lint}, {"docs", p.Docs},
		} {
			if c.cmd != "" {
				cmds = append(cmds, c.label+" `"+c.cmd+"`")
			}
		}
		if len(cmds) > 0 {
			fmt.Fprintf(&commands, "\n  - `%s`: %s", p.Name, strings.Join(cmds, " · "))
		}
		fmt.Fprintf(&branches, "\n  - `%s`: `%s%s-NNN-<slug>`", p.Name, p.BranchPrefix, p.Prefix())
		var limits []string
		for _, s := range wipStates {
			if limit, ok := p.WIPLimitFor(s.WIPKey); ok {
				limits = append(limits, fmt.Sprintf("`%s/` ≤ %d", s.Dir, limit))
			}
		}
		fmt.Fprintf(&wip, "\n  - `%s`: %s", p.Name, strings.Join(limits, " · "))
	}
	commandsBullet := ""
	if commands.Len() > 0 {
		commandsBullet = "\n- **Commands** (each child's, from `pickle.toml`):" + commands.String()
	}
	// branchesBullet and wipLine mirror commandsBullet's empty-case guard
	// (T-108 rework, finding F4): with no child registered yet — the umbrella
	// layout's fresh-install state — branches.String()/wip.String() are empty,
	// and appending them after a bare "Branch per child:"/"per child):" left a
	// colon with nothing after it in every plain `pickle install`. Naming the
	// same fix as the children fallback above keeps all three bullets legible
	// in that state instead of only the one that already handled it.
	branchesBullet := " Branch per child:" + branches.String()
	wipLine := "- **WIP limits** (per child):" + wip.String()
	if len(cfg.Projects) == 0 {
		branchesBullet = " No children registered yet — see above."
		wipLine = "- **WIP limits** (per child): (none yet — see above)"
	}

	childPolicy := "Child-projects are **publish-gated**: local WIP commits are encouraged;\n" +
		"  **no push / no merge request without explicit user approval**; after approval, finalize\n" +
		"  (squash or keep history) + push + open the MR — **in regular brine, merging is always the human's**."
	if !cfg.Commit.ChildPublishGated {
		childPolicy = "Child-projects are **not publish-gated**: commit and push as the work\n" +
			"  needs, and open the merge request when it is ready — **in regular brine, merging is always the human's**."
	}
	overarching := "Overarching bookkeeping (tickets, board, docs) may be committed automatically,\n" +
		"  always with **explicit pathspecs**"
	if !cfg.Commit.OverarchingAuto {
		overarching = "Overarching bookkeeping (tickets, board, docs) is committed only when the\n" +
			"  user asks, and always with **explicit pathspecs**"
	}

	// The base-branch bookkeeping rule binds whichever repository holds
	// tickets/, not a layout name (T-109, review 2 R1): under umbrella that is
	// the overarching project, not any child, so a child's feature branch can
	// never fork the board, but the overarching project's own branches remain
	// bound exactly as an in-tree child's would — review 1 found the first cut
	// of this render claimed the rule was inert for the whole layout, which a
	// throwaway install disproved (the guard refused a feature-branch commit in
	// the overarching repo, there named to match a registered child's
	// branch_prefix). Review 3 (S1) found that fix over-corrected into the
	// opposite claim — that the hooks always catch it there — which the same
	// predicate (onFeatureBranch, internal/hook) disproves for any overarching
	// branch name that does not happen to match a registered prefix: the guard
	// has no way to tell "this project's own branch" from "an unrelated branch"
	// except by that name. This render now states the discipline and hedges the
	// guard's coverage of it, rather than asserting either extreme.
	commitsLandBullet := "- **Where commits land.** Code goes on the child's feature branch. The board lives in\n" +
		"  the overarching project, a different repository from every child, so no **child's** feature\n" +
		"  branch can fork it. Ticket and board bookkeeping is still committed on **this** project's\n" +
		"  base branch: this project uses the `umbrella` layout, so a feature branch cut in a child\n" +
		"  never carries it, but one cut in the overarching project itself would. `pickle hooks install`\n" +
		"  run here catches that only when this project's own branch happens to match a registered\n" +
		"  child's `branch_prefix` — not guaranteed under `umbrella` — so the discipline rests on the\n" +
		"  operator here, with the hook as a bonus rather than a backstop. (Projects using the\n" +
		"  `in-tree` layout keep bookkeeping off every child's feature branches instead, and there the\n" +
		"  hooks see every branch that carries the hazard, since a ticket's branch always carries the\n" +
		"  configured prefix — rules §0.)"
	if cfg.ResolvedLayout() == config.LayoutInTree {
		commitsLandBullet = "- **Where commits land.** Code goes on the child's feature branch; **ticket and board\n" +
			"  bookkeeping is committed on the base branch**, never on a feature branch — a squash-merge\n" +
			"  folds or drops it and the board then disagrees with the tickets it indexes. This covers a\n" +
			"  review's own moves too, and it is why a reviewer on a feature branch reads the ticket from\n" +
			"  the base branch. This project uses the `in-tree` layout, where the board and the code share\n" +
			"  one repository, which is what makes the rule load-bearing here.\n" +
			"  `pickle hooks install` enforces it locally, once per clone: a `pre-commit`\n" +
			"  hook refuses the commit, and a `pre-push` hook refuses the push if it still slipped through\n" +
			"  (bypass either with `--no-verify`)."
	}

	return "## Brine (start here)\n" +
		"\n" +
		"**Start at [`tickets/BOARD.md`](tickets/BOARD.md)** — the generated index of every ticket by\n" +
		"status. No feature is built directly from a chat message or a raw idea — work enters only as a\n" +
		"ticket whose Implementation Plan has met the READY gate. A *review finding* is different: it\n" +
		"earns a **disposition** (rules §5), and most are resolved without a new ticket.\n" +
		"\n" +
		"- The flow engine is the **brine skill** at `.agents/skills/brine/`. It holds\n" +
		"  the rules (`resources/tickets-README.md`), the ticket template\n" +
		"  (`resources/TEMPLATE.md`), and the review protocol\n" +
		"  (`resources/review-protocol.md`). Agents that read `.agents/skills/` find it there\n" +
		"  directly; `pickle install --agent claude` adds a `.claude/skills/brine` view for\n" +
		"  Claude Code. The directory is pickle-owned — `pickle install` and `pickle upgrade`\n" +
		"  both replace it wholesale, so keep hand-written notes outside it.\n" +
		"- Triggers: \"make it a ticket\", \"refine ticket " + px + "-NNN\", \"implement ticket " + px + "-NNN\", \"rework ticket\n" +
		"  " + px + "-NNN\", \"validate ticket " + px + "-NNN\" (or \"review ticket " + px + "-NNN\"), \"audit the board\".\n" +
		"\n" +
		"### Project configuration\n" +
		"\n" +
		"- **Build target.** Every ticket targets one registered child-project via `project:`\n" +
		"  frontmatter (`pickle project list`). Registered child-projects: " + children + "." +
		commandsBullet + "\n" +
		"- **Branch & commit.** Conventional Commits with the **ticket id in brackets at the end of\n" +
		"  the subject** (e.g. `feat(cli): add board audit (" + px + "-2)`) for child-project code. Ticket/board\n" +
		"  bookkeeping uses its own `board: " + px + "-NNN <verb phrase>` form instead — grammar and scope in\n" +
		"  the rules §0." + branchesBullet + "\n" +
		wipLine + "\n" +
		"- **Commit policy.** " + childPolicy + "\n" +
		"  " + overarching + " (`git add <paths>`, never `git add -A`/`.`).\n" +
		commitsLandBullet + "\n" +
		"\n" +
		"### Board rule\n" +
		"\n" +
		"`tickets/BOARD.md` is **generated** — regenerated wholesale from the ticket files by\n" +
		"`pickle ticket new`, `pickle ticket move` and `pickle board sync`. **Never edit it by\n" +
		"hand**; hand-written planning notes go in `tickets/NOTES.md`. Every ticket move = move\n" +
		"the file + one dated `## History` line, and the board regenerates. Prefer\n" +
		"`pickle ticket move` — it does all of it atomically."
}

const ticketsReadme = "# `tickets/` — the ticket-based feature flow\n\n" +
	"The live board. Every change flows through one artifact per feature: a **ticket** — a\n" +
	"markdown file whose status is the directory it lives in, targeting a registered\n" +
	"child-project via `project:` frontmatter, with an append-only History.\n\n" +
	"- **Start at [`BOARD.md`](BOARD.md)** — the generated index of every ticket by status.\n" +
	"  It is regenerated by `pickle ticket new`, `pickle ticket move` and `pickle board sync`;\n" +
	"  never edit it by hand.\n" +
	"- **Hand-written planning notes live in [`NOTES.md`](NOTES.md)** — the board cannot\n" +
	"  carry them.\n" +
	"- **The rules, ticket template, and review protocol live in the brine skill:**\n" +
	"  - rules: `.agents/skills/brine/resources/tickets-README.md` (so `§N` references\n" +
	"    resolve there)\n" +
	"  - template: `.agents/skills/brine/resources/TEMPLATE.md`\n" +
	"  - review protocol: `.agents/skills/brine/resources/review-protocol.md`\n" +
	"- **Build target:** every ticket targets a registered child-project (see `../pickle.toml`).\n\n" +
	"This directory holds **instance data only** (the tickets, the generated board, the notes).\n" +
	"See `../AGENTS.md` for the project configuration and commit policy.\n"

// firstChild is the child-project install registers from opts.
func firstChild(opts Options) config.Project {
	return config.Project{
		Name: opts.ProjectName, Path: opts.ProjectPath,
		Build: opts.Build, Test: opts.Test, Lint: opts.Lint, Docs: opts.Docs,
		TicketPrefix: opts.TicketPrefix,
	}
}

// markerPrefix is the ticket prefix the marker block's examples show (T-150):
// the one prefix every registered child shares, the default T with none
// registered, or the literal <PREFIX> when children differ.
func markerPrefix(cfg *config.Config) string {
	px := config.DefaultTicketPrefix
	for i, p := range cfg.Projects {
		if i == 0 {
			px = p.Prefix()
		} else if p.Prefix() != px {
			return "<PREFIX>"
		}
	}
	return px
}
