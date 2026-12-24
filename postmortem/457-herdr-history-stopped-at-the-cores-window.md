# PM-457: a terminal's history stopped at 256 KB, its newest lines missing

- **Date**: 2026-12-24
- **Severity**: P1 (what a terminal printed could not be scrolled back to)
- **Reported by**: xiaoyumuxi (Discord)

## What happened

Scrolling back in a herdr terminal on the desktop left out part of the
history, and no amount of scrolling brought it back. It showed in terminals
whose program prints a lot of color (omp's tool boxes).

## Cause

herdr-core sends a watcher 256 KB and then waits for credit: a frame that
says how much was read. The live view's attach gives it. The one-off read
behind the history (`CoreClient.Observe`, and `observe` in
`electron/herdr/core-client.ts`) never did. A redraw longer than the window
stopped there, 15 ms of quiet looked like its end, and the read answered as if
it were whole.

The redraw starts with the oldest line, so what was lost was the newest part:
of 2,856 lines the view got the first 760, the last one cut inside a color
code. Below them it went straight to the live screen.

A second, smaller fault: the desktop counted the lines after it had dropped
the blank rows at the bottom. A full read with blank rows then looked like the
end of the history, and the view stopped asking for more.

## Fix

- `Observe` gives credit for every frame it reads, in Go and in Node. With
  history asked for, it also waits longer for the next frame (120 ms, 2 s in
  all) on cores that don't mark the redraw's end.
- `ReadHistory` counts the blank rows when it decides whether there is more.
- The "Click to type in the terminal" hint is gone: it covered the terminal's
  last lines, and a click anywhere already types there.

## Lessons

- A protocol with flow control needs credit on every path that reads, one-off
  reads too. The fake core in the tests sent everything at once, so nothing
  failed; it now has a window (`TestCoreClientObserveLongHistory`).
- "It went quiet" is not "it is complete". When the end is marked, a read that
  ends without the marker is worth doubting.
