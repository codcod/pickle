---
id: T-165
title: the skill says an in-tree project has one child, but further nested children are allowed
project: pickle
depends-on: []
spawned-by: []
impact: low-medium
complexity: low
cost: S
---

# T-165 — the skill says an in-tree project has one child, but further nested children are allowed

## Outcome

After this ships, the brine rules say what pickle already allows: an in-tree project has exactly one
child at `.` and may register further children in nested repositories. `pickle run` either works on a
nested child's tickets or says plainly that it does not.

## Description

The skill and the rest of pickle disagree, and the skill is the one that is wrong.

**What pickle allows.** T-108 decision 7 sets the rule: the layout is `in-tree` if and only if exactly
one child is registered at `.`. It limits the children at `.`, not the number of children, and
`checkLayoutInvariant` (`internal/doctor/doctor.go`) counts only those. T-108's review ran
`install --in-tree` followed by two nested `project add`s and accepted the result. Tried again on
2026-12-29 in a throwaway install: `project add`, `ticket new`, `board audit` and `doctor` handle a
nested second child with no errors. The manual documents it too (`your-first-project.adoc` step 2,
`concepts/project-structure.adoc`).

**What the skill says.** `skill/resources/tickets-README.md` §0 (text from T-109; T-109 records no
decision to forbid more children):

- The `in-tree` bullet: "there is one child, registered at `path = "."`". An agent that follows the
  skill could refuse a valid setup.
- Two sentences hold only for the child at `.`: that under `in-tree` a branch can fork the board "in
  every child, on every ticket", and that the repository holding `tickets/` "under `in-tree` is every
  child". A nested child's branches contain no `tickets/`. The "Under the `in-tree` layout that
  repository is the child's own" sub-bullet makes the same assumption.

**Wanted.** §0 says that exactly one child is registered at `.`, that further children are nested
repositories of their own, and that the base-branch rule covers the child at `.`. Refinement checks
the other `in-tree` passages (`SKILL.md`, `review-protocol.md`, `procedure-rework.md`, `TEMPLATE.md`)
for steps that would go wrong on a nested child's ticket, and the comment on `LayoutInTree` in
`internal/config/config.go`, which says "the sole child".

**Check `pickle run` with a nested child.** `Supported` (`internal/run/run.go`) accepts any in-tree
project, but `open` (`internal/run/clone.go`) clones only the overarching repository's origin, so a
nested child's code and branches would be missing. This comes from reading the code and has not been
run. Reproduce it first. If it fails, the smallest fix is to refuse such tickets with a clear message
and document the limit; support for nested children would be a separate ticket.

Soft coupling: the documentation review of 2026-12-29 raised this as its finding 16. The manual needs
no change for the child count.

## Implementation Plan

<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-29 — created (TO DO). source: chat: a documentation review found the manual and the skill disagreeing on extra in-tree children; the user asked which is right, and the code, T-108 decision 7 and a throwaway install all say the skill sentence is wrong
