# 484: a long plan pushed the chat away

**Date:** 2026-12-25. **Reported by** DiberiumDai (Discord, #bug-report): a
legion wrote a plan, and its opened list has no scroll bar and can't be
scrolled.

## What happened

The plan card and the todo card over the composer drew every step, with no
limit to their height and no scroll container. With a few steps that is fine.
At 102 steps the card was taller than the window: it took the whole chat and
ended below the window's edge, so neither the steps past it nor the messages
could be reached. A herdr chat's task list was already capped (220) and
scrolled; the two in Alma's own chat were not.

## Fix

- Both lists are a `ui.Scroll` of at most a third of the window
  (`cvIndListMax`), so with both open the header, some chat and the composer
  still fit.
- An open list starts at the step being worked on and follows it, except under
  the pointer of someone reading it (`cvIndBring`).

Found on the way, in the screenshots: "50 out of 100 tasks completed" read
"50outof100taskscompleted". `mgRoll` gives every character a cell of its own,
and a space alone in a cell is a line's trailing space, 0 wide. It now has the
width it has between two characters (`mgRollCellW`), in `mgClock` too.

## Lesson

A list whose length the agent decides needs a cap and a scroll container from
the start: test it with a hundred items, not with four.
