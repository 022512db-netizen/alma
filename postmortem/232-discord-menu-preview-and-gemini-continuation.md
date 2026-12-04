# Discord feedback: menu positioning, HTML toolbar and Gemini continuation

## Evidence (2026-09-14)

Read messages 1548396868382236823, 1548436810911186999,
1548751237326045315, 1548930370764808242 and 1548930511953592331
in the authenticated Discord channel, including all three full-size attachments.
The Windows stability message gives no concrete reproduction. It cannot be
classified as fixed. The last two messages describe one Gemini first-turn stop;
the screenshot shows gemini-3.8-flash-high, a preamble and four tools, not an
upstream error or a proven provider finish reason.

## Code-level defects and scope

* The macOS detached More menu adds CSS viewport coordinates to native DIP
  window bounds without webContents zoom conversion. Its size report and arrow
  offset likewise cross those coordinate spaces. In-app Windows/Linux menus
  must retain CSS coordinates. Confirm with a zoomed actual Electron instance.
  Centering solely on the trigger also puts the bubble outside its owner. The
  fix constrains the visible bubble to the owner and the native window to the
  display, retaining its transparent shadow gutter.
* ArtifactPanel does not reserve Layout's Windows/Linux window control overlay,
  unlike ArtifactSidebar. The screenshot shows two close icons overlapping.
  Reserve that chrome in rem units and let the toolbar wrap at narrow widths;
  verify both the legacy artifact panel and workspace dock at different widths.
* Gemini prepareStep reminders consume the same three-count budget as outer
  stopped-stream retries. Three reminders can leave no actual recovery attempt.
  AttemptCompletion's description also incorrectly demands human confirmation
  of tool results, contradicting the automated tool loop. Separate reminder and
  recovery budgets, stop recovery on cancellation/errors/completion, and test
  the production policy rather than a copied conditional.

No new tools, normal-profile changes, Docker, release or external replies are
part of this investigation. Deterministic tests do not prove Windows hardware
or the customer's upstream Gemini session was reproduced.

## Verification and remaining limits

Final source: fix/discord-five-20260914, isolated from v0.4.40 (b7992b5288).
Full unit suite: 1558 passed / 13 skipped; native Electron/SQLite: 97 passed;
both TypeScript configurations and complete build passed. Strict lint of all
changed source/tests passed. Whole-source strict lint remains red in 14
unchanged paths (unused disable directives); checking HEAD's ACP source via
stdin reproduced that baseline failure. Generated bin/tui also fails the
unfiltered root lint command. Neither failure is reported as a clean pass.

Used a separate dev-only ALMA_USER_DATA_DIR and a snapshot of the previous
owned test database, not the normal user profile. Disabled mobile relay and
Telegram in that new profile. The first attempt stalled before main generation
in memory retrieval; cancelled it and disabled memory only in this test
profile. This is not evidence about the customer's Gemini incident.

Actual Alma with Google gemini-3-flash-preview executed four separate Bash
printf calls plus AttemptCompletion and displayed the four-word answer without
a follow-up "continue". Its second, tools-free turn produced the requested HTML.
Both answers persisted and were re-opened after restarting the owned instance
with the complete renderer build. The code view and HTML preview entry opened.
The customer's gemini-3.8-flash-high/provider is not configured here and has not
been tested; no claim of same-provider reproduction or all-provider acceptance.

Actual native menu geometry in the final build, visible=true:

* zoom 1: trigger y=793, native menu y=497/h=296; arrow gap 6 DIP.
* zoom .912870929: trigger y=797, menu y=501/h=296; arrow gap 6 DIP.
* zoom .760725774: trigger y=783, menu y=487/h=296; arrow gap 6 DIP.

At each scale the native popup zoom was 1. Its x=123 plus 16-DIP shadow places
the bubble at x=139, inside the owner rather than centred off its left edge.
The native screenshot API captures the main window, not a composite of this
separate inactive popup; the positioning evidence is actual BrowserWindow
bounds/visibility, not a claimed full-popup screenshot. Restored zoom to 1.

Windows toolbar variants, density reservation, long CJK title, buttons and
fullscreen are component-tested, not Windows-hardware tested. Stopped UI
automation when a live, non-test draft appeared; preserved it without sending
or clearing. Do not stop that window or overwrite the draft without direction.
The nonspecific Windows stability report and exact Gemini provider/model need
user input. No merge, release or Discord reply performed.
