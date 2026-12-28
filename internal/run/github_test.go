package run

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// fakePull is a pull request in prs.json next to the origin of a case.
type fakePull struct {
	Number      int               `json:"number"`
	State       string            `json:"state"`
	Head        string            `json:"headRefOid"`
	MergeCommit map[string]string `json:"mergeCommit"`
	Fork        bool              `json:"isCrossRepository"`
	URL         string            `json:"url"`
	Branch      string            `json:"branch"`
	Title       string            `json:"title"`
	Body        string            `json:"body"`
}

// ciScript answers `gh api` and `gh run`. A case overrides the functions in ci.sh
// next to its origin; $look counts how often check runs were asked for.
const ciScript = `
look=$(cat looks 2>/dev/null || echo 0)
# run <name> <status> <conclusion> [url] [app]
run() { printf '{"check_runs":[{"name":"%s","status":"%s","conclusion":"%s","details_url":"%s","app":{"slug":"%s"}}]}\n' "$1" "$2" "$3" "${4-https://github.com/o/demo/actions/runs/5/job/7}" "${5-github-actions}"; }
suite() { printf '{"check_suites":[{"status":"%s","conclusion":"%s","latest_check_runs_count":%s,"app":{"slug":"%s"}}]}\n' "$1" "$2" "$3" "$4"; }
status() { printf '{"statuses":[{"context":"%s","state":"%s","target_url":"https://ci.example/1"}]}\n' "$1" "$2"; }
fail() { echo "gh: $1" >&2; exit 1; }
runs() { run ci completed success; }
suites() { suite completed success 1 github-actions; }
statuses() { echo '{"statuses":[]}'; }
rules() { echo '[{"type":"deletion"},{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"ci"}]}}]'; }
protection() { echo '{"protected":false,"protection":{"required_status_checks":{"contexts":[]}}}'; }
attempt() { [ -e reruns ] && echo 2 || echo 1; }
twins() { echo '{"workflow_runs":[]}'; }
none() { runs() { echo '{"check_runs":[]}'; }; suites() { echo '{"check_suites":[]}'; }; rules() { echo '[]'; }; }
[ -e ci.sh ] && . ./ci.sh
[ "$GH_HOST" = github.com ] || fail "asked the wrong host: $GH_HOST"
case "$*" in
*/check-runs*) look=$((look + 1)); echo $look > looks; runs ;;
*/check-suites*) suites ;;
*/actions/runs?*head_sha=*) twins ;;
*/status*) statuses ;;
*/rules/branches/main*) rules ;;
*/branches/main) protection ;;
*/actions/runs/5) echo "{\"status\":\"completed\",\"run_attempt\":$(attempt)}" ;;
"run rerun 5 "*) echo x >> reruns ;;
"run view 5 "*) printf 'ci\tstep\tboom in CI\n' ;;
*) fail "unknown: $*" ;;
esac
`

// fakeGitHub stands in for gh. Its state is in the directory of the origin.
func fakeGitHub(args []string) int {
	die := func(a ...any) int { fmt.Fprintln(os.Stderr, a...); return 1 }
	origin := os.Getenv("GH_REPO")
	if origin == "" || len(args) < 2 {
		return die("fake gh: not signed in") // as the probe in the sandbox must see it
	}
	dir := filepath.Dir(origin)
	opt := func(name string) string {
		if i := slices.Index(args, name); i >= 0 && i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	if hook := filepath.Join(dir, "on-list.sh"); args[0]+" "+args[1] == "pr list" { // once
		cmd := exec.Command("sh", "-euc", `[ ! -e on-list.sh ] || { mv on-list.sh listed.sh; . ./listed.sh; }`)
		cmd.Dir, cmd.Stderr = dir, os.Stderr
		if err := cmd.Run(); err != nil {
			return die(hook, err)
		}
	}
	prs := readPulls(dir)
	for i := range prs {
		if p := &prs[i]; p.State == "OPEN" && !p.Fork {
			if sha, err := git(origin, "rev-parse", "refs/heads/"+p.Branch); err == nil {
				p.Head = sha
				_, _ = git(origin, "update-ref", fmt.Sprintf("refs/pull/%d/head", p.Number), sha)
			}
		}
	}
	writePulls(dir, prs)
	print := func(v any) { b, _ := json.Marshal(v); fmt.Println(string(b)) }

	switch args[0] + " " + args[1] {
	case "repo view":
		permission := "WRITE"
		if b, err := os.ReadFile(filepath.Join(dir, "permission")); err == nil {
			permission = string(b)
		}
		print(map[string]string{"nameWithOwner": "o/demo", "viewerPermission": permission, "url": "https://github.com/o/demo"})
	case "pr list":
		print(slices.DeleteFunc(prs, func(p fakePull) bool { return p.Branch != opt("--head") }))
	case "pr view":
		for _, p := range prs {
			if p.URL == args[2] {
				print(p)
				return 0
			}
		}
		return die("fake gh: no pull request", args[2])
	case "pr create":
		body, _ := io.ReadAll(os.Stdin)
		p := fakePull{Number: len(prs) + 1, State: "OPEN", Branch: opt("--head"), Title: opt("--title"), Body: string(body)}
		if slices.ContainsFunc(prs, func(o fakePull) bool { return o.State == "OPEN" && !o.Fork && o.Branch == p.Branch }) {
			return die("a pull request for this branch already exists")
		}
		sha, err := git(origin, "rev-parse", "refs/heads/"+p.Branch)
		if err != nil {
			return die(err)
		}
		p.Head, p.URL = sha, fmt.Sprintf("https://github.com/o/demo/pull/%d", p.Number)
		_, _ = git(origin, "update-ref", fmt.Sprintf("refs/pull/%d/head", p.Number), sha)
		writePulls(dir, append(prs, p))
		fmt.Println(p.URL)
	default:
		cmd := exec.Command("sh", append([]string{"-euc", ciScript, "gh"}, args...)...)
		cmd.Dir, cmd.Stdout, cmd.Stderr = dir, os.Stdout, os.Stderr
		if cmd.Run() != nil {
			return 1
		}
	}
	return 0
}

func readPulls(dir string) (prs []fakePull) {
	b, _ := os.ReadFile(filepath.Join(dir, "prs.json"))
	_ = json.Unmarshal(b, &prs)
	return prs
}

func writePulls(dir string, prs []fakePull) {
	b, _ := json.Marshal(prs)
	if err := os.WriteFile(filepath.Join(dir, "prs.json"), b, 0o644); err != nil {
		panic(err)
	}
}

// pull returns pull request n with its current head.
func (p *project) pull(n int) fakePull {
	p.t.Helper()
	prs := readPulls(p.dir)
	if len(prs) < n {
		p.t.Fatalf("there is no pull request %d: %+v\nstdout:\n%s", n, prs, p.out.String())
	}
	pr := prs[n-1]
	if pr.State == "OPEN" && !pr.Fork {
		pr.Head = p.git("rev-parse", "refs/heads/"+pr.Branch)
	}
	return pr
}

// settle closes pull request n on GitHub, or merges it with a merge commit.
func (p *project) settle(n int, state string) {
	p.t.Helper()
	pr := p.pull(n)
	pr.State = state
	p.git("update-ref", fmt.Sprintf("refs/pull/%d/head", n), pr.Head)
	if state == "MERGED" {
		p.byHand(`git config user.name u; git config user.email u@localhost; git fetch -q origin ` + pr.Head + `
git merge -q --no-ff -m "Merge pull request #` + fmt.Sprint(n) + `" FETCH_HEAD; git rev-parse HEAD > "$(dirname "$0")/oid"; echo > merged-` + fmt.Sprint(n))
		pr.MergeCommit = p.oid()
	}
	prs := readPulls(p.dir)
	prs[n-1] = pr
	writePulls(p.dir, prs)
}

// oid is the merge commit that the last settle or land left.
func (p *project) oid() map[string]string {
	oid, _ := os.ReadFile(filepath.Join(p.dir, "oid"))
	return map[string]string{"oid": strings.TrimSpace(string(oid))}
}

// squash merges pull request n as one new commit, then runs the shell text after.
func (p *project) squash(n int, after string) {
	p.t.Helper()
	p.land(n, `git merge -q --squash origin/`+p.pull(n).Branch+`; git commit -qm squashed`, after)
}

// land merges pull request n with the shell text how, then runs after.
func (p *project) land(n int, how, after string) {
	p.t.Helper()
	p.settle(n, "CLOSED")
	p.byHand(how + `; git rev-parse HEAD > "$(dirname "$0")/oid"
` + after + `
echo > note`)
	prs := readPulls(p.dir)
	prs[n-1].State, prs[n-1].MergeCommit = "MERGED", p.oid()
	writePulls(p.dir, prs)
}

// answer clears T-001's hold as `pickle ticket answer` does.
func (p *project) answer() {
	p.t.Helper()
	hold := p.tickets()["T-001"].Hold()
	if hold == "" {
		p.t.Fatalf("T-001 is not held\nstdout:\n%s", p.out.String())
	}
	p.byHand(`f=$(ls tickets/*/T-001-*.md); sed -i.bak /^hold:/d "$f"; rm "$f.bak"; echo '- 2026-01-01 — hold answered: "` +
		strings.ReplaceAll(hold, "'", "") + `" — yes' >> "$f"`)
}
