---
id: T-154
title: replay the certifying review against past reviews before a loop relies on it
project: pickle
depends-on: [T-153]
spawned-by: []
impact: medium
complexity: medium
cost: M
---

# T-154 — replay the certifying review against past reviews before a loop relies on it

## Outcome

After this ships, a dated report shows how many known bugs the certifying review finds on past branches,
next to what a regular brine review finds on the same branches. You can then decide whether the review is
good enough to build `pickle run` around it.

## Description

Build step 2 of unattended brine: threshold 1 in `tickets/design/2026-12-22-unattended-brine.md`, § *Evidence
before automatic merge*. It comes before the loop (T-155) because a failure here changes the certifying
review.

### Scope

- Check out past branches as they stood before a rework round whose review recorded blocking `correctness`
  findings. Give each reviewer the ticket as it stood at that point, with later findings and History
  removed.
- On each branch run the certifying review from T-153 and, in a separate session, a regular brine review.
  Neither session may see the other's result or the recorded findings.
- Count how many recorded `correctness` findings each review finds. **Threshold: the certifying review
  finds at least as many as the regular review.** List every miss.
- Save the report, the raw findings tables and any script in `tickets/retros/`.

If the threshold is missed, change the certifying review and repeat the replay. T-155 waits for the result.

### What is known

T-137's replays are the precedent (`tickets/retros/2026-10-01-t137-replay-smppai.md` and `-porth.md`). On
smppai the reviewer missed four known bugs, including the blocking finding of the real review, and classed a
known message loss as `design` because the plan asked for it. The rule that a decision does not excuse a bug
was added afterwards and has not been replayed.

### To settle at refinement

- Which branches and how many. T-137 used two commits, which is too few to compare two reviewers. The corpus
  has 38 blocking findings classed `correctness`; how many of their pre-rework commits still exist is not
  checked.
- Whether to repeat a review on the same branch, since two runs of one reviewer can differ.

The threshold compares the two reviews. It does not show that either finds everything, and every replayed plan
was approved by a human. The product is files under `tickets/`, so it is committed on `main` and needs no
feature branch for code.

## Implementation Plan

<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-22 — created (TO DO). source: chat: build step 2 of `tickets/design/2026-12-22-unattended-brine.md`, filed at the user's request with the other three steps
