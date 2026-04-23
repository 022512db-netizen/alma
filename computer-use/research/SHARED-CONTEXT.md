# SHARED-CONTEXT — Alma bgclick reproduction

Every sub-agent / future session reads this file before starting work on the CGEvent click path.

## Target

Alma Computer Use, the sidecar binary at `computer-use/Alma\ Computer\ Use.app/Contents/MacOS/AlmaComputerUse`. We are reproducing, in our `src/EventDispatch.swift`, Codex Computer Use's CGEvent-synthesised click path so that Alma can click background windows without activation, without cursor theft, and without flicker.

Reference target (the thing we are *reproducing*, not auditing byte-exact): Codex Computer Use 1.0.755 at
`~/.codex/plugins/cache/openai-bundled/computer-use/1.0.755/Codex Computer Use.app/`:

- Service: `Contents/MacOS/SkyComputerUseService` (Mach-O 64-bit arm64, 11.3 MB)
- Client : `Contents/SharedSupport/SkyComputerUseClient.app/Contents/MacOS/SkyComputerUseClient` (Mach-O 64-bit arm64, 10.0 MB)
- Team id: `2DC432GLL2`
- Bundle ids: `com.openai.sky.CUAService` + `com.openai.sky.CUAService.cli`
- Entitlements of note: `com.apple.security.automation.apple-events = true` (consistent with the LSOpen/AESendMessage fanout observed during the NetEase "play today's recommendation" run).

## IDA MCP status — NOT ATTACHED

The skill's Phase 1–5 require IDA Pro + IDA MCP. We do not have that.

Consequence: we take the skill's 9 invariants as **priors** and verify them empirically via EchoApp on host (Phase 7), not against Codex's decompiled continuation chain. Phases 1–5 are documented-as-skipped in `research/findings/phases-1-5-skipped.md`. Residual risk is: if Codex changed or extended any invariant in 1.0.755 beyond what the skill documented for earlier revisions, we will not catch it via IDA — only via EchoApp diverging behaviour.

## Triage — import tables

Run `nm -u` over both Codex binaries, filtered for event/AX/dyld primitives:

```
AX primitives:        _AXUIElementPerformAction, _AXUIElementSetAttributeValue,
                      _AXUIElementCopy* (8 variants), _AXUIElementCreate{Application,SystemWide},
                      _AXUIElementCopyElementAtPosition
Window enum:          _CGWindowListCopyWindowInfo, _CGWindowListCreate,
                      _CGWindowListCreateDescriptionFromArray
dyld primitives:      _dlopen, _dlsym
CGEvent primitives:   (none)  ← confirms invariant #1: no static import
```

Zero `_CGEvent*`, zero `_NSAccessibility*`, zero `_SLS*`, zero `_CPS*`. Matches the skill.

## The 9 invariants (priors — verify against EchoApp before trusting in prod)

See `memory/reference_bgclick_skill.md` for the full table + failure modes. Summary here:

1. **No static CGEvent imports**; resolved via dyld-hash walker (we use plain `dlsym` in our reproduction — functional equivalent without the anti-analysis).
2. **Synthesis path**: `+NSEvent.mouseEventWith...` → `.cgEvent` → 4 explicit field writes.
3. **4 explicit fields** on the CGEvent: 3 (button), 7 (subtype = 3 magic), 91 (CGWindowID), 92 (CGWindowID same).
4. **Location pipeline**: `CGEventSetLocation(screen pt)` → read back → window-local via translation → `CGEventSetWindowLocation(local pt)` (private, dlsym).
5. **THE SPECIAL BIT**: `flags = kCGEventFlagMaskCommand` (`0x00100000`) when target `!isActive`. **NOT** `kCGEventFlagMaskNonCoalesced` (`0x100`).
6. **CGWindowID** from `CGWindowListCopyWindowInfo(.optionOnScreenOnly, kCGNullWindowID)` filtered by `kCGWindowOwnerPID`, read `kCGWindowNumber`.
7. **12 auto-filled fields** by `.cgEvent`: 0, 1, 2, 41, 43, 44, 50, 51, 55, 59, 102, 108. **Do not double-write.**
8. **Zero activation on click path** — no `activateIgnoringOtherApps:`, no `AXFrontmost`, no SLS/CGS.
9. **Dual traffic lights is normal AppKit** — `becomeKey` fires, `NSApplicationDidBecomeActive` does not. Target `NSApp.isActive` stays `false`.

## Writing rules for this workspace

- Every function we reverse-engineer gets its own `research/sub_<addr>-<label>.md` — but since we're not decompiling Codex, this rule applies only if we end up inspecting our own generated assembly (e.g. to confirm dlsym resolution fires).
- Every open question gets `research/findings/Q<N>-<slug>.md`.
- First line of every file is a one-sentence verdict.
- Evidence follows the verdict. Addresses, Hex-Rays excerpts if available, otherwise DTrace / empirical observations.
- No negations in file names or titles (per global CLAUDE.md convention): prefer positive framings.

## Non-goals

- **Not** aiming for byte-exact parity with Codex's 896-byte async task frame, hash resolver, or continuation chain. Those are anti-analysis / async-plumbing artifacts; functionally irrelevant to the reproduction.
- **Not** replacing the AX-first dispatch path in `AXBridge.swift`. The CGEvent synth path is the Layer-3 fallback, only engaged when AX is empty or the agent explicitly requests it.
- **Not** shipping the reproduction to `main` until EchoApp smoke test passes all 4 pass criteria.

## Pass criteria (copied from skill Phase 7)

For a click at `(x,y)` on a target window:

1. Target's tap counter increments by 1 per click.
2. Clicker (alma daemon's host process) stays frontmost — `NSWorkspace.shared.frontmostApplication` unchanged.
3. Target's `NSApp.isActive` stays `false` (observed via a test hook inside EchoApp, or via `AXIsApplicationActive` proxy from the outside).
4. Target fires `NSWindowDidBecomeKeyNotification` only — **not** `NSApplicationDidBecomeActiveNotification`.

Miss any of the four → the reproduction is incomplete; do not ship.
