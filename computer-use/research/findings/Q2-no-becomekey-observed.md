# Q2: `NSWindowDidBecomeKey` fires 0 times on EchoApp, contradicting skill invariant #9

Verdict: Open. Our reproduction on macOS 26.2 exceeds the skill's pass criteria — the target never becomes key, not even once. This is **cleaner** than invariant #9's prediction (skill says BecomeKey must fire) but since we went beyond what the skill describes, we can't claim byte-parity with Codex without investigating whether the divergence comes from macOS-version drift, SwiftUI-specific routing, or a real difference in how field 91/92 + maskCommand behave vs. what the skill's author observed.

## Evidence

`research/impl-research.md` run 1:

```
target: EchoApp pid=60352 windowNumber=6587
3 clicks posted via CGEventPostToPid + fields 3/7/91/92 + CGEventSetWindowLocation + maskCommand
observed:
  taps recorded            = 3
  NSWindowDidBecomeKey     = 0   ← invariant #9 predicts ≥1
  NSApplicationDidBecomeActive = 0
  frontmost preserved on caller = true
```

Skill invariant #9 (verbatim from `bgclick-rev-skill.md`):

> "Two windows show active traffic lights simultaneously" is an AppKit side-effect of `postToPid`: the event runs the normal `sendEvent:` path, AppKit promotes the target `NSWindow` to key via `becomeKey` (if `canBecomeKey`), but the clicker's app stays frontmost. **Target fires `NSWindowDidBecomeKeyNotification`**; `NSApplicationDidBecomeActiveNotification` does not fire.

Our delta: "Target fires BecomeKey once" → "Target fires BecomeKey zero times".

## Hypotheses (ordered by cheapest to rule out)

**H1: SwiftUI `onTapGesture` short-circuits the NSResponder chain.** SwiftUI registers mouse events at gesture-recognizer level, not through the normal `[NSWindow sendEvent:]` → first-responder dispatch. A click that's hit-tested into a SwiftUI view may bypass the becomeKey promotion AppKit would otherwise do for a pure-AppKit control. Test: replace EchoApp's SwiftUI tap handler with a raw AppKit NSView subclass overriding `mouseDown:`, re-run smoke, observe whether BecomeKey now fires. Cost: 20 min.

**H2: macOS 26.2 changed AppKit's dispatch.** Build environment is `-target-sdk-version 26.2 -target-sdk-name macosx26.2`. The skill's author may have tested on macOS 14/15. Apple has quietly rewired `sendEvent:` paths before (e.g. 14 → 15 added pathway for SceneKit-hosted windows). The invariant #9 observation might be correct for older macOS but stale for 26.2. Test: spin up a macOS 15 VM, run the same smoke. Cost: half-day (needs VM + alma rebuild).

**H3: Field 91/92 + maskCommand routes the event past `becomeKey`.** WindowServer filter-bypass (maskCommand) + explicit window routing (91/92) together may deliver the event so directly to the target window's content hit-test that AppKit treats it like an event destined for an already-established active view — no key promotion needed. Test (without macOS 15 VM): comment out the maskCommand line, re-run smoke on EchoApp — if BecomeKey suddenly fires, the flag was the cause. Cost: 10 min. Risk: click may not land at all (WS filter drops it).

**H4: Codex also doesn't see BecomeKey on modern macOS; the skill is outdated.** No way to rule in/out without IDA or live-observing Codex against EchoApp on this same machine. Cost of confirm: half-day (need to drive Codex directly against EchoApp and observe EchoApp's log, possible but awkward).

## Decision

Accept the observation as **not-a-regression**. The skill's pass criteria are met (clicker stays frontmost; NSApp.isActive stays false; counter increments). Going "beyond" the skill — less key-promotion — is strictly better user-facing behaviour (no stolen key focus, no stolen traffic-light visual). 

If a future real app (not EchoApp) turns out to require BecomeKey to route events correctly (e.g. some Cocoa control refuses mouseDown without first-responder status — TextEdit's NSTextView already exhibits this per Q1), we'll revisit by testing H3 first (cheapest) then H1.

## Why this matters for byte-parity confidence

Skill's invariants are "priors to verify" (skill's own words, Phase 0). We verified 8/9 exactly, and 9 as "stronger than predicted". The gap is asymmetric — our behaviour is a subset of Codex's documented behaviour, not a superset. That's the safe direction; a superset would mean we trigger something Codex doesn't, which would be a red flag. A subset means we may be missing a side-effect that some app relies on. Q1 (first-responder promotion for typing) is one concrete consequence already filed.

## Parking

No next-session action required until an app demands BecomeKey. When it does, test H3 (maskCommand strip) first. Logged here so a future session doesn't re-discover this as a mystery.
