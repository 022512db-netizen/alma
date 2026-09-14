# Cross-thread reminders and lightweight time clues

## Evidence and scope

Three user-authored Discord messages describe a successful source-recall test,
a reminder invisible after switching threads, an unwanted report in a read-only
request, and a lightweight original-message date index. None has attachments.
Their timings are user measurements, not a fresh reproduction by us.

`fireBackgroundReplyNotification` suppresses delivery when **any** Alma window
has focus. A different conversation or Settings window is not evidence that the
recipient is seeing the completed turn. Suppression must match the actual route.

Existing temporal facts are explicitly indexed by a small-model call. Reading a
sidebar must not backfill old conversations or repeatedly call that model.

## Implementation boundaries

- Parse a bounded, documented date-expression grammar from new original human
  messages. Freeze relative dates against the source timestamp and recorded
  timezone, retain explicit clocks, and do not interpret claims as task status.
  Unsupported expressions remain outside this initial grammar: absence of clues
  is never proof that history contains no dated records.
- Persist source-specific clues and shared day-scoped seen receipts. Query only
  the selected active branch; edits and deletion invalidate the original index.
  Reading and acknowledging clues never schedules reminders or writes reports.
- Provide one real sidebar entry in all modes, with original-message navigation,
  bounded date-range queries, midnight/visibility refresh, and clear partial
  coverage. No automatic historical model fan-out.
- Strengthen the general read-only contract: chat output is the deliverable;
  reports, temporary files, scaffolds, commands with side effects and new
  reminders require explicit authority. This is prompt guidance, **not an OS
  sandbox**; a hard execution boundary must not be claimed from prompting alone.

## Additional issue found by actual application testing

The first source click produced a URL with `%23msg-...` inside the thread path.
Use a `message` query parameter for source-message navigation; retain legacy
fragment support. Test the actual resulting route, not only URI resolution.

## Gates

Date grammar and focused-route policy regressions; native SQLite source,
branch, invalidation, idempotence and receipt race tests; renderer/client types;
lint; application build; fresh isolated Alma profile for UI verification.
Do not disturb an existing Dev instance or its unsent user draft. No release
or Discord reply is authorized in this implementation turn.

## Verified on 2026-09-15

- Full unit suite: 1,568 passed, 13 skipped (216 files). Full native Electron
  SQLite suite: 104 passed (15 files). Changed-file lint, renderer and main
  TypeScript checks, and the normal application build passed. A parallel
  build/typecheck attempt was killed; the final serial normal build passed.
- Actual Alma, isolated profile and synthetic conversations, using DeepSeek
  `deepseek-chat`: all three sidebar modes expose the entry; source-relative
  dates, date filters, cross-thread original-message navigation, shared seen
  state, newly arriving unread clues and the real midnight transition worked.
  The resulting source URL uses `?message=...`, not an escaped nested fragment.
- Actual notification reproduction: sent a 60-item chat-only response in B,
  immediately switched to A and kept Alma focused. B completed at approximately
  00:30:11 UTC+8. Logs recorded `queued` with `focusedAlmaWindow: true` and
  `presented` for B while the next request and inspected UI remained on A.
  Presentation is verified; clicking the short-lived notification was not.
- Read-only test produced chat replies without report/plan/deliverable files;
  the workspace contained only Alma's existing scaffold/snapshot metadata.
  The isolated cron job list remained empty. No claim of zero app-owned writes
  or a hard read-only execution sandbox is made.
- No Windows hardware or exhaustive provider testing was performed. The
  isolated profile's pre-existing automatic Google tool-model selection hit an
  upstream retired-model error; this is not evidence of time-clue model calls
  or a successful tool-model test. The date index itself makes no model calls.

Evidence logs: `/tmp/alma-time-clues-unit-final-20260915.log`,
`/tmp/alma-time-clues-native-complete-20260915.log`,
`/tmp/alma-time-clues-build-complete-20260915.log`,
`/tmp/alma-time-clues-lint-final-20260915.log`, and
`/tmp/alma-time-clues-final-runtime-20260915.log`.

Initial-version limits remain visible in the UI: bounded fixed date grammar,
no automatic historical backfill, explicit acknowledgement of displayed
today-clue IDs, and clues are neither reminders nor completion evidence.

## User visual review follow-up

The first layout repeated complete multi-date quotations per clue, exposed raw
ISO timestamps and technical coverage text by default, padded the dialog and
header twice, and used equally prominent date inputs and disabled pagination.
The user rejected this screenshot. Refine the renderer into day-grouped original
clauses, a compact segmented range control, explicit separation of today's
matches and other current-thread clues, and progressively disclosed original
source/coverage details. Preserve the full original quotation and recorded
timezone, keep pagination available when needed, and use inclusive endpoints in
the custom-range UI while retaining the API's exclusive end contract.

The long-reply follow-up exposed a source-position race: route navigation was
correct, but the reference effect marked a target consumed before its delayed
scroll executed. A loading/reveal rerender could cancel the timer and prevent a
retry. Gate on the destination thread's ready/revealed list and actual message,
resolve stable slots to the selected row, and consume only after execution.
This is view-only and does not write message arrays or active paths.

Repeated warm navigation still revealed an independent pull-back: imperative
`scrollToMessage` disabled Chat's follow flag but not the virtualizer's internal
pin gate. Treat source/timeline jumps as deliberate reading intent at that gate
as well; otherwise late data/measurement updates can pin the view to the end.

Warm cross-thread navigation also requires a correct initial virtualizer
location, not a delayed fight with its initial bottom mount. Key the mounted
list by its actual data thread (not a URL that may still be awaiting data), and
provide the resolved source row as its initial location. Normal navigation
retains the last-row/end default; unknown anchors retain that fallback. A
deterministic initial-location regression covers these alternatives.

### Follow-up verification

- 50 focused tests passed, including the message-state ledger, date grammar,
  exact-clause grouping/calendar presentation and initial source-location
  defaults. Changed-file lint and renderer TypeScript checks passed. Final
  normal application build passed (`alma-time-clues-ui-build-final3-20260915.log`).
- Actual isolated Alma: day grouping shows 09:30 before 15:00; the four date
  clauses no longer repeat the whole multi-date quotation. Source disclosure
  retains the full quote, original title and localized source time/timezone.
- Actual date entry: an end date before the start date is rejected visibly;
  selecting September 15–25 includes the September 25 clue; a September 2027
  empty range displays a proper indexed-clue empty state.
- Actual long-history source positioning: reload and repeated warm cross-thread
  navigation show the original candidate at the top, not the final 60-item
  reply. Ordinary sidebar thread selection still opens at the newest reply;
  clicking a source from that same thread then returns to the original message.
- The fixed-height dialog has one scrollable results region, compact selected
  range controls, a visible close button, secondary source disclosures and
  collapsed coverage information. The isolated Alma review window is retained.

No release, push or Discord reply was requested for this visual follow-up.
