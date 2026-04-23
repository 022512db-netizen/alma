# Q1: first-responder promotion on bgclick — does Codex handle it?

Verdict: Our bgclick-rev reproduction delivers clicks to a backgrounded window's view hit-test (SwiftUI's `onTapGesture` fires on EchoApp), but does NOT make the clicked view first-responder. Typing via the stock keyboard path after a bgclick goes nowhere. The skill does not cover this gap. Open for future investigation.

## Evidence

Smoke 1 (EchoApp): click on the red counter area → counter increments. SwiftUI's onTapGesture works on a non-first-responder view because it's wired directly to mouseDown/mouseUp in the gesture recognizer.

Smoke 2 (TextEdit): click inside the text area → no caret appears, subsequent `type_text` keyboard events are silently dropped. TextEdit's NSTextView requires itself to be first responder for key insertion; the bgclick does not promote it.

## Implication

For use cases where we want to "click into a text field and then type", we need either:
- A separate "focus + type" path that does promote first-responder (likely via `makeKeyAndOrderFront:` or AX `AXUIElementSetAttributeValue` with `kAXFocusedAttribute`), accepting the brief activation side-effect, OR
- A way to promote first-responder without activation (possibly `kCPSNotifyKeyFocusTaken` — which our FocusStealth.swift already references).

## Why the skill doesn't cover this

The skill's invariants 8 + 9 are explicit that the CGEvent click path touches zero activation-adjacent API. First-responder promotion IS activation-adjacent (NSApp delivers first-responder changes tied to key-window changes). So the skill is accurate: clicks land, typing doesn't — by design.

Codex's broader helper (not the bgclick path specifically) handles typing via `AXUIElementSetAttributeValue(kAXValueAttribute)` — a direct AX-level text write, no CGEvent keyboard involved. That's the invariant 2 of the broader Codex memo (memory/project_codex_cua_architecture.md): "Text input: AXUIElementSetAttributeValue(field, kAXValueAttribute, str)." So Codex doesn't type via CGEvent on bg targets either — it bypasses the whole focus/first-responder problem by going straight to the AX value setter.

## Fix direction (future session)

Update `EventDispatch.typeText` to a two-path dispatch:
- if target is backgrounded AND has an AX focused text field, use `AXUIElementSetAttributeValue(kAXValueAttribute)` on that element;
- else fall back to the stock CGEvent keyboard path.

That closes the gap for all apps with a usable AX tree. For roughshod Electron that exposes no AX text fields, the gap remains — but that's outside bgclick-rev's scope.

Not blocking for this session's ship.
