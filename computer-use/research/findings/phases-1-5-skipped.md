# Phases 1–5: skipped (no IDA Pro + IDA MCP on this machine)

Verdict: Phases 1–5 of bgclick-rev cannot be run as the skill prescribes. We proceed on the skill's 9 invariants as priors, verified empirically via Phase 7 (EchoApp).

## What each skipped phase would have verified

| Phase | Purpose | What we'd have verified | Substituted by |
|---|---|---|---|
| 1 | Call-site audit — find `dispatchClick` | "Dispatch click to element %ld." log string → entry function | Blind trust the skill's `SYNTH_ENTRY` exists |
| 2 | Async continuation chain + 896-byte task frame | Offsets for buttonIndex, clickCount, flipY, windowRect, screen x/y, isActive | Invariants 2, 3, 4, 5 treated as a complete specification |
| 3 | dyld hash resolver | Resolved symbol set (CGEventSetIntegerValueField / CGEventSetLocation / CGEventSetWindowLocation / CGEventGetLocation / CGEventSetFlags / CGEventSetTimestamp / CGEventPostToPid) + hash salt | Plain `dlsym(RTLD_DEFAULT, "...")` works for all 7. No hash-walker needed in our reproduction. |
| 4 | CGEvent field map | Exact `setIntegerValueField(id, value)` call sites in Codex's synthesizer | Invariant 3 + invariant 7 + reference field table |
| 5 | Open-question hunt | One Q<N>-*.md per ambiguity | We seed Q1–Qn as we encounter them during Phase 6/7, not up front |

## Evidence we DO have (from prior DTrace + nm work on this machine)

- `nm -u` on both Codex Mach-Os: **zero** `_CGEvent*` imports → invariant 1 confirmed structurally.
- `nm -u` shows `_dlopen` / `_dlsym` imported → consistent with invariant 1's resolver path (doesn't confirm the hash-walker vs plain dlsym distinction, but we don't care — we use plain dlsym).
- DTrace on `SkyComputerUseClient` during NetEase "play today's rec" run: call chain was LaunchServices `_LSOpenStuffWithPreSanitizedURLs` → 4× paired `AESendMessage`. **No** `CGEventPost*`, **no** `AXUIElementPerformAction`, **no** `CPSSetFront*`, **no** `SLPS*Post*` observed. Interpretation: NetEase specifically goes through URL-scheme/AppleEvent, not the CGEvent synth path. The synth path still exists in Codex but was not exercised in that particular run.
- Live sampling (earlier session): 0 NetEase activations over 101s, 0 user HID events captured during the run. Matches invariant 8 (zero activation on the click path).

## Residual risks vs the skill's claims

**Invariants with high confidence** (direct evidence on this machine):

- #1 (no CGEvent static imports) — confirmed via `nm -u`.
- #8 (no activation calls) — DTrace absence across 101 s of an in-flight run.

**Invariants taken on faith from the skill** (no direct evidence on this machine):

- #2 (NSEvent-based construction vs. CGEventCreateMouseEvent from scratch)
- #3 (the 4 explicit field writes — especially the magic value `3` on field 7)
- #4 (location pipeline order and the specific `CGEventSetWindowLocation` private symbol)
- #5 (`kCGEventFlagMaskCommand` specifically; we have not seen the flag bits in Codex's flow — we rely on the skill's explicit note about `0x100000` vs `0x100` confusion)
- #7 (exact set of 12 auto-filled fields)
- #9 (AppKit `becomeKey` but not `DidBecomeActive` — verifiable on EchoApp, not on Codex)

**The two invariants that will break us if the skill is wrong**:

- If field 91/92 are wrong (e.g., fields differ on newer macOS), clicks will land at the coordinate but reach the wrong window. Detectable on EchoApp: with a second window on top, if the click lands on the top window's counter instead of EchoApp's counter, we know the WindowID routing isn't taking effect.
- If flags should be something other than `kCGEventFlagMaskCommand`, background clicks will be filtered by WindowServer and EchoApp's counter won't increment when EchoApp is backgrounded. Detectable: clicks work when EchoApp is frontmost but not when covered.

If either breaks, we fall back to: (a) install IDA, run Phases 1–5 as the skill prescribes; or (b) DTrace the Codex client during a click against EchoApp specifically and capture the actual `setIntegerValueField` + flags calls. Both are separate-day tasks.

## What we skip writing

- `research/sub_<addr>-*.md` per reverse-engineered function — we don't reverse-engineer any Codex function. We may still produce these for our own generated Swift→arm64 if a post-implementation audit becomes necessary.
- `research/open-questions.md` as a prefilled list — instead, open questions are filed as they arise during Phase 6/7, one file per question in `research/findings/Q<N>-*.md`.
