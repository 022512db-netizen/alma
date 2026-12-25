# 490: The Agents button was in nobody's menu

2026-12-25 · Discord: Ian

## What happened

On an iPad the chat list's bar had no Agents button, and no way to it: only
Hide Sidebar and a "…" that did not list it. New Chat was gone from the bar
too.

## Cause

Two things, each harmless alone.

- The bar folds its tools into the gear menu under 330 points, and shows all
  six buttons from there. Six need 380. The list is 340 wide on an iPad
  unless someone drags it, so by default the bar was over-full.
- iOS folds what doesn't fit into a "…" of its own, from the right. It leaves
  out every button that has no title. The Agents button was a bare picture
  with an `accessibilityLabel`, which that menu does not read. New Chat was a
  bare symbol.

Measured on an iPad mini: at 332 and 345 neither Agents nor New Chat could be
reached; at 360 Agents was back and New Chat was in the "…"; from 380
everything fit.

## Fix

- The bar knows three widths instead of two (`BarRoom`): tight, room for five,
  room for all. Between 330 and 380, when there are six buttons, the tools go
  into the gear menu and Agents and New Chat stay on the bar.
- Both buttons are a `Label` with a title, drawn as the icon only, so if iOS
  ever folds them they are still named in its menu.
- `IPadListBarUITests` drags through eight widths and looks for both.

## Lessons

- A toolbar button gets a title, always: `Label(…).labelStyle(.iconOnly)`.
  An `accessibilityLabel` is not one. (446 was the same trap in the iPhone
  Duo's rail.)
- A breakpoint is checked at the default width first, not only at its two
  ends.
