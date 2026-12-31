package run

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/flow"
	"github.com/codcod/pickle/internal/lock"
	"github.com/codcod/pickle/internal/ticket"
	"github.com/codcod/pickle/internal/vcs"
)

// gitTimeout bounds one command of git or gh. vcs.Output's few seconds suit local
// probes; these commands also talk to the remote. A var, so that a test can
// shrink it.
var gitTimeout = 5 * time.Minute

// lockRef is the lock on the remote. In the trusted clone the ref of the same
// name holds this machine's own id, so a loop that crashed recognises its lock.
const lockRef = "refs/pickle/loop"

// gitError is a git command that failed, as opposed to a verdict on a session.
type gitError struct{ error }

func (e gitError) Unwrap() error { return e.error }

var errLockLost = errors.New("the lock on the remote is no longer ours (another loop took over, or somebody deleted it), so this run stops")

// gitIn runs git in dir with stdin and returns its raw stdout. No hook runs:
// the loop's clones only ever hold copies of what others already committed.
// The output comes with an error too, for commands that use the exit code to
// answer.
func gitIn(dir string, stdin []byte, args ...string) ([]byte, error) {
	out, err := hostCommand([]string{"GIT_TERMINAL_PROMPT=0"}, stdin, "git", append([]string{"-C", dir, "-c", "core.hooksPath=" + os.DevNull, "-c", "log.showSignature=false"}, args...)...)
	if err != nil {
		err = gitError{fmt.Errorf("git %s: %w", args[0], err)}
	}
	return out, err
}

// hostCommand runs a tool outside the sandbox, with env added to a scrubbed
// environment, and returns its raw stdout. An error ends with what it said.
func hostCommand(env []string, stdin []byte, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(vcs.WithoutRepoEnv(os.Environ()), env...)
	cmd.Stdin = bytes.NewReader(stdin)
	// The ssh that git started outlives it and holds stderr open.
	cmd.WaitDelay = gitTimeout / 60
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil // the command itself succeeded
	}
	if ctx.Err() != nil {
		err = fmt.Errorf("timed out after %s", gitTimeout)
	}
	if said := tail(stderr.String()); err != nil && said != "" {
		err = fmt.Errorf("%w: %s", err, said)
	}
	return out, err
}

// git is gitIn without stdin and with trimmed output.
func git(dir string, args ...string) (string, error) {
	out, err := gitIn(dir, nil, args...)
	return strings.TrimSpace(string(out)), err
}

// loop is one run. trusted is the clone that fetches and pushes; work is the
// clone a session gets, made afresh from trusted before every session.
type loop struct {
	Options
	trusted, work string
	origin        string // URL
	base          string // branch name, e.g. "main"
	ghHost        string // of the origin, as GitHub names it
	locked        bool   // the lock on the remote was taken

	passed  map[string]bool    // commits on which the project's commands passed in this run
	waiting map[string]pending // tickets whose CI did not finish in this run, by id

	// Set by prepare, from the base as it is on the remote.
	head string // its commit
	cfg  *config.Config
	def  *flow.Definition
}

func (l *loop) baseRef() string { return "refs/remotes/origin/" + l.base }

// open finds or creates the trusted clone for the checkout at o.Root. Of that
// checkout it reads only the origin, the base and the git identity.
func open(o Options) (*loop, error) {
	origin, err := git(o.Root, "remote", "get-url", "origin")
	if err != nil {
		return nil, fmt.Errorf("this checkout has no origin to fetch from: %w", err)
	}
	// The clones are readable inside the sandbox, their config included.
	if scheme, _, _ := strings.Cut(strings.ToLower(origin), "://"); scheme == "http" || scheme == "https" {
		if u, err := url.Parse(origin); err != nil || u.User != nil {
			return nil, errors.New("the origin URL contains a user name or password, which sessions could read — remove it and use a git credential helper")
		}
	}
	if abs := filepath.Join(o.Root, origin); !filepath.IsAbs(origin) {
		if _, err := os.Stat(abs); err == nil {
			origin = abs // a relative path means nothing from another directory
		}
	}
	_, base, ok := vcs.ResolveBase(o.Root)
	if !ok {
		return nil, errors.New("cannot tell the base branch of this checkout (no origin/HEAD, main or master)")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(origin))
	name := ticket.Slugify(path.Base(strings.TrimSuffix(filepath.ToSlash(origin), ".git")))
	dir := filepath.Join(home, ".pickle", "run", name+"-"+hex.EncodeToString(sum[:6]))
	l := &loop{Options: o, origin: origin, base: base, trusted: filepath.Join(dir, "trusted"), work: filepath.Join(dir, "work"),
		passed: map[string]bool{}, waiting: map[string]pending{}}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if _, err := os.Stat(l.trusted); errors.Is(err, fs.ErrNotExist) {
		// Cloned aside and renamed, so a clone that broke off is never used.
		tmp, err := os.MkdirTemp(dir, "clone-")
		if err != nil {
			return nil, err
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		if _, err := git(dir, "clone", "--quiet", "--single-branch", "--branch", base, "--", origin, filepath.Join(tmp, "trusted")); err != nil {
			return nil, err
		}
		if err := os.Rename(filepath.Join(tmp, "trusted"), l.trusted); err != nil {
			return nil, err
		}
	}
	return l, nil
}

// identity gives the trusted clone the identity that git uses in the checkout, and
// refuses to go on without one, because every step of the loop is a commit. It
// writes down what git took from the environment or guessed when the configuration
// lacks it: freshWork passes only the configuration on, and a sandbox has neither.
func (l *loop) identity() error {
	who, err := git(l.Root, "var", "GIT_AUTHOR_IDENT") // Name <email> time zone
	if err != nil {
		return fmt.Errorf("git does not know who commits — set user.name and user.email with git config: %w", err)
	}
	name, rest, _ := strings.Cut(who, " <")
	email, _, _ := strings.Cut(rest, ">")
	for _, kv := range [][2]string{{"user.name", name}, {"user.email", email}} {
		value := kv[1]
		if v, err := git(l.Root, "config", kv[0]); err == nil && v != "" {
			value = v // GIT_AUTHOR_* may name somebody else, and user.* also names the committer
		}
		if _, err := git(l.trusted, "config", kv[0], value); err != nil {
			return err
		}
	}
	return nil
}

// prepare brings the trusted clone to the base as it is on the remote, and
// reloads everything read from there. Once the lock is taken it also checks
// that the lock is still ours.
func (l *loop) prepare() error {
	if _, err := git(l.trusted, "fetch", "--quiet", "--no-recurse-submodules", "origin", "+refs/heads/"+l.base+":"+l.baseRef()); err != nil {
		return err
	}
	if l.locked {
		if _, err := l.ownLock(); err != nil {
			return err
		}
	}
	for _, args := range [][]string{
		{"symbolic-ref", "HEAD", "refs/heads/" + l.base},
		{"reset", "--quiet", "--hard", l.baseRef()},
		{"clean", "--quiet", "-fd"},
	} {
		if _, err := git(l.trusted, args...); err != nil {
			return err
		}
	}
	var err error
	if l.head, err = git(l.trusted, "rev-parse", "HEAD"); err != nil {
		return err
	}
	if l.cfg, err = config.Load(filepath.Join(l.trusted, config.FileName)); errors.Is(err, config.ErrNoDirectory) {
		err = errNestedChild // "." is always there
	}
	if err != nil {
		return fmt.Errorf("on origin/%s: %w", l.base, err)
	}
	l.def = flow.ForName(l.cfg.FlowName())
	if err := Supported(l.cfg); err != nil {
		return fmt.Errorf("on origin/%s: %w", l.base, err)
	}
	if err := auditErr(l.trusted, l.cfg); err != nil {
		return fmt.Errorf("on origin/%s: %w", l.base, err)
	}
	return nil
}

// remoteLock is the id the remote's lock holds, or "".
func (l *loop) remoteLock() (string, error) {
	out, err := git(l.trusted, "ls-remote", "origin", lockRef)
	id, _, _ := strings.Cut(out, "\t")
	return id, err
}

// owns reports whether id is this clone's lock. A push that failed half-way
// leaves either the local id or the one it was to replace, its parent.
func (l *loop) owns(id string) bool {
	for _, rev := range []string{lockRef, lockRef + "^"} {
		if own, err := git(l.trusted, "rev-parse", "--verify", "--quiet", rev); err == nil && own == id {
			return true
		}
	}
	return false
}

// ownLock returns the remote's lock id, or errLockLost when it is not ours.
func (l *loop) ownLock() (string, error) {
	id, err := l.remoteLock()
	if err == nil && !l.owns(id) {
		err = errLockLost
	}
	return id, err
}

// newLock makes the next lock id, an empty commit, and records it as our own.
// Every push needs a new one: git sends nothing for a ref that would not
// change, and the remote would then not compare it either.
func (l *loop) newLock(old string) (string, error) {
	tree, err := git(l.trusted, "mktree")
	if err != nil {
		return "", err
	}
	args := []string{"commit-tree", "-m", "pickle run " + rand.Text(), tree}
	if old != "" {
		args = append(args, "-p", old)
	}
	id, err := git(l.trusted, args...)
	if err != nil {
		return "", err
	}
	_, err = git(l.trusted, "update-ref", lockRef, id)
	return id, err
}

// foreignLock returns the id of the remote's lock, or "". It refuses one that
// another loop holds, unless --take-over is given.
func (l *loop) foreignLock() (id string, err error) {
	id, err = l.remoteLock()
	if err != nil || id == "" || l.TakeOver || l.owns(id) {
		return id, err
	}
	since := ""
	if _, err := git(l.trusted, "fetch", "--quiet", "--no-tags", "origin", lockRef); err == nil {
		if date, err := git(l.trusted, "log", "-1", "--format=%ci", "FETCH_HEAD"); err == nil {
			since = ", last renewed " + OneLine(date)
		}
	}
	return id, fmt.Errorf("another loop holds the lock on the remote%s — if it is not running any more, take the lock over with --take-over", since)
}

// lockRemote takes the lock on the remote, a foreign one only with --take-over.
func (l *loop) lockRemote() error {
	id, err := l.foreignLock()
	if err != nil {
		return err
	}
	old := id
	if id != "" && !l.owns(id) {
		old = "" // not in this clone, so it cannot be the parent
	}
	next, err := l.newLock(old)
	if err != nil {
		return err
	}
	if _, err := git(l.trusted, "push", "--quiet", "--force-with-lease="+lockRef+":"+id, "origin", next+":"+lockRef); err != nil {
		return fmt.Errorf("could not take the lock on the remote: %w", err)
	}
	l.locked = true
	return nil
}

// unlockRemote deletes the lock, unless another loop has it by now.
func (l *loop) unlockRemote() {
	var err error
	for range 3 {
		var id string
		if id, err = l.ownLock(); err == nil {
			_, err = git(l.trusted, "push", "--quiet", "--force-with-lease="+lockRef+":"+id, "origin", ":"+lockRef)
		}
		// A repeated Ctrl-C also reaches git, which must not leave the lock there.
		if exit := new(exec.ExitError); !errors.As(err, &exit) || exit.Exited() {
			break
		}
	}
	if err != nil && !errors.Is(err, errLockLost) {
		fmt.Fprintf(l.Err, "warning: could not release the lock on the remote: %v\n  the next run on this machine recognises it; one on another machine needs --take-over\n", err)
	}
}

// lockLocal refuses a second loop on this machine. It comes before anything
// else touches the trusted clone.
func (l *loop) lockLocal() (release func(), err error) {
	release, err = lock.TryFile(filepath.Join(l.trusted, ".git", "pickle-run.lock"))
	if errors.Is(err, lock.ErrBusy) {
		return nil, errors.New("another pickle run is working on this repository on this machine")
	}
	if err == nil {
		// With the lock held, an index.lock can only be left over from a git
		// that was killed.
		_ = os.Remove(filepath.Join(l.trusted, ".git", "index.lock"))
		// Likewise a permit, whose session may still run: without it, it ends.
		dir := filepath.Join(l.trusted, ".git")
		permits, _ := fs.Glob(os.DirFS(dir), permitPrefix+"*")
		for _, permit := range permits {
			_ = os.Remove(filepath.Join(dir, permit))
		}
	}
	return release, err
}

// branchPrefix is what the names of t's feature branches start with.
func (l *loop) branchPrefix(t *ticket.Ticket) string {
	prefix := config.DefaultBranchPrefix
	if child, ok := l.cfg.Project(t.Project()); ok {
		prefix = child.BranchPrefix
	}
	return prefix + t.ID + "-"
}

// branches lists t's feature branches in the trusted clone.
func (l *loop) branches(t *ticket.Ticket) ([]string, error) {
	out, err := git(l.trusted, "for-each-ref", "--format=%(refname:lstrip=2)", "refs/heads/")
	return slices.DeleteFunc(strings.Fields(out), func(name string) bool {
		return !strings.HasPrefix(name, l.branchPrefix(t))
	}), err
}

// fetchCommand is what brings t's branch from the trusted clone to the user's
// checkout, or "" when there is none.
func (l *loop) fetchCommand(t *ticket.Ticket) string {
	names, err := l.branches(t)
	if err != nil || len(names) == 0 {
		return ""
	}
	return "git fetch " + ShellQuote(l.trusted) + " " + ShellQuote(names[0]+":"+names[0])
}

// ShellQuote quotes s where a shell would not take it literally. A session
// chooses the branch name, and the user pastes the command.
func ShellQuote(s string) string {
	plain := func(c rune) bool {
		return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("/._-:", c)
	}
	if strings.IndexFunc(s, func(c rune) bool { return !plain(c) }) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// freshWork replaces the work clone by a new one of the trusted clone, with a
// local branch for each of names. --no-hardlinks matters: a plain local clone
// shares the object files, and a session could then rewrite trusted's.
func (l *loop) freshWork(names []string) error {
	if err := removeAll(l.work); err != nil {
		return err
	}
	args := []string{"clone", "--quiet", "--no-hardlinks"}
	for _, key := range []string{"user.name", "user.email"} {
		if v, err := git(l.trusted, "config", key); err == nil && v != "" {
			args = append(args, "-c", key+"="+v)
		}
	}
	if _, err := git(l.trusted, append(args, "--", l.trusted, l.work)...); err != nil {
		return err
	}
	for _, name := range names {
		if _, err := git(l.work, "branch", "--quiet", name, "origin/"+name); err != nil {
			return err
		}
	}
	return nil
}

// removeAll is os.RemoveAll for a tree with read-only directories, such as a Go
// module cache.
func removeAll(dir string) error {
	if os.RemoveAll(dir) == nil {
		return nil
	}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(dir)
}
