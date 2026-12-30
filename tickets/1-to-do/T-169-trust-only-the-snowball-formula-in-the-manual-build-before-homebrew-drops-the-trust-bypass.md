---
id: T-169
title: trust only the snowball formula in the manual build, before Homebrew drops the trust bypass
project: pickle
depends-on: []
spawned-by: []
impact: low
complexity: low
cost: S
---

# T-169 — trust only the snowball formula in the manual build, before Homebrew drops the trust bypass

## Outcome

After this ships, the user-manual build keeps working when Homebrew removes a setting it already warns
about, and it lets Homebrew install only the one outside formula it needs.

## Description

`.github/scripts/build-manual.sh` sets `HOMEBREW_NO_REQUIRE_TAP_TRUST=1`, so that Homebrew installs
`codcod/tap/snowball` without asking whether the tap is trusted. The release workflow and `manual-smoke` both use
the script.

**Evidence (2026-12-30).**

- The releases v1.6.0 to v1.6.3 all logged: "Calling HOMEBREW_NO_REQUIRE_TAP_TRUST is deprecated. Use `brew
  trust` for each non-official tap, formula, cask or command instead."
- Homebrew's source describes the setting as "not recommended and will be removed in a later release"
  (`Library/Homebrew/env_config.rb`). It gives no date.
- The script runs `brew update` first, so a removal reaches pickle's next build at once, without a commit
  here.

**What happens if nothing changes.** Homebrew would then refuse to install snowball and the manual build would
fail. The binaries would still be published, because that step is allowed to fail, but the release would
have no PDF or EPUB manual. The release run shows a warning when that happens. `manual-smoke` would fail too.

**Expected behaviour.**

- The script trusts only the formula it installs, with `brew trust --formula codcod/tap/snowball`, and no longer sets
  `HOMEBREW_NO_REQUIRE_TAP_TRUST`. The README and the user manual already give users the same kind of command.
- `manual-smoke` passes, and its log no longer shows the deprecation warning.
- The script's comment about the trust check matches the new behaviour.

**To settle at refinement.**

1. Where the command goes. The script also runs on developers' machines, and `brew trust` writes to the user's
   Homebrew trust file. Running it only when snowball is not installed yet, next to `brew install`, looks
   best: a machine that already has snowball is then left alone.
2. Whether snowball needs any other formula from `codcod/tap`, which would have to be trusted as well.
3. Whether the later `snowball setup` step calls Homebrew in a way that relied on the old setting.

**Not in this ticket.** Pinning the versions of Homebrew, Ruby and the npm packages that the manual build
installs, which T-167 left out on purpose.

Related: T-087 (created the script), T-167 (names the manual build as not covered by the one-week wait).

## Implementation Plan

<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-30 — created (TO DO). source: self-host: the v1.6.3 release log showed Homebrew's deprecation warning for the setting that the manual build relies on
