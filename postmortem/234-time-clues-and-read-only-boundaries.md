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
