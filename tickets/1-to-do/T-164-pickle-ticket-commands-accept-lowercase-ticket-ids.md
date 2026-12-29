---
id: T-164
title: pickle ticket commands accept lowercase ticket ids
project: pickle
depends-on: []
spawned-by: []
impact: low
complexity: low
cost: S
---

# T-164 — pickle ticket commands accept lowercase ticket ids

## Outcome

After this ships, you can type a ticket id in any case: `pickle ticket set t-001 --process
unattended` does exactly what it does with `T-001`. The files, the board and the command's own
output still show `T-001`.

## Description

Today every ticket id typed at the `pickle ticket` commands must be uppercase. Checked on
2026-12-29 against a build of `main` in a throwaway install:

- `ticket set|move|hold|answer t-001 …` fails with `ticket t-001 not found`, although T-001
  exists. The lookups compare the id exactly as typed (`internal/ticketset/ticketset.go`,
  `internal/move/move.go`, `internal/move/hold.go`).
- `--family t-002` (on `ticket set` and `ticket new`) and `--spawned-by t-001` fail with
  `"t-001" is not a ticket id`, because `ticket.ValidID` is uppercase-only.

The status argument of `ticket move` already ignores case (`flow.Definition.ByToken`), so the id
beside it is the odd one out. A configured `ticket_prefix` can only be uppercase
(`ticketPrefixRE` in `internal/config/config.go`), so a lowercase id is never ambiguous.

Wanted: uppercase the id where the CLI reads it, in `internal/cli/ticket.go` — the positional id
of `set`, `move`, `hold` and `answer`, plus the values of `--family` and `--spawned-by`. Written
frontmatter, History lines and printed output carry the uppercase form.

Unchanged: what is accepted on disk. `ticket.ValidID`, the filename pattern and `board audit`
stay strict, so a hand-written lowercase id in a ticket file is still reported.

Open for refinement: whether `pickle serve` should also accept `/t/t-001`. Its handler uses the
same `ValidID` check, so from reading the code it returns 404; this was not run.

## Implementation Plan

<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-29 — created (TO DO). source: chat: user asked whether `pickle ticket set t-001 --process unattended` is accepted; it is not, and nothing documents that as deliberate
