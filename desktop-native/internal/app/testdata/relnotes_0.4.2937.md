## 性能数据 · Performance numbers (alma-server background CPU and memory: before → after)

**1. A Mac with many agent chats no longer rereads their transcripts on every round.** The transcript scan caches were smaller than the number of chats on a busy Mac. Each round therefore evicted a chat and reread it from the first byte, and the largest transcripts were never finished at all.
- The caches now evict the file used longest ago, not the one read first.
- They also hold more: 256 job indexes (was 32) and 512 loop/goal scans per agent kind (was 64).

Medians of 6 runs, old and new builds alternated, on an 18-core Mac:

| | Before | After | |
| --- | --- | --- | --- |
| One round over 34 Claude chats with background jobs: CPU | 348 ms | **44 ms** | **−87%** |
| ↳ memory allocated per round | 175 MB | **31 MB** | −82% |
| `/api/herdr/ongoing` with 120 pi/omp chats (desktop and iOS poll it every 30 s) | 141 ms | **2.3 ms** | **61×** |
| ↳ memory allocated per request | 253 MB | **53 KB** | −99.98% |

After a start, each large transcript is read once and then kept. Before, the same reading repeated forever.

**2. Starting with many agent panes is lighter.** The whole agents snapshot used to be rebuilt once per named tab while starting. Rebuild requests that arrive during a rebuild now fold into one.

| Sandboxed server, ~485 terminals and ~20 agents | Before | After | |
| --- | --- | --- | --- |
| CPU used in the first 10 s | 3.73 s | **3.23 s** | −13% |
| CPU used in the first 60 s | 4.53 s | **4.00 s** | −12% |

**3. Skills rescans no longer run a regexp over every SKILL.md.** The frontmatter is now split with a plain string search instead.

| | Before | After | |
| --- | --- | --- | --- |
| Parsing a 12 KB SKILL.md | 1.46 ms | **0.034 ms** | **43×** |

## Features
- Mobile: Chats under a Lead can now be folded and unfolded from the chat list, matching desktop behavior. A setting lets you start them folded.

## Improvements
- Improved transcript scanning for computers with many chats so transcripts are no longer re-read every round.
- Reduced redundant screen updates when opening many agent panes by batching refresh requests.
- Skills scanning is faster and no longer uses slow text matching.
- Android: The chat composer no longer redraws unnecessarily during replies or taps.
- Android: The agents list under an open agent chat no longer refreshes constantly; it catches up when you return to it.

## Bug Fixes
- Android: The Back button now closes the composer’s More and effort menus instead of leaving the page.

