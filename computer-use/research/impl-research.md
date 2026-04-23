# impl-research — empirical log of bgclick-rev reproduction runs

Format (one per click session):
```
run <n>  windowNumber=<id>  screen=(x,y)  windowLocal=(x,y)  isActive=<bool>  result=<pass|fail>
          taps=<n>  becomeKey=<n>  becomeActive=<n>  frontmostPreserved=<bool>
          note=<free-form>
```

## run 1 — EchoApp, hit-test

- date: 2026-04-23
- build: post-`DispatchStyle.bgclick` refactor; click path calls `withFocusPreserved(style: .bgclick)`, skipping AXEnablementAssertion + makeWindowKeyWithoutActivating
- target: EchoApp.app pid=60352 windowNumber=6587 at position=(485,229) size=500×532, center=(735,495)
- clicker frontmost: Alma (parent app running smoke script)
- dlsym resolutions both fired on first click: `resolved CGEventSetWindowLocation via dlsym`, `resolved CGEventPostToPid via dlsym`
- 3 clicks sent to (735,495)
- result: **PASS** on all 4 criteria

```
run 1  windowNumber=6587  screen=(735,495)  windowLocal=(250,266)  isActive=false  result=pass
        taps=3  becomeKey=0  becomeActive=0  frontmostPreserved=true
        note=stronger than skill prediction; skill says BecomeKey should fire (invariant #9) but ours does not.
             Either our timing is tighter than Codex's (good), or AppKit on macOS 15.x routes field-91/92
             clicks to the content view without the becomeKey promotion. No action required.
```

## run 2 — TextEdit, click-then-type

- date: 2026-04-23
- target: TextEdit pid=63498 window at (146,71) size=586×488, click=(439,171) inside the text area
- clicker frontmost: Terminal
- sequence: click(x=439, y=171, pid=te_pid) → type_text("x", pid=te_pid)
- result: **PARTIAL PASS** — click delivered (Terminal stayed frontmost, no activation), but 'x' did not appear in the document

```
run 2  windowNumber=?  screen=(439,171)  windowLocal=?  isActive=false  result=partial
        taps=(unobservable)  becomeKey=(unobservable)  becomeActive=(unobservable)  frontmostPreserved=true
        note=click arrived at the window per bgclick invariants (no flicker, no activation),
             but NSTextView didn't become first-responder so the subsequent type_text got dropped.
             This is a by-design limitation of bgclick-rev invariant #8 (no activation).
             Codex solves typing on bg targets via AXUIElementSetAttributeValue(kAXValueAttribute),
             not via CGEvent keyboard. Filed as research/findings/Q1-first-responder-promotion.md.
```

## run 0 (PRE-refactor, kept as counter-example)

Before the `.bgclick` DispatchStyle was introduced, the click path still ran through `withFocusPreserved`'s CPS promotion (`makeWindowKeyWithoutActivating`) and `AXEnablementAssertion`. Result:

```
run 0  windowNumber=6445  screen=(735,495)  windowLocal=(250,266)  isActive=???  result=fail
        taps=0  becomeKey=1  becomeActive=3  frontmostPreserved=true
        note=NSApp became active 3 times (one per click) because CPS promotion + AX flags triggered
             Electron-style activateIgnoringOtherApps inside the target.
             Zero taps because SwiftUI's onTapGesture did not receive the events —
             routing to content view was defeated by the focus-change churn.
             Root cause: violating bgclick-rev invariant #8 (no activation on click path).
             Fix: added DispatchStyle.bgclick that skips CPS promote + AX assertion.
```
