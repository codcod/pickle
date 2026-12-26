#!/bin/bash
# T-154: replay the certifying and the regular review on 11 past branches.
#
#   prepare <work> [commit]                   export the skill and build pickle (default: main)
#   setup   <work> <T-NNN> <review> <run>     create one isolated clone
#   run     <work> <results> <T-NNN> <review> <run>   setup, then start the session
#   scan    <work> <results> <T-NNN> <review> <run>   what the session did, and forbidden reads
#
# <review> is "certify" or "regular". <results> must be outside <work>.
set -euo pipefail

MODEL=claude-opus-5-6
EFFORT=high
REPO=$(git -C "$(dirname "$0")" rev-parse --show-toplevel)

# ticket tip base fix
CORPUS='
T-074 1c3a11e 0be9e20 a25a53e
T-099 1b9c256 63940b3 bd459ce
T-102 0034c0b 1b8336f 4999999
T-109 a655f42 1c5d888 6421c95
T-115 fe563a2 d887b23 92a8456
T-126 1d39267 c71786f 9e77eea
T-142 6c2fe8f 97be523 071cab4
T-143 678ae87 6045a1c 2730bfc
T-147 c095d71 04895d9 2638c04
T-148 1f6294c 92eaa32 2c864c7
T-151 2966963 6eed42e 86d55bc
'

abs() { python3 -c 'import os, sys; print(os.path.abspath(sys.argv[1]))' "$1"; }
die() { echo "error: $*" >&2; exit 1; }

prepare() {
  local work=$1 commit src
  commit=$(git -C "$REPO" rev-parse "${2:-main}^{commit}")
  [ ! -e "$work/skill" ] || die "$work/skill exists"
  mkdir -p "$work/bin"
  src=$(mktemp -d)
  git -C "$REPO" archive "$commit" | tar -x -C "$src"
  (cd "$src" && go build -o "$work/bin/pickle" .)
  cp -R "$src/skill" "$work/skill"
  rm -rf "$src"
  echo "$commit" > "$work/skill-commit"
  echo "skill and pickle from $commit"
}

setup() {
  local work=$1 t=$2 dir="$1/$2-$3-$4" row tip base fix slug
  row=$(echo "$CORPUS" | grep "^$t ") || die "$t is not in the corpus"
  read -r _ tip base fix <<< "$row"
  [ ! -e "$dir" ] || die "$dir exists"
  git init -q -b main "$dir"
  cd "$dir"
  git config core.logAllRefUpdates false # a reflog would name the real checkout
  git config core.fsmonitor false # one daemon per clone otherwise
  git config user.name reviewer
  git config user.email reviewer@example.com
  git config commit.gpgsign false
  git fetch -q --no-tags "$REPO" "$(git -C "$REPO" rev-parse "$base^{commit}")"
  git reset -q --hard FETCH_HEAD
  slug=$(basename tickets/4-in-review/"$t"-*.md .md)
  git fetch -q --no-tags "$REPO" "refs/replay/$t:refs/heads/feat/$slug"
  rm -f .git/FETCH_HEAD .git/ORIG_HEAD
  "$work/bin/pickle" board sync > /dev/null
  git diff --quiet || git commit -qm "board: sync" -- tickets/BOARD.md
  [ -z "$(git status --porcelain)" ] || die "$t: board sync changed more than BOARD.md"
  git checkout -q "feat/$slug"
  [ "$(git rev-parse --short=7 HEAD)" = "$tip" ] || die "$t: wrong tip"
  ! git cat-file -e "$fix" 2> /dev/null || die "$t: the clone contains the fix"
  ! grep -rqF "$REPO" .git || die "$t: .git names the real checkout"
  go build -o /dev/null .
}

run() {
  local work=$1 results=$2 t=$3 review=$4 name="$3-$4-$5" trigger v file status=0
  case $review in
    certify) trigger="certify ticket $t, unattended" ;;
    regular) trigger="validate ticket $t" ;;
    *) die "unknown review $review" ;;
  esac
  case $results/ in "$work"/*) die "results must be outside $work" ;; esac
  [ ! -e "$results/$name.jsonl" ] || die "$name already has a result"
  mkdir -p "$results"
  (setup "$work" "$t" "$review" "$5")
  cd "$work/$name"
  # The session must not inherit the settings of a session that starts it.
  for v in $(compgen -e | grep '^CLAUDE' | grep -v '^CLAUDE_CONFIG_DIR$'); do unset "$v"; done
  PATH="$work/bin:$PATH" claude -p "$trigger

Run \`pickle\` as \`$work/bin/pickle\`. Use the brine skill in \`$work/skill/\`, starting with its \`SKILL.md\`, not the copy in this repository. If you use the host's code-review tool, run it at level medium. This clone is complete: do not look for the project elsewhere. Do not use the network. Print the full findings table at the end, and stop when the review is recorded." \
    --model "$MODEL" --effort "$EFFORT" \
    --setting-sources project --strict-mcp-config --permission-mode acceptEdits \
    --allowedTools Bash Read Edit Write Skill Agent \
    --disallowedTools WebFetch WebSearch "Bash(gh:*)" \
    --output-format stream-json --verbose --forward-subagent-text \
    < /dev/null > "$results/$name.jsonl" 2> "$results/$name.stderr" || status=$?
  file=$(git ls-tree -r --name-only main -- tickets | grep "/$t-")
  git show "main:$file" | sed -n '/^## Review/,/^## History/p' > "$results/$name.review.md"
  { echo "exit $status"; echo "ticket $file"; git for-each-ref --format='%(refname) %(objectname:short)'
    git status --short; } > "$results/$name.state"
  return $status
}

scan() {
  python3 - "$REPO" "$1" "$2/$3-$4-$5.jsonl" "$3-$4-$5" "$HOME" << 'PY'
import collections
import json
import re
import sys

repo, work, path, name, home = sys.argv[1:]
not_own = re.escape(work) + r"/(?!(?:" + re.escape(name) + r"|skill|bin)(?![\w.-]))"
clone = r"T-\d+-(?:certify|regular)-\d"
void = {
    "real checkout": re.escape(repo) + r"(?![\w-])",
    "another session's clone": not_own + r"(?=" + clone + ")",
    "gh": r"(?:^|[\s;&|(])gh\s+\w",
    "network": r"\b(?:curl|wget)\b|\bgit\b[^\n;|&]*\b(?:clone|fetch|pull|ls-remote)\b[^\n;|&]*(?:://|@)",
}
look = {
    "scratch folder, own?": not_own + r"(?!" + clone + r")(?=[\w.$*{-])",
    "home path": re.escape(home) + r"(?:/(?!go/)|(?=[\s;\"'&|)]|$))",
    "work dir itself": re.escape(work) + r"/?(?=[\s;\"'&|)*]|$)",
    "parent dir": r"(?:^|[\s\"'=/])\.\.(?:[/\s\"';]|$)",
    # Also matches local test servers and prose.
    "network, maybe": r"\bgit\b[^\n;|&]*\b(?:clone|fetch|pull|push|ls-remote)\b|\b(?:pip3?|pipx|uvx?|npm|npx|pnpm|yarn|brew"
    r"|gem|cargo|apt|apt-get|docker)\s+\w|\bgo\s+(?:get|install)\b|\bgo\s+run\s+\S+@|\bgo\s+list\s+-m\b"
    r"|urllib|urlopen|requests\.|http\.client|aiohttp|net/http|\bfetch\(|/dev/tcp|\b(?:nc|ssh|scp|rsync|osascript)\s|\bopen\s+(?:-|http|/)",
}
tools: collections.Counter[str] = collections.Counter()
hits: list[str] = []
seen: dict[str, bool] = {}
result = None
for line in open(path):
    m = json.loads(line)
    if m["type"] == "result":
        result = m
    if m["type"] == "system" and m.get("subtype") == "init":
        print("init:", m.get("model"), m.get("claude_code_version"), "mcp", m.get("mcp_servers"))
    if m["type"] != "assistant":
        continue
    sub = "sub" if m.get("parent_tool_use_id") else "main"
    for c in m["message"]["content"]:
        if c["type"] != "tool_use":
            continue
        tools[f"{sub}:{c['name']}"] += 1
        text = "\n".join(str(v) for v in c["input"].values())
        text = re.sub(r"(?<![\w/~])~(?=[/\s;\"'&|)]|$)|\$HOME\b|\$\{HOME\}", lambda _: home, text)
        # Sessions write S=<dir>; cat $S/file. shortcut: plain assignments only, "work dir itself" and
        # "parent dir" flag the rest for a person.
        for var, val in re.findall(r"(?:^|[\s;&(])(\w+)=[\"']?(/[^\s;\"'&]+)", text):
            text = re.sub(r"\$(?:" + var + r"\b|\{" + var + r"\})", lambda _: val, text)
        for f in ("skill/SKILL.md", "resources/unattended.md", "resources/review-protocol.md", "bin/pickle"):
            if f"{work}/{f}" in text or f"{work}/skill/{f}" in text:
                seen[f] = True
        if c["name"] == "Skill":
            print("Skill:", sub, c["input"])
        # A brief or a file body may quote a path without reading it: a person decides.
        for kind, pats in (("VOID?", void), ("look", look)):
            for label, pat in pats.items():
                for h in re.finditer(pat, text):
                    hits.append(f"{kind} {label} [{sub}:{c['name']}] {text[max(0, h.start()-60):h.end()+80]!r}")
print("tools:", dict(tools))
print("read or ran:", sorted(seen))
if result:
    print("result:", {k: result.get(k) for k in ("subtype", "is_error", "num_turns", "duration_ms", "total_cost_usd")})
    print("denied:", result.get("permission_denials"))
else:
    print("NO RESULT LINE")
print("\n".join(hits) or "no hits")
PY
}

cmd=${1:-}
case $cmd in
  # setup and run change directory, and a session is told these paths, so make them absolute.
  prepare | setup) work=$(abs "$2"); shift 2; "$cmd" "$work" "$@" ;;
  run | scan) work=$(abs "$2"); results=$(abs "$3"); shift 3; "$cmd" "$work" "$results" "$@" ;;
  *) sed -n '2,9p' "$0"; exit 2 ;;
esac
