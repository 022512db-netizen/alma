# 486: A short model list took the window with it

2026-12-25 · Discord: Blues

## What happened

A context window set from the composer's gauge was back at its old size after
the desktop app restarted. Blues asked whether that was by design.

Not reproduced on Blues's own setup (we don't know which provider it was).
Reading every path that rewrites a provider's stored models found one that
loses the window in just this way, and a test of it fails on the old code.

## Cause

The window is kept on the model: `availableModels[].capabilityOverrides`, next
to the model's other settings (provider options, headers, extra body, image
mode).

Twenty seconds after every start, and every ten minutes, the server reads the
model list of a Magpie provider and drops the models Magpie no longer lists.
An empty list was known to prove nothing. A short one was not: Magpie answers
with the providers it has ready, so a list read right after both apps started
can miss a model that is back a minute later. The model left with everything
the user had set on it. Its id stayed switched on, so the picker still showed
it, with the catalog's window.

Nothing brought the settings back when the model was listed again.

## Fix

A model with settings of its own stays, as one added by hand already did, in
both servers (`gatewaylimits.go`, `gateway-limits-refresh.ts`). A model without
any is dropped as before: it comes back whole with the next fetch.

A model that is really gone and had settings must now be switched off by hand.
That is one switch, against a setting lost without a word.

## Lessons

- What a list leaves out is not proof that it is gone, least of all just after
  a start. The empty list was the visible case of the same thing.
- Before a cleanup removes a row, ask what the user wrote on it.
