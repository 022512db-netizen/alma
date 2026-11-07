# UI/UX 1:1 alignment backlog

The native rebuild currently targets "looks the same overall, polished".
Pixel-level 1:1 alignment with Electron is deferred to a later pass; this file
records every known place that is NOT 1:1 yet, so that pass has a worklist.

Format: area — what differs — measured gap (pixel diff vs the Electron reference,
light/dark, 1280×800 @2x unless noted) — suspected cause / fix hint.
Areas built after 2026-11-02 were checked by eye only (no diff); they are listed
with "eye-checked" and need a proper diff pass.

Reference tooling: `scripts/reference.mjs` style Playwright scripts run with
`tab-ref.sh`, native shots from the `TestE2E*` tests, diff with `pdiff2.py`
(see the integrator's scratch tools; port them into `scripts/` before the pass).

## Main window chrome (chatview)
- Long-thread scrolled/followed: residual is Electron Virtuoso re-measure drift (deliberately not emulated). List/bubble padding fixed (cg_align.go).
- Context gauge popover — ±1 device px baseline raster difference.
- Debug panel: dbg-7-scroll-after 4.1/3.6% — Electron's Scroll tab is always empty (logScrollEvent never called); native logs entries. Left as is.
- Crew panel motion frames: re-shot against a recreated seed (testdata/crew_seed*.sql, r1-out/crew ref). Full frames 0.9–2.6%. Rows sit within 0.1–0.2 DIP of Electron, so the 1 DIP row offset is gone.
- Project-suggestion dialog-in-100 2.58% — AA during the animation.
- Fast launch reveal ported (fr_reveal.go; Win/Linux controls in the buttons stage; 4s safety reveal Electron lacks). Sidebar/buttons layers may compute to ease-in-out (transition-all duration-500) vs native ease-out — check a ref dump; no Electron frame refs for the reveal; mac traffic lights can't fade.
- Palette blur snaps on at the end like Chrome (frPalFrostRamp=false); true ramps it like the other dialogs.
- Christmas stocking — ≈5% — glyph raster on the knit texture.
- Split panes dark: text AA. Main/Settings now 26px window corners on mac (vb_window.go); real-window fullscreen corner check pending.
- FocusActivityCard — written, not mounted until artifactFocusMode exists.

## Sidebar
- CJK font stack: ja (Hiragino), zh-CN (PingFang SC) and zh-TW (PingFang TC, origin's stack; fx_locale.go) via cgDocRoot.
- Row motion now 1:1 with Electron behind `sxMotionPolish = false` (flip to true for the smoother fold).
- Project top fade judged equivalent (no dedicated comparison shot).

## Composer
- Queue / @-picker (r3 pass, refs re-shot same day/seed by r3-out/r3-cmp-ref.mjs, the lost cmp-ref.mjs replaced): queue 2.2% → 0.49%, queue hover 0.47%, @-picker dark 1.22% / light 1.01%, @-picker in thread 1.19%. The rest is the random workspace path (tmp.XXXX) and the date rows' clock; rows, icons and highlight sit at the ref place.
- File quote: popup not re-measured when a translation lands; closes on a new drag start; translated code lines revert once scrolled out (virtualized); virtualized code view quotes only rendered lines; home composer shows the quote card (Electron sends the quote but shows no card — decide which way).
- Plugin slash commands: f2 — listed from GET /api/plugins/commands (getAllCommands, so runtime context.commands.register commands too; manifest fallback on an unpatched server), refreshed every 5s like usePluginCommands, in the home and the thread composer's "/" picker; execution through /api/plugins/execute-command. As in Electron the command palette does not list plugin commands (useCommandPaletteItems has none). TestE2EF2PlHost (testdata/plugins/f2-sample).
- Edit composer: ~~height cap approximated (0.35 × window height)~~ (closed by z5: 280, TestE2EZ5EditCap); custom caret (cz_caret.go) snaps instead of Electron's predictCaretMove path; click glide not diffed frame-by-frame.
- Snow pile is anchored to the form card, not the composer-shared wrapper — differs from Electron when the queue/goal strip shows above the card; unshot (December only).

## Messages
- Streaming word fade 600ms per word on CSS ease-out (cubic-bezier(0,0,.58,1), markdown.Reveal.Ease; fixed 2026-11-02). Electron paces at ~75% arrival rate (useSmoothStreamContent); mygo catches up in 250ms — feel check. Lightbox entrance (fade + 0.95→1 zoom, 200ms) has no Electron frame refs.
- ~~Translate: plain text (loses inline formatting); matched by paragraph text not message id; dotted not dashed underline; no re-translate of part; never seen succeed live (sandbox 502).~~ closed by x1 (formatting kept, matched by message id); fa1 re-audit found nothing left
- r3 pass (TestE2EMx): selection pill light 6.50% → 0.83%, dark 8.58% → 1.07% (pill raise/edge/icon from CSS, r3_selpill.go; ::selection colour from index.css oklch rule, theme/r3_selection.go; thread order sorted like Electron, api/r3_threadorder.go); scratch toast 0.96/2.24% → 0.70/0.80% (AA only); snippet dialog 0.34/1.21% → 0.34/0.28%. Snippet placeholder fixed (u2): Chromium snaps the fractional-y (369.6) input 1 device px down and its text ≈0.6 DIP; compact-density g3Input now Margin(0.5)/Height−0.5/padding-top 1.25, pjDlgTitleIcon title LineHeight(lhSm); placeholder ink centre 769.16 → 770.28 (ref 770.33); mx-snippet light 0.31 → 0.18%, dark 0.24 → 0.17%. s1: selected text in single-line inputs now draws in PrimaryForeground (mygo Theme.SelectionText, set by theme/s1_selection_text.go; textareas keep their colour, as in Electron). Single-line fields also fill only the font's ascent+descent, not the line box (mygo inputSelection): selection rect now follows the snapped baseline (t1 pass, mygo inputSelection takes the line's y) — re-shoot to confirm rows 792–817. t2: only components/ui/input.tsx carries selection:text-primary-foreground in origin, so cmdk CommandInputs and raw <input>s opt out with mygo's per-editor PlainSelection(): command palette, composer model menu + modelMenu, capabilities search, settings sidebar search, sidebar rename, tool-model / provider / embedding / UI-font / channel-binding pickers, project list picker, emoji picker (u2 verified by shots vs Electron refs, TestE2EU2Sel + u2-out/sel/sel-ref.mjs, select-all light/dark: palette 0.19/0.23%, sidebar rename 0.25/0.36%, settings sidebar search 0.89/1.81% (corners/AA); fill colour and glyph extents match. chModelPopover = origin PromptInputModelCombobox (ai-elements/prompt-input.tsx:1669, raw <input>, no selection classes) — now PlainSelection too. Sidebar rename no longer shows the delete X while renaming (ThreadDeleteButton is group-hover only). Palette input text and placeholder drawn 1 DIP lower like Chromium (palette.go, padding-top 2 in the same 39): ink rows 276–300 → 278–302 @2x = ref; pal-sel 0.19/0.23 → 0.16/0.21%, placeholder shot u2-pal-ph 0.18/0.23%). Blockquote pl-4 now 13px (mygo markdown Theme.QuotePadding) — not shot by any e2e. Old toolbars in mainpane.go (~169, ~321) untouched.
- Streaming sound effects: cached WAVs via platform player, not Tone.js (unheard).
- Mermaid: ER crow's-foot + composite state groups done (mz_mermaid.go); notes/xychart tooltips absent in Electron too. Flowcharts now place nodes ELK-layered style (mz_mermaid_elk.go: dummy chains, barycenter crossing minimisation, Brandes-Köpf with the 28/10/12 spacings, ELK node sizes, beautiful-mermaid's fan-out/fan-in bundling, spread ports, orthogonal bends at the layer gaps; TestMzElkPlacement, across-flow positions within ~5px of the bm 1.1.3 refs in wt/e2-out/elk). Remaining: ELK's along-flow layer spacing after alignLayerNodes (native keeps 48 + label room), labelled-edge label placement, ELK's hyperedge slot assignment when several bends share a gap, subgraphs are not laid out as ELK compound nodes. m2 (2026-11-04): superseded for every type beautiful-mermaid renders — the block now runs Electron's own renderer (beautiful-mermaid 1.1.3 + elkjs + mermaidRender.ts wrappers, bundled as m2_bm.js.gz, in goja on a worker goroutine, m2_bm.go) and paints its SVG (m2_svg.go); the native layout above stays as the fallback and as the interim frame while a layout runs (closed blocks wait up to 150ms). Diagram-box diff, 15 types x light/dark: 4.87% → 1.92% unshifted, 0.43% at the best 1-device-px shift (residual 0.18–0.71%, AA). Left: the y +1 device px comes from LayoutUnit truncation of the user turn's line heights above (shared message layout); Chromium's x snap for small-fraction svg origins; toolbar button set and the streaming render not diffed; THIRD_PARTY_NOTICES needs goja (MIT), beautiful-mermaid (MIT), elkjs (EPL-2.0), entities (BSD-2).
- Infographics: SVG download wraps a 2x PNG (diagram drawn natively, not true vector); item icon service 404s in both apps.
- Twemoji bundled (not CDN) — credited in THIRD_PARTY_NOTICES.md; favicon miss list in memory only, as origin's faviconMisses.
- Sources: per-occurrence chips, thinking-body chips, markdown user bubble, i18n'd labels (mz_src.go/mz_user.go). Remaining: dir detection os.Stat (local only); resources button ignores dock fold width / legacy panel / Win98 offsets.
- Timeline full-frame dark ≈2.25% is the polref duplicate-thread sidebar artifact (≈1% with sidebar masked).
- Tools: artifacts parsed per part and not while streaming. Task card sticky header + collapse-while-pinned done (ts pass, mygo Sticky); header follows the body in tab/a11y order (reversed column). Task diffs now 0.8–1.6% (composer/AA). Inline-code file-path links, localhost PreviewLinkChip and https InlineCodeLink done (ts_fileref.go, ts_codelink.go, mygo Options.CodeLink). Preview start follows /ws/preview (error page + Retry/Fix with AI match); native reconnects a dropped socket and has no 'WebSocket connection timeout' error (starts anyway after 5s); status polls kept as non-error fallback; repeated chip addresses share hover; no underline-offset (Electron 3px).

## Project handoff (eye-checked vs Electron settings refs; real window never opened in tests)
- Host media proxied by an in-page preload (src/poster/data/href/`<a download>`), not CSS `url()`/`srcset` — needs mygo http(s) interception.
- Hosts saved by Electron aren't imported (different encryption). Needs manual run against a real relay host.

## Packaging / updater
- k2 (PACKAGING.md): Separate arm64/x64 mac builds — matches origin (electron-builder.yml ships dmg+zip per arch, no universal); both arches share native-mac.yml, x64 cross built with `-fetch-node` + Mach-O/ELF/PE arch check (built and verified on mac1, not run: no Rosetta). Blockmap delta updates — done (c3), now for dmg/installer/AppImage too. Windows NSIS-installer update path — done (nupdate k2 kinds: installer /S /D=<dir> after quit, same-signer check; win e2e on windows-pc). AppImage self-update — done (in place or renamed by version; wsl e2e). Server `/api/update` — native-backed via server-patches/k2-update-host.patch + internal/app/k2_update_host.go (origin's bodies; e2e on mac1). Vendor tools — fetched at origin's versions with pinned SHA-256 (`-vendor fetch`, default), tui/computer-use-mcp built when missing. Upload — `almapack -verify` / `-publish -upload-cmd` (origin's publish order + served-bytes check), exercised against a local host only.
- Open (needs real credentials / hardware): Developer ID signing + notarization, Authenticode signing (and the updater's same-signer check on a signed app), a real upload to updates.alma.now, running an x64 mac build; not ported: mac helper apps (CalTool, HapticTool, SimTool, macos-window), deb/rpm self-update; NSIS installer and Electron's both claim `alma://` and Alma.lnk.

## Speech input (Whisper)
- Real mic capture + real whisper.node helper never run end-to-end (tests use a synthetic sine + fake whisper); alma-server does not bundle `@fugood/whisper.node` — packaging must ship it (override: ALMA_WHISPER_NODE / ALMA_WHISPER_MODULE). Hardened build needs `com.apple.security.device.audio-input`.
- Native capture is raw (no AGC / noise suppression / echo cancel like getUserMedia) — wave heights and accuracy may differ.
- Windows/Linux denied state shows friendly `speech.microphoneDenied` (Electron: raw "Permission denied").
- Processing spinner arc slightly lighter than ref.
- Composer top fixed (was 1 DIP); idle bottom matches. The ≈2.5 DIP note was not reproducible outside speech states — re-check while recording.

## Artifacts panel
- s1: refs rebuilt by wt/s1-out/art/art-tools-ref.mjs (artSeedRepo ported to node, same injected tool parts, '@' arms Mentions, the Read tool token enters the draft by a synthetic application/x-alma-reference drop), shots in s1-out/art/ref, native in s1-out/a3. Whole-window light/dark: a10-tools 0.31/0.37%, t1-tools 1.32/0.94%, t2-browser 1.13/0.79%, t4-mentions-page 0.82/0.55%, t6-mentions-tab 1.99/1.77%, t7 hover 1.99/1.78%. Fixed: tab buttons paint 22 DIP (Chromium snaps the 22.75 box at y 7.625 to device rows 16..60; s1_art_tab.go), now row-exact. Open: (1) text rows whose box y ends in .5/.6 DIP (Tool Runs title, card names, the JSON line) sit 1 device px higher natively, rows at .0/.1/.75 match — Chromium's baseline snapping at 2x differs from mygo cssBox (rounds ascent/descent and floors half-leading in DIPs); needs a mygo text-layout change, measured per row in this pass. (2) The chat column's user bubble ends 52 DIP further right in Electron with the dock open (Run the tools at x 728 vs 676) — message column max-width/centring with the dock. (3) Native light t1 misses the diff tab's '1' badge (dark has it): the native test shoots before the diff count lands. (4) Composer status: Electron '0%' context ring vs native 'BR ready'. t2 (refs re-shot by t2-out/art/art-tools-ref.mjs with dock pin/close hover shots t1b/t1c; native t2-out/art2): (2) fixed — Chat.tsx drops the messages container's paddingRight 51px → 0 while the dock is open and the timeline (>5 messages) is not shown, 300ms ease-out (t2_listpad.go); the bubble now ends at Electron's x. (3) fixed — the test waits for the file-writes count. (4) fixed — the ring is GET /context-usage arriving async (test waits for it), and 'BR ready' is the br-sample plugin e2e-each.sh installs in every sandbox (the refs have none); the test clears the plugin status bar. Dock pin/close ghost buttons paint 22 DIP high like the tabs (s1ArtTabH): hover background rows now 16..59 as Electron (were 15..60); remaining hover diff is icon raster. Whole-window light/dark vs the new refs: a10 0.29/0.36%, t1 0.89/0.82%, t1b pin hover 0.97/0.87%, t1c close hover 0.96/0.86%, t2 0.70/0.73%, t4 0.38/0.49%, t6 1.61/1.71%, t7 1.61/1.72% (before t2 vs the s1 refs: t1 1.32/0.94%, t2 1.13/0.79%, t4 0.82/0.55%, t6 1.99/1.77%). Open: Text baselines (t1 pass, mygo ui/text_snap.go): Chromium on macOS lays out in CSS px, rounds each text box top to a whole CSS px (LayoutUnit::Round, halves up) in its scroll content / pre-transform space and adds the integer ascent; mygo now does the same (Painter.snapY tracks scroll offsets, group/effect layers, textarea scroll; Element.SnapLifted for translate(-50%)-centred AlertDialogs; scroll max = round(contentH)-round(h) like Chromium's integer scrollHeight). Row profiles vs refs: t1-tools 12 rows -1 → 0, 2 +1 → 0; plugin confirm dialog all rows 0. Left: rows still off by 2–3 px are layout drift, not rounding (settings Skills list ≈1.6 DIP short at the top, 0.35 DIP at the end: dark s-skills-end 3.83 → 4.25%); flex-centred AlertDialog copies (settings_ui_labels.go, settings_data_dialog.go) don't pass SnapLifted; mygo editor-package scrolling (code editor) not in snapY; Chromium also snaps box rects to whole CSS px (only tab buttons ported). Non-darwin keeps device-px rounding (Chromium zoom-for-DSF) — unmeasured. u1 (closed all four; shots u1-out/before vs u1-out/after, cmp u1-out/cmp.txt; probes u1-out/probe): CSS-px snapping is NOT a macOS trait but an artefact of Playwright's emulated deviceScaleFactor, which every reference uses (scripts/reference.mjs). Measured with a fixture (u1-out/probe/fixture.html) in Chromium 151 on mac (mac1), Windows (win-run) and Linux (wsl-run), emulated vs --force-device-scale-factor=2 (viewport null), and in Electron 38 forced 2x on mac: emulated — box at y 7.625 h 22.75 paints rows 16..60, borders 0.5/1.5/2.5px paint 1/1/2 CSS px, scrollTop 3.5 reads 4, text ink offset follows the CSS-px rounding; real DSF (all three OSes and Electron identically) — rows 15..61, borders 1.5/2.5 stay device-exact (3/5 device px), scrollTop 3.5, text ink offset device-rounded (9/9.5). So real Electron on a Retina screen snaps to device px, which is mygo's default; text_snap's mode is now a package switch (ui.SetCSSPixelSnap, default off on every OS; was const darwin) turned on by internal/app/u1_css_snap_e2e_test.go (e2e tag) only. With it on, mygo paint pixel-snaps box decorations in CSS px in the same snap space as text (Painter.snapY plus new snapX: scroll offsets incl. horizontal, group/effect layers, SnapLifted): backgrounds, borders (widths CSS-floored, min 1), outer/inset shadow boxes, backdrop blur, the element's own clip, SVG icon/image boxes (boxSnap/boxBorders in ui/text_snap.go); public Fill/Stroke, caret, effect layer rects untouched. s1ArtTabH removed (tab/ghost buttons back to 22.75: the general snap gives rows 16..60). The shadcn AlertDialog copies (settings_ui_labels.go uiSDeleteDialog, settings_data_dialog.go dataSAlert) pass SnapLifted(h/2); the Dialog copies (dialog.tsx is flex-centred, no translate) correctly don't. mygo editor: new Painter.Scrolled(dx, dy, fn) wraps its lines/blocks (x+y) and gutter (y). Result vs refs, 67 shots: 56 better, 7 same, 4 worse by ≤0.03 pt (1-home: Alma/H tab images land 1 device px lower — their box is at a .5 snap-space edge that Chromium rounds down, layout drift; 2-streaming: random chat id text in the header; dark-pl-input/pick: blurred backdrop content). Mean 1.26% → 1.14%; s-appshots dark 2.54 → 1.66, s-skills dark 4.97 → 4.12, art t1 light 0.72 → 0.49, idle-light 0.73 → 0.45. Left: re-shoot the references with a real scale factor (chromium --force-device-scale-factor=2, viewport null, or Electron itself) so they show what users see and the e2e switch can go; then device-px snapping (the default) is the target and text_snap/boxSnap become dead code.
- s1: refs rebuilt by wt/s1-out/art/art-tools-ref.mjs (artSeedRepo ported to node, same injected tool parts, '@' arms Mentions, the Read tool token enters the draft by a synthetic application/x-alma-reference drop), shots in s1-out/art/ref, native in s1-out/a3. Whole-window light/dark: a10-tools 0.31/0.37%, t1-tools 1.32/0.94%, t2-browser 1.13/0.79%, t4-mentions-page 0.82/0.55%, t6-mentions-tab 1.99/1.77%, t7 hover 1.99/1.78%. Fixed: tab buttons paint 22 DIP (Chromium snaps the 22.75 box at y 7.625 to device rows 16..60; s1_art_tab.go), now row-exact. Open: (1) text rows whose box y ends in .5/.6 DIP (Tool Runs title, card names, the JSON line) sit 1 device px higher natively, rows at .0/.1/.75 match — Chromium's baseline snapping at 2x differs from mygo cssBox (rounds ascent/descent and floors half-leading in DIPs); needs a mygo text-layout change, measured per row in this pass. (2) The chat column's user bubble ends 52 DIP further right in Electron with the dock open (Run the tools at x 728 vs 676) — message column max-width/centring with the dock. (3) Native light t1 misses the diff tab's '1' badge (dark has it): the native test shoots before the diff count lands. (4) Composer status: Electron '0%' context ring vs native 'BR ready'. t2 (refs re-shot by t2-out/art/art-tools-ref.mjs with dock pin/close hover shots t1b/t1c; native t2-out/art2): (2) fixed — Chat.tsx drops the messages container's paddingRight 51px → 0 while the dock is open and the timeline (>5 messages) is not shown, 300ms ease-out (t2_listpad.go); the bubble now ends at Electron's x. (3) fixed — the test waits for the file-writes count. (4) fixed — the ring is GET /context-usage arriving async (test waits for it), and 'BR ready' is the br-sample plugin e2e-each.sh installs in every sandbox (the refs have none); the test clears the plugin status bar. Dock pin/close ghost buttons paint 22 DIP high like the tabs (s1ArtTabH): hover background rows now 16..59 as Electron (were 15..60); remaining hover diff is icon raster. Whole-window light/dark vs the new refs: a10 0.29/0.36%, t1 0.89/0.82%, t1b pin hover 0.97/0.87%, t1c close hover 0.96/0.86%, t2 0.70/0.73%, t4 0.38/0.49%, t6 1.61/1.71%, t7 1.61/1.72% (before t2 vs the s1 refs: t1 1.32/0.94%, t2 1.13/0.79%, t4 0.82/0.55%, t6 1.99/1.77%). Open: Text baselines (t1 pass, mygo ui/text_snap.go): Chromium on macOS lays out in CSS px, rounds each text box top to a whole CSS px (LayoutUnit::Round, halves up) in its scroll content / pre-transform space and adds the integer ascent; mygo now does the same (Painter.snapY tracks scroll offsets, group/effect layers, textarea scroll; Element.SnapLifted for translate(-50%)-centred AlertDialogs; scroll max = round(contentH)-round(h) like Chromium's integer scrollHeight). Row profiles vs refs: t1-tools 12 rows -1 → 0, 2 +1 → 0; plugin confirm dialog all rows 0. Left: rows still off by 2–3 px are layout drift, not rounding (settings Skills list — fixed in u2: SkillFolders CardHeader gap-1.5 = 4.875 (was 3.25) and the end shot now settles past the overlay scrollbar's hold+fade; s-skills light 3.07 → 1.32%, dark 4.97 → 2.30%; s-skills-end light 3.00 → 1.88%, dark 4.25 → 2.71%, rest window corners + AA); flex-centred AlertDialog copies: settings_ui_labels.go delete-label dialog now SnapLifted(h/2) (u2: title/description/button rows −1 device px → 0, panel diff 3.71 → 2.19%); settings_data_dialog.go is origin's flex-centred Dialog, correct without it; mygo editor-package scrolling (code editor) not in snapY; Chromium also snaps box rects to whole CSS px (only tab buttons ported). Non-darwin keeps device-px rounding (Chromium zoom-for-DSF) — unmeasured.
- pptx: no annotation workbench / design mode / layers (need /api/presentations/model + pendingElementPickAtom); headless render 500s in both (process.resourcesPath undefined).
- PDF: current page persisted in ui-prefs.json under origin's `alma:pdf-page:<path>` (fx_pdf.go). xlsx: only the first 2000 rows wrap. zip view capped at 64MB; zip file view has one tinted block (Electron insets a second), dark tint barely visible.
- SVG source is highlighted natively (Electron leaves xml plain). Video fullscreen relies on the web view; preview web views stay alive until the path changes.
- Sent-quote card in the user bubble (msg_quote.go): eyeballed from UserMessageQuote's classes, not diffed.

## Settings window
- Dark Settings refs + re-shoots done (dn pass, TestE2EDnSettings; Agents dark 3.25%). Remaining: Agents runtime-flow second line ≈1px (35 vs 33 device px line pitch, cause unknown); Electron People refs light-seeded only (dark s-19 diff meaningless).
- Support dialog (About → Start a support session): 4.98% vs Electron ref (rest is the ref's 'Permissions granted' toast); was 80% because TestE2ESettingsG6's settle ran on wall time, shooting mid-fade — settle now advances both clocks; backdrop ramps via dnFrostFade. Dark unshot.
- Workspace popovers 0.3–2.0% (dr pass; g2Dialog backdrop now blurs). Agents runtime-flow pitch: Chromium paint artifact on a clipped element (native box/baselines match) — closed.
- Feature parity (A2, 2026-11-03, wt/a2-out/audit.md): 1286 behaviours audited, the rest fixed. Still missing:
  - haptics preview/engine (no mygo API);
  - (e2, 2026-11-04) closed: Copilot/Claude sign-in (br_oa_providers.go on the oauth-signin.patch routes); mobileRelay/settings device-name Enter during IME composition no longer submits (e2_ime.go, TestE2ImeEnter);
  - Linux tiling close→hide and quick-chat click-through are a3's.
  - (b, 2026-11-03) closed: retro square corners (ui.Theme.SquareCorners), Crystal number inputs step from min=1; one shared TTS player (Read aloud / voice Test / spoken notifications stop each other); theme_preview sent to and applied from other /ws/settings clients; per-tab settings ErrorBoundary (settingsTabBoundary, TestE2ESettingsTabBoundary); external reference inserts (message menu Reference, snippet "Add as reference", project tokens) land as "@label " at the focused composer caret, else at the end, without eating an @query, then focus it (cmpRefInsertExternal, TestCmpRefInsertExternal); the Permissions drag overlay was already live (gwmPermAfterRequest), stale line dropped; App icon written onto the .app bundle (NSWorkspace setIcon via JXA, stamp re-apply after updates, lsregister) and into an AppImage's user .desktop entries (X-Alma-Original-Icon restore) — app_icon_sync*.go, TestAppIconDesktopRewrite, JXA checked on mac1.

## Gallery / Lightbox / annotate (Gallery 0.04–0.36%, Lightbox 1.8–2.0% — at 1:1; annotate eye-checked)
- gw windows: frameless 26px corners on macOS (wx_gallery.go); glass layer not added (hidden under the opaque page in Electron). Drag/resize verified on mac1 with real windows; Windows unverified (win-run has no desktop).
- Annotate (round-joined centred strokes, content-sized chip, badge digit done): never diffed against Electron shots (needs a ref script); flattened PNG export (gwStrokePoly) not re-checked for round joins.
- Sign-in windows: cookies pushed to the server tool jar (tool-cookies patch, applied).

## Window capture (eye-checked)
- Wheel zoom speed on notched mice untested; toast-over-backdrop fix not re-shot against the old code.
- Redaction candidates: text + image boxes; code blocks/quotes/table cells still per text box (needs block roles in mygo). Fallback-grab corners drawn by compose; native grab shows real traffic lights.

## Live Coding (diffed vs Electron refs, scratchpad lz/ref-lc)
- Editor (gp pass: dotted focus, fill under text, bracket fill, fold markers, snippet fields, completion offset done; fb1: inline `{…}` folds and snippet-field tint/dotted marker done, vs fb1-out/lz/ref): token colors are the lexer's, not lang-javascript's tree (`f`/`params` in a definition are #e45649 in CodeMirror).
- Idle visualizer draws bars where Electron's strip is blank.

## Minesweeper / Win98 / window controls (eye-checked)
- Drag-trail ordering is a no-op on Wayland (no restack).
- Permission card drag preview (64px icon) not shot during a real drag.

## Browser panel (diffed, dr pass: default 0.7%, focus pill 1.0–1.3% light)
- Focus pill/handle now 13px-rem sized (pill text y matches); handle draws over the pill (Electron z-[-1] behind it — needs a mygo paint-order option); TestE2EBpBrowser dark pass keeps light tabs (reset per scheme to diff dark).
- Custom blurred page menu + quick-ask strip done; editable fields keep the native guest menu (deliberate).
- URL truncates less than Electron at default dock width (native keeps 130px min input vs Electron ≈60px — deliberate). Agent tab may inherit previous env. Plus-hover Electron ref not captured.
- Focus mode: shadow-lg both layers done; no inspect shots.
- Inspect: hover highlight done without CDP; picked rows' padding slightly off; no CSS provenance, card/region shots (needs CDP).
- PiP: hud vibrancy on mac (no real-window shot vs Electron), size persisted, aspect reshape + completion effect done (TestE2EBzBrowser z8/z8b).
- Cookie import macOS only.

## Generative UI
- Widget page/bridge and loading shimmer unverified headless; dark widget frame white canvas (deliberate).
- Pie tooltip native; pulse/fade easing curves.

## Projects / references / Crystal / permissions (dr pass: card 1.2/1.0%, time clues 0.4%, scratch 0.4%, permissions light 1.0%; dark ref blank in Electron web; Crystal dock/snippet/bundle/consult unshot)
- Emoji picker: recents persisted (epr_suggested), arrow-grid nav done; category nav done (fx_emoji_nav.go: Down from an empty search → category row, Left/Right/Up/Down/Enter, Up from the grid's first row → nav; TestE2EFxEmojiNav); Space on a focused category button not handled; tooltip delay fixed 600ms. App-icon picker only checked with mocked apps.
- Run-config selects are shadcn-style popovers (Chromium shows an OS popup for <select>); type-ahead/arrows/Home/End done (dn_select.go).
- Resume picker header icon tile 22.75 — verify.
- Consult: ghost Consult button hidden while pane open (verify); replies use mygo markdown (no streaming fade).
- Dates: all formats follow app language incl. zh-TW (cz_dates.go). An empty general.language detects from the OS languages like i18next (keeps zh-TW); "auto" is not special in origin either (shows en). formatResetTime/memTimeLabel use the system locale (fx_locale.go); message footer time has the full-date tooltip. The other system-locale sites now use it too (fx_sysdates.go, V8 skeletons checked against node on mac1 in TestFxSysDates for en-US/en-GB/ja/zh-CN/zh-TW): team messages/search/invite expiry, crew, execution history, RTK savings, memory cards, About last-checked, MCP OAuth expiry, Feishu/Weixin, Tool Runs, task tool, gallery lightbox. No native counterpart: thread-search "Updated", web-preview console time, Advanced build time. Before settings load native shows en (Electron: i18next's detected language). Time-clue calendar bg is bg-popover in both (verified from CSS; no Electron shot of it open).
- Crystal dock matches in Project mode (TestE2EDnDock, 0.71%); Crystal dialog header fixed from CSS (no Electron ref). Snippet name limit enforced by truncation.

## Quick Chat (diffed: empty/typed ≈1.5%, done 1.7/2.3% vs a complete ref)
- Done: Electron drops follow mode mid-stream (≈4px short, ↓ floater shows); native stays pinned — deliberate.
- Window is bg/80 on a transparent window (Electron sets no material here either — matches).
- Hummingbird front-app chip + accessibility modal done (hb_*.go; origin's Swift probe compiled to ~/.alma/cache/focused-window-probe-native, AppleScript browser URL, tree parsers, icons; TestE2EHbChip). Left: no long-lived probe daemon (one spawn per capture); Allow button has no spring; modal decision with no capture uses Alma's own AX trust; chip icon 64px vs getFileIcon('normal'); real-session capture unverified (ssh session has no frontmost app).

## Share Conversation (r1: real Electron ref, r1-out/share/share-ref.mjs: share.html built on mac1 + ipcRenderer/apiServer shim; 2.6–2.7% all/stamp, 2.2–2.4% none)
- A tall preview image is pinned to the top as react-zoom-pan-pinch's flex-wrap does (r1_share.go). Card radius, shadow and 0.5 scale match. Export messages have no gap, the user bubble is 39 tall, and a trailing code block keeps 0.75rem under it.
- s1: footer buttons use Electron's density geometry (px 11.7, 8.45 with an icon, sm 9.75; radius 12.125; icon mr-2 on top of gap; s1_share_btn.go): Cancel 63.29 vs 63.2, Copy 144.56 vs 144.4, Save 112.92 vs 112.8. Button-strip diff light all/stamp/none 13.2/13.7/10.0% → 7.6/9.2/4.4%, dark 14.7/14.7/10.6% → 7.9/7.9/4.6% (rest: AA, ~1 device px). Whole-window dark all/stamp rose 2.66 → 3.75% only because the share test fixture now has a '- alpha - beta' list the r1 ref lacks — re-shoot the ref. Zoom buttons still radiusMd (Electron 12.125).
- t2: ref re-shot with the alpha/beta fixture and no debug logging (t2-out/share/share-ref.mjs → t2-out/share/ref). Fixed: zoom buttons radius 12.125 (t2ShareZoomRadius); header title at x 65 on macOS (px-4 + pl-16, was 52) with text-lg's 1.5556 line height (22.75 tall, which moves everything below 0.8 DIP down to Electron's rows); option checkboxes use Label's gap-2 (6.5, t2ShareCheckbox; sCheckbox's gap-3 stays for settings). Whole-window light all/stamp/none 2.55/2.52/2.27% → 0.96/0.97/0.80%, dark 2.58/2.41/2.11% → 0.91/0.92/0.78%. Every measured box (title, selector, rows, options, preview header, zoom, footer) is within 0.2 DIP; rest is text raster and ~1 device px edge snapping.
- Exported image parts only from `data:` URLs; user bubble/markdown native styles, not ai-elements MessageContent.
- Preview drag has no inertia; overshoot is a hard clamp; wheel deltas unchecked on real hardware.

## Prompt Apps
- Result-image menu is the custom blurred menu (bz_pa_menu.go); the date popup's month-year button opens Chromium's month chooser (years ±100 around the shown one, the shown year expanded to a 4×3 month grid; fx_padate_menu.go, TestE2EFxPaRunner); not diffed against Chromium.
- History inputs listed in the template's placeholder order, the rest sorted after (m2_pa_order.go, TestM2PaFormatInputsOrder), as the runner shows them.
- Runner (dq pass 2): form 0.5–1.5%; image form 0.97/0.92% (per-field-type label gap, 13px inputs); empty select now muted placeholder; date field 13px, fixed 103.5 width, icon after fields — ≈2.4% light left (focus ring + calendar glyph); textarea has a vertical resize grip (fx_patextarea.go; Chromium's is both ways, but w-full pins the width); date popup still unreferenced.
- Old note: no Electron runner ref (Electron's glass sits under an opaque page — no vibrancy needed).

## Notifications panel (diffed, dq pass: 1.7–2.0%)
- Ellipsis breaks per char (Chrome per word); enter animation phase unverified (ref fully in at 60ms — re-measure with matched frame times); backdrop-blur-[28px] unchecked on a real desktop.
- macOS stacks up to 5 (MAX_VISIBLE, gap 12, re-pack animation; c2). Windows shows one card at a time with a queue and Linux hands notifications to the system daemon, as origin does (its addon is macOS-only; Windows/ALMA_NATIVE_NOTIFICATIONS=0 use the one-card fallback panel). Matched, not a gap (qw_nt_platform.go).
- No backdrop blur; click-through via pointer polling; mail notifications per ingest batch (inbox_mail_batch), model-written reply overview and channel-mapped skip done via server-patches/notify-events.patch (qw_nt_batch.go; TestE2EQwNtOverview/Events); a stock server falls back to the 1.5s per-item window.

## Plugin dialogs / status bar
- r3 pass (refs re-shot by r3-out/pl/pl-ref.mjs: input focus()+select() forced, ArrowDown ×2 as the native test): input ≈7% → 1.69/1.65%, password 1.78/1.71%, pick light 2.0% → 1.50%, dark 42.7% → 1.45%, confirm 1.1–1.2%. Focus ring and selection fill match; mygo no longer draws a caret over a selected range (dialog region 0.20 → 0.19%). Rest: background thread (ref seeds none). s1: selected text is white-on-tint and the fill is the font's content area, as Electron (Theme.SelectionText, inputSelection); input field region light/dark 2.57/2.57% → 1.11/1.37%. Whole-window input 1.69/1.65% → 1.73/1.69%, password 1.78/1.71% → 1.84/1.76%, pick 1.50/1.45% → 1.56/1.51%: the +0.05 is outside the field and shows on pick too, which has no selection (window background drift, not this change). Running TestE2EQwNtPlugin after TestE2EMx leaves Mx's threads in the sidebar (1.9% whole-window) — run it alone to diff.
- Fed by /ws/plugins (plugins-channel patch, applied); TestE2EBrPlChannel uses testdata/plugins/br-sample. Main window only.
- f2: host v2 (plugins-channel.patch regenerated): canSelectMany modal (f2_pl.go f2PlPickManyModal: the list holds the focus so Space toggles and Enter answers; Cancel is no longer the autofocused button), progress toasts, status bar cleared on socket close / Connect. TestE2EF2PlHost, TestE2EF2PlStatusBarClears (testdata/plugins/f2-sample).

## Density
- Density audit done (dn pass). All dialogs fade the backdrop blur in with dnFrostFade and fade the panel rather than the root (2026-11-02), except palette (see Main window chrome).

## Bridges (server-patches — all on origin/main since 4a86e25f, 2026-11-08)
- IAB (f3, br_iab_*.go; TestE2EBrIabNative, TestE2EBrIabHost): auto-PiP (maybeAutoShowPip: inactive window, chat.browserAutoPip, 10-min dismiss lapse, manual open clears, panel visible retires the mirror); page JS dialogs through the engine (mygo SetScriptDialogHandler: watch/get/accept/dismiss/stop/auto as Electron's dialog session); viewport (WebView2: Electron's Emulation commands; WebKit: laid-out override + page zoom + UA); cdp (WebView2: passthrough; WebKit: Runtime.evaluate, Page.navigate/reload/captureScreenshot/getLayoutMetrics/printToPDF/handleJavaScriptDialog, Emulation device-metrics/UA, cookies, *.enable/*.disable — anything else 500s); upload (WebView2: DOM.setFileInputFiles; WebKit: DataTransfer of File objects + input/change); mhtml (WebView2: Page.captureSnapshot; WebKit: own multipart/related writer, page + one level of subresources); fullPage (WebView2: clip capture; WebKit: scroll-and-stitch, fixed/sticky hidden after the first viewport); screenshots wait for paint and retry a blank capture. Left: computer-use input synthetic; WebKit viewport has no touch emulation or deviceScaleFactor; fullPage stitching vertical only; WebKit CDP is a subset; dialog stop also dismisses a pending dialog; real-WebKit run of the new ops only by fake in e2e.
- Phone live browser (k3, server-patches/iab-live-host.patch + k3_iablive.go; TestE2EK3IabLive): while the native host is on /ws/iab-host the server relays each phone's /ws/iab/<threadId> to it (iab-live-host.ts; no host when the phone connects = Electron's iab-live.ts as before). The native end speaks iab-live.ts message for message: status/tabs on attach, page with pendingUrl, tabs strip {id,url,title,loading,pinned,agent}, viewport (CSS innerWidth/innerHeight), JPEG frames q55 within 1024x768 at 66ms pacing and only when the capture changed, input tap/double_tap/scroll/text/key through the CUA synthesizer, back/forward/reload, navigate (resolveTypedAddress, claims the active tab; no strip = the agent's navigate), tab view/close/new(+url), error{message}, page input dropped while nothing is attached. Left: (1) no WebRTC/HD video — the server answers rtc_start with rtc{state:'unavailable'} so the phone stays on JPEG stills (port origin's iab-rtc bridge with pion on the native side to fix); (2) frames are whole-page PNG captures (CapturePage) re-encoded as JPEG, not a compositor screencast: CPU cost per frame on a big Retina page unmeasured, a still page backs off to ~330ms; (3) a watched tab not on screen is mounted offscreen at 1024x768 (parked-page geometry) — Electron's sidebar <webview> keeps the panel's own size, so the phone's viewport differs from the Mac's while the dock is closed; (4) only verified with scripted pages (brIabFake) in the Tester — the real-WebKit capture of the offscreen mount and real phone (iOS BrowserLiveModel over the relay) never run; (5) a thread with no workspace shows nothing bound, same as origin; (6) Electron's per-tab viewer bindings (acquireViewer) are not needed natively — any tab's view is captured directly.
- Cookies: native sessions ignore proxy; import stops at the first failed set like Electron (fx_cookies.go).
- Plugins (f2, closed): runtime commands in the slash pickers; every notification type has sonner's icon (light/dark sonner colours, no richColors, as the Toaster); showQuickPick canSelectMany answers an array (checkbox rows + OK; Electron's modal ignores the flag — the native one follows the API docs); withProgress shows a sonner loading toast following report() with a Cancel for cancellable tasks (Electron only logs it; plugins-channel.patch v2 adds plugin_progress_show/end frames and POST /api/plugins/progress/cancel); status bar items and progress toasts clear when the /ws/plugins socket closes and return with the next hello (TestE2EF2PlStatusBarClears via a killable proxy). Open: no Electron reference for the progress toast / multi-select modal (Electron has neither UI).
- OAuth: no Copilot avatar; badge/button heights + tints approximate, no Electron side-by-side; Authorize row needs scroll in 740px window.

## Cross-cutting
- Group opacity (mygo ui/group.go, gl pass) is a pooled render-to-texture layer at any size and mid-animation. Still op-by-op: elements with their own backdrop blur, subtrees holding a web view (scan capped at 256 nodes), transformed elements >8192px. Layer text is grayscale-AA (may sharpen at fade end on Windows). Reported: markdown code/table blocks re-fade when scrolled back into view — Reveal marks look correct (finished views show at once); not yet reproduced. Disabled-button parity checked light only for Settings (no dark provider refs). Projects card Close button radius smaller than Electron's rounded-xl. Unused `resFocus` (pj_projectcard.go).
- Backdrop blur: mygo `Element.BackdropBlur(sigma)` (via glass.Blur) applied at 17 Electron blur sites. Still unblurred: shadcn popover/dropdown/hover-card (Electron has none either — verify), game-menu permission card; Notifications panel has Popover material cut to the card (SetVibrancyRegion) — follows enter scale unlike addon.mm, rim alpha not compared to a real Electron toast (no screen capture over ssh). Floating PluginStatusBar is never mounted in Electron (nothing to port).
- Dark-mode pass: 465 dark e2e shots ranked by bright-pixel share; the top ones (lightbox, gallery, permission card) are image content / window corners — no bugs found. Real windows still unchecked.
- Areas built with the relaxed bar (eye-checked only, need a diff pass): secondary windows (Quick Chat, Support, sign-in, Prompt Apps date popup, Window capture, Live Coding, Minesweeper/Win98, debug & sign-in windows), Browser panel + PiP, Generative UI, Projects dialogs, References/Snippets/Time clues, Crystal, cinematic onboarding — entries to be added as each lands.

## Performance
- 120Hz: CPU side measured on mac1 (TestFrameBudget, MYGO_PERF=1; 120-message thread): stream p95 5.5 ms / p99 8.6 ms, scroll p95 1.6 ms / p99 3.3 ms. Real window on mac1 (cmd/framebench, MYGO_FRAME_STATS=all, 2026-11-02, Metal, incl. present): stream p50 3.1 / p95 5.5 / p99 6.3 / max 9.1 ms (2 of 144 frames >8.3: a 5.4 ms layout and a 6.5 ms build spike as code blocks close); scroll p50 2.7 / p95 4.2 / max 4.8 ms (0 over). First two frames 25.6/21.6 ms (pipeline compile + first layout). mac1's display is 60 Hz, so true 120 Hz vsync pacing is still unverified on a ProMotion screen — run framebench on a MacBook Pro.

## Appshots (as_*.go, internal/asdaemon)

- No real capture verified yet: needs `computer-use/build.sh` on mac1 plus Accessibility + Screen Recording granted (e2e uses a fake daemon).
- Fly-to-composer animation not frame-checked against Electron with a real window.
- After a refused hotkey change the select keeps the previous armed hotkey; not compared with Electron's `setHotkey` failure path.
- Settings hotkey select opened with the spinner not pixel-checked.
- Target "new thread" from inside a thread (navigate-home path) and capture without a cached frontmost window are not covered by e2e.
- Release: the nested `Alma Computer Use.app` must be codesigned in the signing step. Electron and native both arming the same daemon means the last one to arm owns the hotkey.

## origin/main catch-up, non-herdr (N1, 2026-11-03)
- Shimmer/spinner/orb on the shared 25fps clock (p3_animclock.go); orb dropped its AnimationFrameRate hint.
- Team default-model list re-fetched on /ws/providers changes (fx_team.go); a failed re-fetch shows empty (SWR keeps old data); the Agents page model list re-fetches the same way once it has been loaded (fx_agentsmodels.go, TestE2EFxAgentsModels).
- Appshots "both keys held" hotkeys selectable; Swift helper doesn't detect both-held yet.
- Dropped relative-path files (WinRAR) error instead of reading the bytes (needs file bytes from mygo drop event).
- Notification card (separate window) eye-checked only; status cell width measured from "Open chat" text, not a grid cell.
- Settings → Projects / remote hosts cards restyle: no Electron shot yet (tab is "Projects").

## herdr terminal / screen / simulator (H3, 2026-11-03)
- Diffs vs origin refs: terminal screen 0.53% / 0.65% (italic glyphs, window corner); remote screen and simulator dock ~2.2% (JPEG and text antialiasing).
- WebRTC video (F1): origin's signalling over the screen/simulator socket (rtc_start → rtc_offer → trickled rtc_ice + rtc_answer, rtc{state}, 5s watchdog, 3 attempts with a 6s·n backoff, rtc_stop and a fresh still on loss) via pion/webrtc v4 (herdr/rtc_link.go, rtc_peer.go); input rides the 'input' data channel while it is open. Only H.264 is negotiated (as origin's host offers). Decoding is cgo-free on all three: VideoToolbox through purego on macOS (rtc_vt_darwin.go), the Media Foundation H.264 decoder MFT through syscall/COM vtables on Windows (rtc_mf_windows.go, low-latency mode, NV12 out), and the system libavcodec.so.58–62 through purego on Linux (rtc_av_linux.go). Where the decoder does not load (Linux without ffmpeg, Windows N without the Media Feature Pack), RTCVideoSupported is false and the screen keeps the JPEG stills (no rtc_start is sent). YUV is converted to RGBA on the CPU (rtc_yuv.go, BT.601). TestRTCDecoderDecodes (red/blue/resized I_PCM keyframes) and TestRTCScreenVideo pass with the real decoder on macOS (mac1), Windows 11 and Ubuntu 24.04 (libavcodec 60); Go allocations per frame are 2 (Windows), 4 (Linux), ~14 (macOS, mostly purego’s reflect callback). Frames land in a triple buffer of *image.RGBA blitted with Bitmap.Update (no per-frame allocation, checked by AllocsPerRun). The header says "Live" while video plays (TestE2EHdvRemoteVideo / TestE2EHdvSimulatorVideo, unit tests in rtc_*_test.go against a pion fake host). Not measured: real-host latency, 120Hz with a 4K stream, GPU-side YUV upload (frames are converted to RGBA on the CPU), High-profile 4:4:4/10-bit streams (Linux shows only 4:2:0 8-bit; origin hosts send baseline). Not run: Windows on arm64, Linux distros without ffmpeg installed beyond the stills fallback.
- The popped-out SimulatorWindow is not checked visually (no test opens a real window). Aspect ratio is now locked live while resizing (mygo Window.SetAspectRatio: contentAspectRatio-style windowWillResize on macOS, WM_SIZING on Windows, WM_NORMAL_HINTS min/max aspect on Linux); unchecked on a real Windows/Linux desktop.
- Terminal: word/line selection follows xterm separators (Electron's web text splits e.g. README.md).
- Terminal overlay scrollbar (Q1): origin's `* { scrollbar-width: thin; scrollbar-color }` wins over its `::-webkit-scrollbar` rules in Chromium 121+, so Electron draws Chromium's thin overlay bar, not the 8px/4px webkit one (checked in Chromium 151 on mac1, q1-out/sb). Native now matches it as measured: a 6-DIP pill 1 DIP in (9 DIP, 2 DIP in while hovered), shown on scroll, held 530ms, then a 200ms fade; hover alone does not reveal it. Still open:
  - the hover widening snaps (Chromium may animate it);
  - thumb grey is 214 vs Chromium's 209 on white;
  - non-mac (no overlay scrollbars) still shows the bar only while hovered; Chromium there would draw an always-on thin classic bar.
- Terminal: IME, clipboard and the wheel driving a full-screen Claude Code are not checked. 200×60 at 120Hz is not measured.
- Simulator picker rows match (54.7 pitch); hdtMenuRow (hardware/screen-mode menus) still 19.5 line height, unmeasured.

## Test harness
- (2026-11-04, full12 on alma-srv-k4, 197 tests) Under a full run, ChatviewDebug (SSE), F2PlStatusBarClears and MsgPending can time out; each passes alone. SzEmoji waits 30s because o3's cold /api/refs/kinds takes ~7s.
- (2026-11-04, full13 on alma-srv-o4 = origin 23312a0f, 200 tests, after merging m1/m2/m3/n2) 198 passed in the full run; F2PlStatusBarClears timed out (passes alone). HdtScreenSel asserted a cell grid that origin's TerminalText (whitespace-pre spans, no grid) never had; m2 moved the screen to natural advances, so the test now checks the ASCII mono pitch and forward-running wide rows instead of aligned bars.
- The software-raster tester spends ~700ms a frame on the prompt app editor's Tools hover card (nested backdrop blur in plugins/glass over the frosted dialog). GPU windows are unaffected. The SzPa hover-close waits were raised to 30s.

## herdr sidebar / data layer (H1, 2026-11-03)
- Remote computers (F1): `herdr.Remote` is implemented (remote_*.go: pairing, relay E2E tunnel, LAN-first, loopback proxy per host); "Add computer…" and "Manage computers" are enabled (hdm_*.go, TestE2EHdmComputers). The relay dials through the app's network.proxy setting like origin's getProxyNodeAgent (http/https/socks5, "system" = OS proxy; off = direct; herdr/remote_proxy.go + app/fx_relayproxy.go, TestRemoteHostsRelayProxy); the proxy's custom CA (caCertPath) is not applied. Not checked against a real second Mac.
- OS notifications (F1): only Linux sends herdr alerts to the system (hdnUseSystem; freedesktop actions + a per-computer group via mygo NotificationOptions.Group/Actions + OnAction). macOS and Windows show the in-app card, as origin does; the macOS UNNotificationCategory/threadIdentifier path exists in mygo but nothing in the app uses it (a3 correction).
- SPRING is now a real framer spring (hds_spring.go); item enter/exit fade+scale use ENTER/LEAVE (mygo `Motion.Animation`) while position rides the spring. Spring rest threshold 0.001 vs framer 0.5px. Row/section enter, leave and glide checked frame by frame against framer (TestE2EHdsMotion).
- The ref/native shot differences for the context menu x, the folded Needs-you hover fade and the toggle 80ms frame come from how the shots are taken, not from the app.
- `herdr.*` i18n keys match origin's locales; only the native-only `herdr.simulator.resize` uses its English fallback.

## herdr agent chat pane (H2, 2026-11-03; P1 pass)
- Every compared state is under 2.3% different (working, subagents, idle with suggestion, slash list; light and dark).
- Restart bar and prompt banner now have e2e shots (`e2e_hdc2_test.go`, refs from p1-out/hdc2-ref.mjs): full window 1.0-1.2% / 0.9-1.0% different; every line of both sits at the ref y and height (Q1: 1.4 leading on the banner, restart and suggestion texts).
- AnnotateDialog: native has no dialog; the composer's annotate opens the gw lightbox's annotate mode (its own window, dark toolbar, "Apply edit", its own hint and note placeholder). Shot `annotate-*` vs ref `annotate-*` is a different layout, not a pixel diff. (fixed, e1) AnnotateDialog ported (e1_annotate.go) from the composer thumbnail and the annotate pill; the image viewer's own Annotate button still uses the lightbox annotate mode.
- Markdown inside-list disc (Q1): now painted at Chrome's size and place (mygo `markdown/view.go` drawDisc). Native is 9 device px wide against Chrome's 10, a half-pixel antialiasing difference. TestE2E fakeReply and scripts/reference.mjs now end with `- alpha / - beta` (r3): 3-done 0.52%, disc 8×8 device px, 1 device px right/down of Chrome's. Older TestE2E / reference.mjs refs predate the list and are stale for any shot showing the reply.
- Link favicons (R2): the e2e seeds the s2 favicon cache from `testdata/hdc_favicon.png` before the tester's first frame, so the icon draws in the working shot. In the real app the network fetch is unchanged.
- Zoom cursor (R2): mygo has `CursorZoomIn`/`CursorZoomOut` (darwin zoomIn/zoomOut cursors, web/linux CSS names, windows hand); zoomable images use it.
- Layout animation (S2, `hdc_layout.go` hdcFlip, `hdc_mo.go`):
  - subagent rows, attachment tiles and queued messages glide on framer's SPRING (.35s, bounce 0). An added row, tile or message is laid out unseen for one frame, then the items it pushes glide from where they stood.
  - Presence variants are one spec, `hdcMo` (ITEM, RISE, tile, pill, card, row(i)), played by `hdcMoPlay`. A row comes in on MORPH (.46s, bounce .16) after its .05+.035·i delay. A finishing row leaves in the flow (0.18s easeOut), and the rows over it come down after it. A leaving tile or queued message pops out of the flow on LEAVE.
  - QueuedStack: the stack RISEs in, and messages are ITEMs. It stands on its foot only when the transcript overflows and follows the end; otherwise new messages add below and nothing moves.
  - The subagent card is no longer in a height Reveal. It is kept for its 0.2s exit (hdcKeepOn) like origin's AnimatePresence.
  - hdcSpring and hdcMorph are framer springs (findSpring, 11 Newton steps, as motion-dom 12.23).
  - Rows gliding past the card's edge are clipped by the card, as origin's overflow-hidden is.
- Frame-by-frame verification (S2):
  - Unit tests: `hdc_framer_test.go` (framer's spring and bezier in Go, matched to motion-dom samples within 2e-6; every pane spring and presence variant sampled at 16ms) and `hdc_flip_test.go` (flip leave/add, down and end-anchored).
  - e2e, real pane and sidebar, every 16ms frame against framer: `e2e_hdc_motion_test.go` (subagent row add/finish, tile add/remove, queued in/add/take) and `e2e_hds_motion_test.go` (sidebar row enter/leave, the rows and next workspace section gliding). Positions hold within .35 DIP, scale within .006 and opacity within .1, read from ink on the parts no other item covers.
  - Limits: mygo's Exit copies are pictures with no labels, so the sidebar's leaving row is checked for opacity only, at its standing box. Opacity frames are skipped while another item overlaps.
- Older page (R2/S2): the new groups are laid out out of sight for one frame, then go in with the scroll moved by their height. When the old first item folded into an older steps group, that group is held too. The old first group stands in for it this frame, and the scroll is corrected by the difference (oldStandH), so there is no jump in either case. Not covered by an e2e: it needs a paged fixture.
- CodeBlock (R2): coloured by the artifacts tokenizer with shiki's one-light / one-dark-pro palette; shell lines follow shiki's shellscript roles (command blue, option orange, argument green); geometry is origin's (border, p-4, text-sm, 1.5 leading, horizontal scroll). Shots `code-*` vs ref `code-*` match colour for colour; rows are within 3px. Other languages depend on the tokenizer's grammar, which can differ from TextMate's.
- JSON key order (R2): tool inputs keep the agent's key order (`herdr.ChatDecodeJSON` / `ChatJSONIndent`, JSON.stringify(_, null, 2)). An empty draft deletes its pref.

## herdr integration (2026-11-03)
- Remote-screen Back falls back to the host's last pane, then `/agents`, when there is no history.
- `ChatBackend` is a thin view over `Backend` (`ChatBackendOf`). `ChatBackend.RestartAgent` is now unused (restarts go through Store).
- The restart wrapper is cached for one pane at a time.

## Polish round P (2026-11-03)
- Input focus ring: inset (Electron --tw-ring-inset) in g3Field and, checked in u2, already in g4kit/g5kit/providers/themeconfig/composer/qw/keybindings/banners/g2 — stale. Select triggers and checkboxes keep the outer ring, as in origin.
- Crew panel rows: re-verified by r1 (seed recreated). No offset left.
- Share window: Electron ref built by r1 (see Share Conversation).
- Remote Access: r1 ref stubs window.almaRemoteHandoff (r1-out/ho). Page region 2.3–3.4%, full page 3.3% light and 5.3% dark. The rest is Electron's settings nav scrolled by Playwright's click and AA. The name-field focus now matches.
- User-bubble reminders (TestE2ER1Reminders, r1-out/rem): the note and picked-card margins collapse as in CSS (r1_reminders.go), and mygo flex-wrap gets 1/64 px slack so the 102×28 chip no longer wraps. Light 2.5/1.5% to 0.6/0.6%, dark 2.2/2.1% to 1.8/1.8%. msgUserReminders (messages_tool_text.go) lost its Gap(3.25) but is unreachable (msgUserText has no caller).
- s1: TestE2EMsgTools waits for the picked card's data: thumbnail to decode before tools-reminder-open; shot shows it in light and dark (s1-out/a2).
- Notifications ellipsis: per-word via new mygo EllipsisWords (internal/text, ui/element.go, ui/api_gen.go hand-added — add to internal/uigen before regenerating).

## Functional completeness pass f3 (2026-11-03) — still missing (g1 closed the runner date/textarea, system-locale dates, Agents refetch and relay proxy items)
- IAB: see the IAB line under Bridges (touch/DSF on WebKit, horizontal fullPage, CDP subset, synthetic computer-use input).
- Hummingbird: probe daemon, Allow spring, real-session capture check.
- server-patches/notify-events.patch (model overview, channelMapped, inbox_mail_batch) is not in origin 797048a0 or origin/main (only the internal almaNotificationOverview exists), so the patch stays required; the o3 server has it, and the native client handles all three events (qw_nt_triggers.go, qw_nt_batch.go; TestE2EQwNtOverview/Events pass on o3, k1 2026-11-04). It still has to land in electron/ upstream (a copy sits uncommitted in the real repo's working tree, someone else's WIP).

## Main window feature audit (a1, 2026-11-03) — left over
Full checklist: wt/a1-out/audit.md.
- (b, 2026-11-03) closed: New Chat tooltip keybinding chip (a1KbdTip); standalone tool block body as ToolContent (Command / Changes / Content / File Changes headings, "Pending"); queue-message aria vs tooltip; unseen-clue label; disabled ghost buttons at opacity-50 (regenerate without a model, version switcher ends, attach). chat.mcp.button and chat.modelSelectorError are dead/React-error-boundary-only in origin; usage rows and endResource were already wired; ttsDownload was not (its toasts showed only while Settings > TTS was open) until w4 (2026-11-05, w4_tts.go: TtsDownloadNotifications in the main window).
- Server-start splash ("Starting the Alma server…", "Retry", "The Alma server didn't start") is native-only; it has no origin keys.
## Feature parity a3 (2026-11-03) — outside the main and settings windows; c2/c3/c4 closed the rest (wt/c{2,3,4}-out); still missing:
- Login item: read back (c3). willQuit hooks run through POST /api/hooks/app-will-quit (server-patches/c3-will-quit.patch, applied to electron/ 2026-11-03, uncommitted). Updater delta/blockmap, proxy, onboarding, tray recreate, handoff CSS url(), permission launch spring + Mission Control, gallery selection menu, minesweeper import, herdr paste/keysOn/#171717: closed (c3).
- macOS More menu: now its own flyout window (pmw_popup.go). (m1, 2026-11-04; wt/m1-out/NOTES.md) closed: it hides at once (hideMoreMenu is moreMenuWin.hide()); only the first open fades/rises (MoreMenuWindow's `visible` never turns false again); no room above clamps y to workArea.y+4 like placeMoreMenu instead of flipping (m1_pmw.go). Left: hover in the non-key popup and the clamp are untested on real Mac hardware.
- Browser/PiP (c4): phone live browser closed by k3 (see Bridges, "Phone live browser"); haptics unfelt on hardware (Force Touch only). (k1, 2026-11-04) closed: downloads now follow origin's default will-download path — the Save dialog while the file goes to a temp path, Cancel discards, moved on both done (origin has no progress UI at all; c4's toasts kept) (k1_download.go; TestE2EK1Download); PiP Expand navigates to a deleted thread too and asks for the reveal, as focusMainWindowAndNavigateToThread does (native lands on the new chat after the 404 where origin shows a blank pane) (c4_pip.go; TestE2EK1PipExpandDeleted); the agent's fresh tab uses openUrlForAgent's userReading (dock open on Browser && user-owned active tab), and an off-screen workspace replaces the agent's old unpinned tab (openUrlForBackgroundAgent) (k1_agent.go; TestE2EK1AgentReading).
- References/Team/Quick Chat/Prompt apps/Notifications (c2): Windows/Linux show one notification card (macOS stacks 5). (e2, 2026-11-04) closed: a list-toggle disable keeps the shortcut registered for the run, as main.ts's map does (e2_pa.go); Team "Ask Alma" already follows origin (settings ? !hasOwnModel : false, i.e. chat.defaultModel — TestE2TeamAskGate); the prompt-app error state keeps the runner's h-12 drag strip (origin's error page has none of its own, but its window is frameless — kept so it can be moved); QC steer (TestE2EE2QcSteer) and Team Esc/centre (TestE2EE2TeamEscCentre) have e2e — the centre jump never moved (ui.Smooth spring stalled and the pin re-snapped during the glide; fixed in c2_team.go/e2_team.go). (k1, 2026-11-04) closed: deleting a prompt app keeps its shortcut registered for the run, as origin's promptAppShortcuts map does; pressing it opens the runner's error state (k1_pa.go; TestE2EK1PaDeleteKeepsShortcut). One difference kept on purpose: if another app takes the same accelerator, the dead registration gives way (origin's register would fail until restart).
- Artifacts dock (c1 closed resume, widen/shrink, focus clear, layout reset, streamed Write files, presentation auto-open, external paths + badge, Cmd+A, image zoom, pptx pill/layers/design mode, new-file highlight): pptx pick is sent straight to the thread (origin stages it in the composer); no thumbnail refresh spinner / 0.9 slide opacity; message-card hover doesn't highlight the element; layout-reset subscription per process; design-mode Escape beats stop-generation; rendered-pptx design mode untested (f2 server can't render pptx); no 5s PR poll; terminal colours don't follow the theme; thread mentions show no recent messages; surface "files" doesn't open the file, "browser" replaces the tab; dock session (alma:artifact-dock-sessions) and browser tabs (alma:c4-browser-sessions) are two records — fold c4Snapshot/c4RestoreTabs into the c1 record.

## origin catch-up 5fd539b2..fa36d670 (d1, 2026-11-04)
- Ported: herdr agent-notifications setting + 2-min dedupe; New Workspace "Choose…" folder picker; long images as slices; ambient motion (looping indicators pause unfocused, shared 25/10fps clock, continuous 2s shimmer, 4-pulse blocked ping). Rest n.a. (server/mobile only).
- Left: no Electron ref for the notifications card or the Choose… dialog; mygo ui/api_gen.go WindowFocused wrapper hand-written (regenerate).
- (m1, 2026-11-04; wt/m1-out/NOTES.md) closed: the shimmer is the .shimmer-text gradient band (2s linear, 45% base, shader per pixel; m1_shimmer.go); activity-avatar breathe (1.6s, 0→4px .35→.12; m1_breathe.go); thread-title thinking pulse + typewriter/caret (m1_title.go); paused loops resume from the held frame (m1_loop.go); the ping is keyed by the dot's id (m1_ping.go).

## herdr visual pass (d2, 2026-11-04; refs re-shot from fa36d670, d2-out/)
- Fixed: wheel-up from the bottom of a herdr chat (pane re-pinned every frame; now pins on content growth/follow like origin's ResizeObserver); continuous shimmer; 4-pulse blocked ping; send button/suggestion chip full opacity when disabled; disabled items double-dimmed to 25% (mygo Disabled already halves — also fixed in sidebar select-delete ×2, browser tab menu pin/close, date-reference index, PR Fix); long notice left-aligned.
- Left: (AnnotateDialog now ported, e1) the lightbox keeps its own annotate mode; no lightbox ref. m2 (2026-11-04) closed: wheel per notch = Chromium (mac 40/line already; Windows 100/3 per line, mygo windows/surface.go; Linux GDK step in linux/surface.go); pin no longer trails growth (m2_hdc_pin.go); gwThumb does not cache a failure from before connect (gw_state.go); overlay scrollbar stays hidden after a programmatic scroll (TestM2ProgrammaticScrollHidesBar); refs re-shot against 797048a0: screen-light 0.86→0.52%, screen-focused 5.41→1.19%, remote 2.23→0.89%, dock 2.06→0.91% (dark 2.28→1.47%), picker 2.63→1.10%, hdc subagents 1.79→0.97%, hdc working 1.45→0.75%, hds 1-alma dark 1.76→0.56% / light 1.36→0.43%. Left: hds toggle 80ms shots 1.05–1.4% (native styled "Switch sidebar" tooltip vs Electron's uncapturable OS title tooltip); ~1 DIP Chromium text-baseline rounding in header rows; mygo.patch not regenerated for the surface.go/terminal view.go changes.

## Secondary windows visual pass (d3, 2026-11-04; d3-out/)
- Fixed: permission overlay in 13px-rem units (light 10–15% → 1–3%); permissions step footer full width; prompt-app runner error = first line only, Copy/Open/Clear only with a result. Quick Chat, time clues, scratch, Team, notifications, runner form: at ref already (0.15–2.5%).
- Left (after m2, 2026-11-04; m2-out/NOTES.md, refs m2-out/{ntref,qcref,permref,paref,onbref,extref}): the 5-card notification stack and pptx design mode still have no Electron ref; browser dock + PiP stubbed (the web build's <webview> renders nothing and PiP is its own BrowserWindow); Artifacts image zoom not diffed (zoom step is input-driven). m2 closed: relaunch hint has a native test state + ref (2.65–3.24%, AA on the small text image); Team dark shot no longer carries light posts (tm-3 4.92→0.64%, light 1.41→0.56%, tm-2 0.88→0.45%); QC done scroll (new done-bottom ref, 1.52/2.26→0.72/0.95%; Electron's lost-follow quirk kept); runner Generate width (icon 13; r1–r4 0.28–0.73→0.16–0.61%, r2-filled 1.26→1.14%); prompt-app manager/hover at ref (0.13–0.16%), history 0.80/0.60→0.16/0.15% (placeholder-ordered inputs, Twemoji header), editor e1/e2/e3 0.66/0.49, 0.87/0.74, 2.13/2.38→0.63/0.45, 0.63/0.45, 0.73/0.60% (CSS-px textarea mins, radius-md selects); notification settled/hover 2.5/2.7→0.92–1.09/1.08–1.24%, progress bar verified (0.27–0.31%); "Making" header weight verified 500; onboarding replay (new ref, media blocked): check buttons min-w 200 and Start Now min-h 64 were rem-scaled, Space after the choice pressed the mute toggle instead of advancing (overlay now takes focus), shadow copies painted over the serif title (mygo paints Absolute last) — 1-check 0.47→0.20% (serif AA), title 0.19→0.03%, sub 0.27→0.06%, button 0.29→0.07%, done 0.10/0.20% (harness seeds a thread); Artifacts external badge (new ref via selectFile(abs)) 0.25%, pill line-height 15→14.

## Motion parity (d4, 2026-11-04; wt/d4-out/MOTION.md + ref/ref2 recordings)
- Fixed: the sent user bubble floats in, plus a sheen; delete plays the smoke exit (tombstone at click); the new-chat hero and thread switch fade in; the chat-view tooltip delay is now 0; the kbd tooltip plays its enter; the shimmer is a 2s sweep, paused behind another app via d1Active; animate-pulse curve; settings selects and focus rings, the About progress bar, caret blink, toast scale and close hover, sidebar icon/✕/select timings.
- Left:
  - streaming markdown blocks don't rise 4px (needs per-block hooks in mygo markdown);
  - composer buttons use mygo .Tooltip() (600ms delay, no motion, inverse colours; send has an extra tooltip);
  - TooltipBase has no exit animation;
  - 6 popovers snap: sz_pa_date, bz_menu, chatview_team_links/images, chatview_christmas, sz_pa_manager;
  - toasts can't be swiped away;
  - the caret glide steps when typing slowly;
  - the context menu doesn't flip at the right edge;
  - the drag overlay lacks its 1px backdrop blur;
  - the title metadata dip is missing (160ms, .68, 0.8px blur);
  - braille spinner frames;
  - (fixed after d4) borders animated twice at settings_ui, settings_agents ×2, settings_general;
  - tool-result settle-in and streaming cursor motion not compared.
- (m1, 2026-11-04; wt/m1-out/NOTES.md) closed the rest: streaming blocks rise 4px / lists fade with the nth-last-child delays (m1_mdappear.go + mygo markdown Options.Appear); toasts swipe away as sonner's top-center (m1_toast_swipe.go); the slow-typing caret glides 120ms with the 180ms trail, fast typing snaps, Backspace trails without glide — matched to a recording (m1_caret_typed.go, m1-out/ref/motion-caret.json); drag overlay backdrop-blur 1px (composer.go); streaming cursor ▎ pulse 1.2s on tool groups (m1_streamcursor.go; glyph drawn as a rect). Tool-result settle-in: n.a. — .result-settle-in only sits on reasoning.tsx chips behind showToolsMemories = false, dead in origin.

## Motion residuals (d5, 2026-11-04; wt/d5-out/NOTES.md)
- Fixed:
  - TooltipBase exit (150ms fade+zoom);
  - composer tooltips on the Electron tooltip: 0 delay, popover colours; removed send/steer/context-gauge/reconnect tips Electron lacks;
  - context menus flip at the right edge and shift up at the bottom;
  - title metadata dip (160ms, .68, 0.8px blur);
  - braille working spinner.
  - The six "snapping" popovers already match: Electron mounts them without animation.
- Left:
  - (fixed) TooltipBase tips now open at once via mygo TooltipBaseDelay, as Electron's per-Tooltip provider (delay 0);
  - the system/capture-dialog/RTK chart tooltips have no exit;
  - the team image lightbox closes without an exit;
  - context submenus don't flip;
  - a menu that fits neither side stays in-window (Electron overflows);
  - spinner-box (9.75) caller margins not re-measured.
- (m1, 2026-11-04; wt/m1-out/NOTES.md) closed:
  - RTK chart tooltip is react-tooltip's (usSTip: 150ms ease-out in / ease-in out, .9, arrow, offset 10; m1_rtktip.go);
  - context submenus: recorded origin (m1-out/ref/motion.json) — top on the trigger's top (was 4.25 above), centre transform-origin, 150ms enter with 6.5px slide, 150ms fade+zoom-out exit on close (was removed at once), flip by floating-ui, shift up at the bottom (m1_submenu.go); also the submenu was window-wide (Width(ui.Auto) = +Inf; mygo Width(Auto) now resets to automatic);
  - team image lightbox: matches — LightboxWindow closes via lightboxWin.close(), no exit in origin either;
  - spinner margins: n.a. — WorkingIndicator and the unread dot are both right-3 (right-edge anchored), size-independent. (Native unread dot is 6 vs w-1.5 = 4.875, not changed.)
  - impossible: system (szTitleTip) and capture-dialog tooltips are native `title` attributes (WindowCaptureDialog.tsx:897) drawn by the OS — no CSS exit to match or record;
  - n.a.: a menu that fits neither side can't occur in origin (main window minWidth 600, menus 156–208).

## Personal agent (d6, origin df3c28fa @ 797048a0; wt/d6-out/NOTES.md)
- Ported:
  - Settings > Personal agent: main conversation, pending approvals, rules per category, daily budget + today's spend, toggles, background runs; live via `personal_state_changed`;
  - Approve/Decline on approval cards in chat (via `message_updated`, no new ledger path);
  - en/ja/zh strings.
  - Text positions within ~1px of the Electron refs.
- Left:
  - (fixed) Enter now blurs the budget field and the save rides the blur, as Electron (FocusBind → 0);
  - (fixed) Settings refs re-shot at 797048a0 (wt/r4-out/ref-main); g6NavScroll updated (Secrets→About: 620).

## e1 — Artifacts residuals

- Done: pptx pick submit/compose, refresh bar + 0.9 slide opacity, card-row hover → element highlight + slide jump, Escape leaves design mode first, PR status poll (5s), terminal theme colours, thread mention page (model/count/date/workspace, last 40 text messages), files/browser surface clicks, browser tabs in `alma:artifact-dock-sessions` (old `alma:c4-browser-sessions` migrated once), AnnotateDialog.
- Left:
  - The image viewer's Annotate keeps the lightbox annotate mode, as origin's LightboxWindow does for a herdr image (annotateForHerdr → attachAnnotated); fb1 dropped AnnotateDialog's words/plain-Enter from it (chat.imageAnnotate hint/placeholders, ⌘↵; button/apply read herdr.annotate.*). The dialog opens from the hover pill and composer thumbnails. `hdcAnnotateAtt` is unused (kept).
  - `c4CapSessions` / `c4MaxSessions` declared but unused (c1 cap applies).
  - Thread mention times use native formatting, not Intl.

## origin catch-up 797048a0..23312a0f (n2, 2026-11-04; wt/n2-out/SYNC.md, NOTES.md)
- Server: mac1 ~/alma-srv-o4 (23312a0f + the 8 server-patches, all applied clean, none refreshed).
- 701aedf3 herdr since/tick — server; native ignores `tick`; adopted `since=` resume for the latest page (herdr/n2_chatsince.go).
- 0830a796 compaction retry, fbab590b routine output, 96b7c034 tool router/paste, f7943bdf busy main → own run, 9d456e79 routines side thread — server-only (existing events/fields only).
- 72613b65 screen-linux grim/DPMS — sidecar code (screen-live), free.
- 4ba50be9 /api/alma/vitals — server + iOS mascot; no desktop renderer use.
- 54a6d1fc personal voice — `metadata.personalNudge` user rows hidden in msgRow; "text you first"/typing bubble are iOS-only.
- 3c5d82f4 Telegram + Mac notifications — Settings > Personal agent: Telegram switch, Mac notifications switch (darwin), Full Disk Access notice (Open System Settings opens the pane from Go; Check again), error line, per-app mute list; en/ja/zh keys.
- Left:
  - The server's `/api/personal/notifications/open-access` (Electron `shell`) is not called; native opens the same URL itself.
  - Apps list `lastAt` is not shown (origin doesn't either); no live re-check timer beyond the overview's own refresh.
- Verified: TestE2EN2PersonalRouting/Nudge + TestN2ChatResumesFromOffset; D6Personal, 20 Hd*/Hdc* herdr and 6 Settings* suites rerun green on o4; Electron refs (n2-out/ref) at same x, constant scroll offset, ~1.7% AA-level diff once aligned; vet darwin/windows/linux × {default,e2e} clean.

## m3 — Whole-app pixel sweep (pdiff > 24, wt/m3-out)

- Tools (wt/m3-out):
  - `rank.py`: native vs ref ranking, worst first, with no-ref shots grouped by area;
  - `ov.py` / `sbs.py` / `m3off.py`: overlay, side-by-side and best-offset tools;
  - `mk.sh`: ref shoot.
- New refs:
  - `ref-cmp`: composer menus;
  - `ref-sb`: sidebar simple/project/gtd, hover and menus;
  - `ref-den`: density x thread.
- Done:
  - Disabled controls no longer double-dim. mygo's ownAlpha already halves Disabled, so explicit Opacity(.5) was removed across 11 files; the Send button opts out with `M3DisabledUndimmed`.
  - Attached popovers:
    - the origin is rounded to device px, as floating-ui `roundByDPR`;
    - CSS-px snap is taken from the layer origin (mygo layout.go/paint.go).
  - Smaller fixes:
    - home hero padding;
    - form shadow-sm;
    - cmpAction gap 4.875;
    - empty-sidebar padding;
    - project-mode Alma/Herdr toggle top 9.25;
    - GTD row py 5.2/5.2.
  - Result on m3 surfaces (cmp+sb+den, 59 paired shots): 27 → 13 shots over 1%.
- Left:
  - Scenario-only, not code:
    - native seeds an extra "Alma" thread (sb/den rows shift one slot); **p1: fixed**
    - plugin status chips in the composer footer; **p1: fixed**
    - "Last activity" times;
    - c1-home suggestion chips are timing-dependent.
  - c8d-ws-search (1.11% dark): **p1: fixed**
    - the native shot shows the unfiltered card;
    - the headless Tester doesn't index the popover card's labels, so `Click("Search projects...")` fails;
    - setting `w.q` (directly, or via `a.update` plus a hover) leaves the card body unrepainted in the shot;
    - the filter logic itself is unchanged; the harness needs to repaint or index popover layers.
  - sb-*-menu (~1.0–1.06%), scenario only: **p1: fixed**
    - the ref right-clicks the title text's centre (menu x≈90), native the row (x≈138);
    - native also shows an "alma api 500 … ENOENT" toast (seeded workspace path missing on mac1).
  - den snippet-panel refs not shot (the Playwright hover → "Select this turn" step times out).
  - Global top 30 is still refs that don't match native: annotate (ref size 2000x1400), dock, s-personal, d2 herdr history (ref without sidebar), n1-image (broken ref image). **p1: all re-shot (see p1)**
  - TestE2EChatviewDebug FAIL ("no SSE events arrived") predates this sweep (also in full12).
  - mygo.patch not regenerated for the m3 mygo edits.

## p1 — density, scenario/ref fixes, mermaid y, whole-app re-rank (wt/p1-out)
- Density (item 1), fixed:
  - Root cause: the sidebar rows ignored `ui.density`.
    - Electron's ThreadItem is a ghost `<Button>` (`data-slot=button`), so index.css's density block resizes it.
    - Rows are 29.3 / 32.5 / 35.8 tall, at virtualizer pitches of 33 / 36 / 39.
    - The native row stayed at the compact geometry at every density.
  - Fix: `p1_density.go` (`p1DenRow`) plus the sidebar hooks (`sidebar.go`, `sidebar_lines.go`, `sidebar_sbmo.go`).
- Scenario and data fixes:
  - No extra "Alma" thread.
  - Plugin status-bar chips (`p1_plbar.go`, `br_pl_channel.go`).
  - sb-*-menu click point.
  - c8d-ws-search repaint.
  - Title row (`p1_titlebar.go`, `chatview_title.go`).
  - Composer workspace chip.
  - hdc-rows line height 1.4.
  - herdr dialogs:
    - no close button; header px-5 pt-5 pb-3 (`p1_dialog.go`);
    - dialog shadow `0 8 24 -8`.
  - herdr bar wrap:
    - `-mt-2` only while a bar is mounted (`p1HdcBarWrapMargin`);
    - this fixed d2 history being 6.5 DIP low: 3.2% → 0.7%.
  - Tests:
    - the d6 select prep no longer closes the select it opened in light;
    - the hdc2 restart bar is kept as in the ref;
    - the attached shot waits for the thumbnail.
- Refs re-shot, with scripts in p1-out:
  - annotate (`annot-ref.mjs`), dock (`pjdock-ref.mjs`), s-personal (`d6p-ref.mjs`), d2 herdr history (`d2p-ref.mjs`), n1-image (`n1p-ref.mjs`), hdc2 (`hdc2-ref.mjs`).
  - rank.py prefers these.
- Mermaid y (item 3), fixed:
  - Chat list top margin 8.3 → 8.25 (47 + 8.25 = 39 + 16.25).
  - Composer:
    - textarea margin 4.875 and py 9.75 (was 4.9 / 9.7);
    - toolbar 3.225 + 29.3 + 3.225 = 35.75 (was 3.4 / 2.95);
    - pb 9.75 (was 9.8).
  - The old composer was 0.175 too short, so the scroller was 640.55 tall, not Electron's 640.375. That rounded to clientHeight 641, one less max scroll, so every bottom-anchored chat sat 1 px low.
  - Probe: `p1-out/m2probe` (Electron `scrollTop` / `scrollHeight` / `clientHeight` and form geometry).
- Left (all under about 1.1%, glyph or line AA or scenario):
  - m2 xy, shapes, comp and sub: about 0.9–1.07% dark.
    - The box is within 0.19 CSS px of the ref.
    - What remains is chart-text and line AA plus dark sidebar-glyph AA (`p1-out/crops/m2-dark-xy-chat.png`).
  - notice and notice-decided:
    - the approval order races;
    - request IDs are random;
    - sidebar order and unread dots differ (scenario).
  - Dark s-personal: the window corner colour (ref #121212, native #282c34, about 0.08%) and AA.
  - The code-* hdc harness has no sidebar (ref shot without one).
  - light-s-13: the ref was captured while the MCP marketplace was still loading.
  - The mermaid toolbar has an extra Annotate button that the ref lacks, which offsets the 100% label.
  - Settings s-team / s-skills-end / s-appshots (n1 refs, 1.7–3.2%): the ref's nav is scrolled to the clicked tab (Playwright's click auto-scroll); native opens the tab directly. Scenario only.
  - qc-done / qc-hover-close (about 1.9%): the Electron QC ref sits mid-scroll with the user bubble pinned and a jump button; native is at the reply's top. Scroll behaviour, d3 territory, not touched.
  - Untouched >1% groups (other areas):
    - pl-input / pl-pick (r3 pl, 12);
    - crew (r1, 9);
    - ho hosts (v2, 7);
    - pa (d3, 6);
    - art (s1, 4).
  - Final rank (`p1-out/rank-p1-final.txt` vs `rank-full13.txt`, 322 common shots):
    - over 1%: 122 → 72;
    - mean: 1.59% → 0.74%;
    - no shot regressed by more than 0.05.
  - Full run: 199/200 PASS.
    - TestE2EHdvRemoteVideo ("video did not advance") flaked under mac1 load and passed on rerun.
    - TestE2EChatviewDebug passes now.
  - No mygo changes in p1.

## p2 — residual >1% groups (wt/p2-out; rank: p2-out/rank.py, p2-out/rank-p2-final.txt)

Whole-app re-rank: 77 → 53 shots over 1% (354 paired). No shot is worse than p1.
Ref dirs added in front of the ranking's priority list: p2-out/{n1,s13,code,d6}/ref.

Done:
- Crew popover: Radix align-edge transform origin (chatview_crew.go). The rest is
  Chrome rasterising text under a transform, plus text AA.
- Plugin inputs: the dialog shots run on the home screen, before the chat
  (e2e_qw_nt_test.go). pl-* are now all under 0.85%.
- PA runner: r2-filled types into the field so it has focus, as fill() does; r3
  clicks off the field first, as clicking Run does (e2e_qw_pa_test.go).
- Artifacts Mentions tab: the composer draft drives it (p2_mentions.go, hooked
  from composer_refs.go). A send keeps only the pins (composer_state.go).
- Herdr code view: pin to the bottom on a viewport-height change only, not on
  content growth. Origin's ResizeObserver watches the scroller box, so a card
  that expands in place does not follow (hdc_chatview.go). The ref re-shoot hides
  the sidebar card and the back/forward arrows, which the harness doesn't draw.
- Ref re-shoots:
  - n1: nav scrollTop reset, clicks by element.click().
  - s13: waits for the marketplace to load.
  - d6: sequential dispatch, fixed request ids on both sides
    (e2e_p2_d6_test.go). The decided shot reloads, because origin's open chat
    never re-renders a decided card.

Open:
- QC qc-done / qc-hover-close (~1.95%): Electron is timing-dependent.
  - A mid-stream content shrink (342→325) clamps scrollTop down.
  - QuickChat handleScroll then sees delta<0 while not at the bottom and drops
    followBottom. Later growth isn't pinned, and the scroll-to-bottom button shows.
  - This happened in 2 of 3 probe runs (p2-out/qc/probe2). Native always follows.
  - Left as is: copying the race would make native deliberately flaky.
- Settings "Unsaved changes" (closed, coordinator 2026-11-04): not an app bug. A probe walking every tab on a fresh o4 server shows native clean through Memory and dirty from Activity Recorder on (its defaults are written on mount, as in origin). The dirty s-02/s-12/s-15 shots come from TestE2ESettingsG4/G6, which set a dirty flag on purpose for their own dirty refs and write the same s-NN names, so rank.py paired them with the clean r4 ref-main shots. s-15 also differs by the harness's two test plugins (BR/F2 Sample) versus the ref's empty list.
- Notice-decided dark (2.16%): sidebar order after the runs finish is
  timing-dependent in origin (the reload lands at a different point in the run's
  updates).
- ho-*, nt-*, s-skills/appshots, s-personal-*, art mentions tab (1.0–1.7%): the
  diff is text AA only (dense small text, mygo's ink is +17% light and +40% dark).
- Dark s-personal corner: #121212 is headless Chromium's canvas showing through
  the 26px window radius, not something the app draws. Not faked.

## origin catch-up 23312a0f..2d30b65a (n3b, 2026-11-04; herdr screen + pane focus; wt/n3b-out)
- Server: mac1 ~/alma-srv-o5 (2d30b65a). Refs: n3b-out/n3b-ref.mjs → n3b-out/ref; native shots n3b-out/e2e; diffs n3b-out/diff.
- b6f940e6 screen streams / Page Up-Down — ported. Rows were already shaped once and cached (hdt_screen.go row cache), so "no per-row redraw" holds. Page Up/Down is `herdr.PageKeyScrollsView` + `n3bPageView`: a screenful less two lines; at the top it loads history; at the end it drops history and pins; Shift always pages; with no scrollback (full-screen app) a plain key goes to the app.
- e8d91cbe terminal font / cursor / faster echo / pasted images — ported:
  - Face: Settings → Terminal family + size (8..24, default 13), installed Nerd Fonts from `/api/system-fonts`, the same stack as terminalFace.ts (herdr/n3b_cursor.go, app/n3b_screen.go).
  - Cursor from pane.read / screen push (`cursor {row,col,visible}`), drawn only on the live screen. Block when the screen has the keys (cell fg as bg, cell bg as text), 1px inset outline when not. Blink is 1.06s step-end (settings `terminal.cursorBlink`), restarting when the cursor's row is redrawn.
  - Faster echo: `ScreenFeed.Wake` cuts the polling fallback's nap to 40ms after a send.
  - Dropped and pasted files go up via `/api/herdr/upload` (named → octet-stream; pasted image unnamed with image/png). Files over 30 MB are refused with an error pill; paths are quoted when they contain a space and sent as a bracketed paste. The "Uploading …" / error pill is top-left; a click clears the error.
- 16152213 sidebar pick focuses the composer / terminal — ported. There is a 5s ask per pane (`n3bRequestPaneFocus`), raised only by the sidebar's open-pane (hdsOpenPane) and by New Workspace's created pane. The PaneView sibling switch now navigates without an ask (it is a Link in origin; hdc_pane.go). The ask is not taken while another text field has focus.
- e0926018 (chat follows the agent's new session), 7d33d2d4 (Codex shared app-server thread) — server-only, free with the sidecar.
- 43f548c6 / 9af7646b / 0e4f2122 personal herdr tasks — server + `alma` CLI (`/api/herdr/task|follow|answer|workspaces`); the chat card is n3a's.
- Verified on o5: TestE2EN3bCursor / CursorBlink / PageKeys / Upload / PaneFocus, plus every TestE2EHd* / Hdc* / Hdt* / Hds* / Hdv* / Hdm* suite. Electron refs for outline, block, uploading and too-big, in light and dark: cursor rect, colours and pill match visually; whole-crop pdiff is 1.4–1.55% (text AA only).
- Left:
  - Page Up/Down is not pixel-compared against Electron. The ref logs scrollTop: PageUp at the top loads history and lands at the end (516/516); a second PageUp goes to 0. Native is checked against pageView's arithmetic in TestE2EN3bPageKeys.
  - Blink phase is restarted per drawn cursor row, as React remounts a span. A frame that redraws the row without moving the cursor still restarts it natively, while React keeps the span when its key is unchanged. This is visible only as an occasional longer "on" phase.

## origin catch-up 23312a0f..2d30b65a (n3a, 2026-11-04; wt/n3a-out)
- Server: mac1 ~/alma-srv-o5. Chat side only; herdr pane commits (b6f940e6, e8d91cbe, 16152213, e0926018, 7d33d2d4) are n3b's.
- 9954ba5b emoji reactions (n3a_reactions.go, api/n3a_reactions.go):
  - React (Smile) button in the hover toolbar of user and assistant rows, with a "React" tooltip.
  - Six-emoji pill picker above it: the active emoji reads "Remove {{emoji}}", the others "React with {{emoji}}". The toolbar stays while the picker is open. The picker closes on pick, outside press or Escape.
  - Chips under the bubble: end-aligned for user rows, start-aligned for assistant rows. Clicking a chip removes that reaction.
  - Changes go through POST /api/messages/:id/reactions {emoji, op}. The per-card optimistic overlay never writes thread state; each op retires once the server's row (message_updated) reflects it, and requests are serialised per message.
- 95ca25c0 + f3d16436 replies (n3a_reply.go):
  - Right-click menu with Reply and Copy (the platform menu is suppressed). Copy shows a toast. The menu closes on an outside press or Escape.
  - Composer strip "Replying to Alma/You" with the excerpt and a "Cancel reply" button. Escape in the focused composer cancels it, through the window Escape switch in view.go.
  - replyTo is sent as `metadata.replyTo` on send, queue, flush, steer and edit.
  - The quote sits above the bubble on user and assistant rows. It is a jump button only while its original is listed: it scrolls to the original and plays the reply-target flash. Otherwise it reads "The original message is no longer in this conversation".
- 43f548c6 herdr chat cards (n3a_herdrcards.go):
  - Cards are parsed from Bash tool outputs ("Herdr chat started|continued: <pane> [agent] in "<ws>"") and deduped by pane, in an auto-fit grid (16rem tracks).
  - Each card has the agent mark, a live title and status dot when herdr is online, "<agent> is on it" when offline, and is disabled once its pane is gone. A click opens the pane route.
- Server-only, nothing for the renderer: b7cea38d, 0e4f2122, 9af7646b (herdr CLI routes), a6d82d72, cd3b87e4 (sidecar), 08b6af90, 10872bb5, 186776c3, c06a75aa, 0fac14fe, 2432b79f. 4ff5e3b6 was already in.
- Left:
  - Live-herdr card states (status dot, live title, gone/disabled) are ported but not e2e-shot: the harness has no herdr.
  - On hover, the card title shows the mygo tooltip; Electron uses a native `title=` tooltip that Playwright doesn't capture.
  - The Electron ref picker is blank (offline Twemoji CDN), so only its geometry compares.
- Test fix: TestE2EMsgPending clicked "React" by text, which now hits the toolbar's React button before the question card's "React" option. It now picks the widest match (n3aWidest, e2e_n3a_test.go); two lines changed in e2e_messages_pending_test.go.
- Verified:
  - TestE2EN3aReactions, N3aReply, N3aReplyJump and N3aHerdrCards on o5.
  - The messages, composer, chatview, D6 and N2 suites were rerun.
  - Electron refs are in n3a-out/ref (n3a-ref.mjs). Picker, menu, strip, quote, chips and cards line up. The herdr grid's top gap was fixed to 19.5 total. The remaining diffs are fixtures: the toast, the sidebar thread count, the regenerate state.
  - vet darwin/windows/linux × {default,e2e} clean; gofmt clean.

## Full-feature audit vs origin 5ab7ca64 (2026-11-05)
Audit reports: `~/.cache/alma-native/audit/{chat,settings,artifacts,herdr,shell}.md`. Ported by workers w1–w8; what stays non-1:1 is listed per worker.
- n4 (integrator): 11764307/0df66f52 no-output sentinel (n4_nooutput.go), 4aafa602 herdr chat session change (herdr/chat.go, n4_session_test.go), resize strips' `layout.dividerHint` title tooltip (sidebar, artifacts dock, explorer).
- w2 (git/browser/prompt apps/share/base46 code colours), left:
  - Disabled wand/stash buttons' opacity not compared against a DOM dump.
  - chatview_team, e1_mentions, pj_consult, settings_about_support and mz_user keep their own markdown copy and pick up a new base46 theme only on a light/dark toggle.
  - The artifacts code viewer and the diff colours still use the fixed built-in palettes, not base46.
  - Number input: after ArrowUp/Down the caret stays put instead of moving to the end.
  - Prompt app no-model error has no e2e test.
  - Light base46 code block background (card colour) not compared to an Electron shot.
- w7 (settings), left:
  - ~~Settings-window toasts in the main window~~ fixed by n4 (n4_swtoast.go: a toast raised while building Settings, or off-frame with Settings focused, goes to the Settings stack).
  - ~~Embedding search: equal-score items may order differently from cmdk after earlier sorts.~~ closed by x2 (x2_embedorder.go, TestE2EX2EmbedOrder; re-run green in fa1)
  - ~~The `deepseek` brand icon may be missing from the icon set (generic logo in the tool-picker shot); unchecked.~~ closed by z6
- w6 (tools/approvals): no residuals beyond: Edit diff wrap mode falls back to the non-wrapping virtualized view above 400 lines. Also fixed: the chat list footer ("Thinking…", pending cards without a tool row) was never laid out by mygo's List; it now builds under the last row (w6ListFooter).
- w4 (message card/composer), left:
  - ~~TTS download toast is 320 wide vs Sonner's 356.~~ closed by z2: origin pins 320 too — no gap
  - ~~Edit restores image thumbnails only when the image is already loaded.~~ closed by x1/z5 (TestZ5EditThumbOneFetch, one fetch)
  - ~~Textarea auto-grow is 2–10 lines vs origin's 6; the grip (64–280) matches.~~ closed by x1 (6lh)
  - ~~Non-PNG image paste has no e2e (tester can't feed the clipboard).~~ closed by z5
  - ~~Dark-mode code background in user bubbles barely shows.~~ no gap (fa1): origin's `is-user:dark` is no defined variant, so the code is bg-muted #3b404c on #2f3643 there too — native paints the same
- w8 (drag & drop/shell), left:
  - ~~Chip drag copy is always the card-style chip at body size, painted by w8DragLayer rather than a real copy of the dragged inline element.~~ closed by fa1 (fa1_dnd.go: the pressed chip's own look — inline variant in ChatUserFg at its text size, 0.75)
  - ~~Folder-drop highlight has no shot (tester's DropFiles sends over+drop together).~~ closed by fa1 (mygo Tester.DragFiles/LeaveFiles; TestE2EFa1Chat shots vs Electron ref)
  - Prompt app error text is per App, so two concurrent error windows share it.
  - ~~Home composer drop cue lags one frame; dust blur is two faint spread copies, not a real blur.~~ cue lag: no lag (fa1: TestE2EFa1Chat sees the cue on the first frame over the page); dust blur stays
  - ~~Header reorder shows both the 0.4 header and the 0.75 pointer copy (origin: browser drag image).~~ matches (z5/fa1): origin shows the opacity-40 header and Chromium's 0.75 drag image too
  - Cmd/Ctrl+Shift+Space closing Quick Chat has no e2e.
- w1 (artifacts files/previews), left:
  - Snippet rename/delete e2e opens the dialogs by state (icon-only buttons aren't text-clickable); dialog contents are clicked for real.
  - PDF link layer (w1_pdf.go) not verified on screen (headless tester has no webview).
  - Selection Translate on the @ page is offered only inside a thread mention's turn (origin: same, those carry a message id).
- w5 (chat renderers/timeline/end resources), left:
  - ~~Task card's live height floor not ported (message floor is).~~ closed by z5
  - ~~Timeline wheel cancels the scroll anchor only over the segment, not the whole rail; anchor correction lags one frame.~~ closed by z5
  - No e2e shot of the Project resource badge (test workspace lives under the temp dir, so it reads "Temp", same check order as origin).
- n4 integration: w1 and w5 both built the @ page selection pill; kept w5's registered selection scopes (w5_select.go) and w1's in-place translation, Translate now offered for a turn's text.

## w3 — retro chrome (win98 / winxp / longhorn / longhorn-dark)

Ported in w3_retro.go, w3_tree.go and w3_settings.go: the title band and its frame, the flush Explorer pane, bevelled buttons and fields, menus, the selected row, the blurred-window colours, the Explorer project tree (Folder98, [+]/[−] expanders, dotted rails, the status bar) and the Settings tab strip. Refs are in w3-out/ref (w3-ref.mjs); shots from TestE2EW3Retro.

Still open, 1:1:
- ~~XP and Longhorn round the window's top corners and the controls' radii. The native retro themes keep SquareCorners.~~ closed by z6 (corner AA residual below)
- ~~Scrollbars: win98 has a bevelled track with arrow buttons and XP/Longhorn have themed thumbs. Native only gets the scrollbar colour (win98 grey).~~ closed by z6 (mygo ScrollbarPainter)
- ~~The win98 selected row has a 50% dither (checkerboard) ground; native uses a flat colour.~~ closed by z6
- ~~Title text shadows are a solid offset copy; the CSS blur isn't reproduced.~~ closed by z6
- ~~The artifact rail is not restyled (Electron gives it the raised win98 sheet).~~ closed by z6
- The breadcrumb in the band uses the modern font metrics. It is centred on the main pane, not the window: w3TitleCenter centres it on the window from the previous frame's bounds.
- ~~Checkboxes, switches, sliders and progress bars are not retro-styled. Selects keep the modern field: they are grey and should be the white sunken field under win98.~~ closed by z6
- ~~The settings sub-tab toggles (hdsToggle, e.g. Channels' Telegram/Discord/…) keep the modern segmented look. Electron draws them as small win98 tabs.~~ closed by z6
- Tab z-order: the active tab should overlap its neighbours' edges. mygo paints siblings in order, so a later tab's edge can draw over it.
- ~~mygo's dotted border is 1-on-1-off. 98's rails are 1-on-1-off at the pixel grid, but Longhorn's are 1-on-2-off.~~ closed by z6
- ~~Composer drag-over and drop states under the retro themes keep the modern look.~~ closed by z6
- w3 (retro chrome): see the w3 section above.
- x2 (functional pass: base46 code colours, time input, textarea grip, number caret, embed order, capture blocks, Hummingbird probe, notices), left:
  - ~~Clearing the memory sleep time input does not save an empty value as origin does.~~ closed by z6
  - ~~pj_projectcard textarea caps at 8 lines (origin unbounded).~~ closed by z6
  - ~~Window capture omits the sidebar/title strip and skips origin's ≥3-chars-of-text check; a list item's redaction box includes its bullet.~~ closed by z6
  - Hummingbird's no-capture probe is async, so the modal may open ~200ms after the click.
  - ~~third_party/mygo.patch is stale (not regenerated for many rounds); the vendored tree is the source of truth.~~ closed by z6 regenerated (123 files); regenerate again after every mygo change
- x1 (functional pass: translation formatting/ids, file quote, SVG export, speech DSP, virtual drops, whole-message artifacts, composer 6lh, edit thumbs, diff wrap >400, remote open-in-sidebar, emoji Space, startup locale), left:
  - ~~Speech: no echo cancellation (needs each OS's voice-processing input); HPF + NS + AGC done in Go.~~ closed by z2: OS voice processing on all three (see z section)
  - ~~Virtual (archive/mail) drops handled on Windows only.~~ closed by z3: macOS file promises + Linux XDS (see z section)
  - ui.RenderSVG skips shadows/effects/per-span rich styles.
  - ~~Wrapped diff List may lose a selection whose ends scroll out.~~ closed by z5 (z5_diffsel.go, TestZ5DiffSelection)
  - ~~Edit-height cap is min(400, 0.35×window) vs origin 280.~~ closed by z5
  - Empty `language` setting re-detects instead of keeping the cached one; detection picks the first system language with a catalog.
  - ~~Editing a message fetches its image twice; apRegister/azIgDownloadSVG/msgTranslatedBlock now unused.~~ image twice closed by z5 (TestZ5EditThumbOneFetch)
  - Audit item "composer grows to 400px" was a false positive (origin max-h-[6lh]); native now stops at 6 lines (was 10).
- x3 (functional pass: webview proxy, inspect CSS rules + shot, wide fullPage, dialog stop hold, agent tab env, relay custom CA, terminal word rules, Electron handoff host import, trusted input), left:
  - ~~Proxy: macOS can't force direct (falls back to system), none before macOS 14; Windows applies per WebView2 environment, needs restart, "off" = system.~~ closed by z4: local forwarder, live on all engines
  - ~~Inspect: cross-origin stylesheets missing (CSSOM); line/source text best-effort via selector regex.~~ closed by z4
  - ~~Handoff import: macOS keychain read may prompt; KWallet unsupported.~~ closed by z6 KWallet (keychain prompt stays)
  - ~~Terminal words: Chromium's Han dictionary segmentation not ported; emoji doesn't attach to the previous word.~~ closed by z6
  - ~~Trusted (isTrusted) agent input via CDP on Windows only; macOS/Linux WebKit still synthetic JS (plan: mygo native page-input API).~~ closed by z3: mygo Page.SendInput
- x4 (packaging: server patches rebased to 5ab7ca64 and applied by almapack, deb/rpm + their self-update, CalTool/SimTool/HapticTool, NSLocalNetwork, signing/Authenticode, ALMA_APP_PATH), left:
  - The 8 server patches still live outside origin: upstreaming them into electron/ (or rebasing the branch) is the user's call.
  - deb `--self-test` not run end to end on Linux (the throwaway mini repo has no Linux node_modules); the deb layout matches the AppImage, which self-tests in k2's e2e.
  - Signing checked with dry runs only; no real certificates used.

## origin catch-up 5ab7ca64..abd7de98 (y1, 2026-11-05; 62 commits)
- Server side (herdr transcript/codex session/turn title, personal duplicate marking, weixin, LAN direct, relay log, compaction archive, Linux screen, preview, network hints, settle-step-parts) comes through the sidecar; the 8 server patches still apply cleanly on abd7de98.
- Renderer side, all ported (y1_origin.go, y1_firewall.go):
  - toolOutputMarkers: `[alma compacted …]` / `[TRUNCATED for storage …]` show as "…" in tool cards, Task results and citations.
  - duplicateReply: an assistant row with metadata personalDuplicateOf renders nothing.
  - herdr taskCards: ANSI codes stripped before matching `Herdr chat started`.
  - herdr ChatItems hardBreaks: mygo markdown Options.HardBreaks (soft break → line break) for terminal-agent replies.
  - messageReactions: `by: "assistant"` kept.
  - MobileRelaySettings WindowsFirewallHint: one-click "Allow in Windows Firewall" (POST lan-firewall/allow), spinner, still-blocked/error line; ufw/firewalld keep the command hint.
  - Locales synced (+3 keys).
- Windows firewall button verified on windows-pc (TestE2EY1WindowsFirewall, ALMA_E2E_WINFW=1, abd7de98 server on the bundled node.exe): hint → spinner → rule `Alma LAN direct` (inbound TCP port, LocalSubnet, the node.exe, Any profile) → hint gone; mac1 reached the LAN-direct port with the rule and not without it. Rule removed afterwards.
- Left: the UAC prompt itself (and the decline → silent path) was not seen: the ssh session is already elevated, so RunAs showed none. No mygo markdown unit test for HardBreaks (mygo markdown has no test files).

## z round — origin 8a708b01 catch-up, switch-over, residual sweep (2026-11-06; wt/z*-out)
- z0 (origin 8a708b01 renderer: notice details, thinking-binding errors, compacting/memory/skills/tools LoadingOrbs, rich compaction tooltip, mygo CursorHelp, retryingMessageId, Details a11y), left:
  - Details' expanded state is exposed through mygo a11y (RoleDisclosure.Expanded) but the Tester can't read the a11y tree; checked by code review + Electron aria-expanded dump only.
- z1 (Electron users switched to native through electron-updater, latest*.yml), verified end to end with a fixture Electron app (origin auto-updater.ts, same appId) from a local feed: macOS Squirrel/ShipIt (install-on-quit), Windows NSIS per-user quitAndInstall, Linux AppImage (quitAndInstall + on-quit), deb (dpkg + DebUpdater), rpm (dnf + RpmUpdater, fedora:44). /opt/Alma/alma compat link keeps Electron's relaunch working. Left:
  - Once native is on `latest`, an Electron build must never be published there again.
  - Real Developer ID / Authenticode + `publisherName` check never run (self-signed throwaway identities only).
  - Windows per-machine (HKLM) Electron installs aren't taken over. (fa6: taken over; the declined-UAC branch is unseen.)
  - alma-server.exe unsigned; mygo uninstaller leaves the Run value; recreated shortcuts have no AUMID; Electron→native differential download falls back to full. (fa6: the first three fixed; the full download stays, see fa6 below.)
  - macOS ShipIt relaunch after quitAndInstall not exercised (LaunchServices drops the sandbox env); real polkit prompt, zypper and GUI software-centre installs not exercised.
  - Fresh native deb/rpm installs also get the /opt/Alma/alma link (harmless, removed on uninstall).
- z2 (speech echo cancellation: VPIO on macOS, Voice Capture DSP on Windows, PulseAudio module-echo-cancel on Linux; TTS toast), left:
  - Windows: a communications-category stream ducks other apps by 18 dB and SetDuckingPreference can't stop it, so the DSP (pinned to the console device) goes first; whether the DSP itself ducks with a real mic is unverified (windows-pc has no mic). Fallback to the communications stream does duck.
  - AEC on macOS/Windows never heard with a real mic; Linux under WSLg's PulseAudio has no webrtc/speex AEC.
  - Fixed on the way: libpulse threaded-mainloop lock/unlock on unpinned goroutines aborted the process (~1 in 6).
- z3 (trusted agent input on macOS/Linux via mygo Page.SendInput; macOS file-promise drops; Linux XdndDirectSave + non-file uri-lists; WebKit CDP subset, touch/DSF/media emulation), left:
  - macOS promise drops verified only up to receiver creation/cancel; a real screenshot-thumbnail/Mail drag (source writes the file) not run (mac1 has no Post Event permission over ssh).
  - Promise/XDS temp files aren't cleaned up (same as Windows virtual files).
  - In-app browser page drops: macOS WKWebView hands the page File objects for legacy promises (Safari behaviour), Electron 38 gives only url/text/html — native does more; kept on purpose.
  - XDS is X11-only (Wayland has no such protocol); Wayland uri-list probe verified on the kde VM.
- z4 (proxy live via local forwarder, inspect cross-origin CSS + @import, phone live WebRTC H.264 30 fps + 2x HD, herdr AU assembly, pacer/probing, WebView2 in-page nav dedupe), left:
  - Linux phone live has no 2x HD (WebKitGTK has no scaled snapshot); macOS 2x is a 2x snapshot, the page DPR stays 1.
  - No VA-API encoder path on Linux; Windows 2x HD not checked on a real screen.
  - Phone live never run against a real phone.
  - Proxy forwarder: only Basic auth sent up front; a websocket may break across a proxy change; OS proxy changes picked up by a 5 s poll (not tested with a real OS switch).
  - TestRTCDecoderDecodes allocs 17 > 16 under -race (pre-existing).
- z5 (task floor, image wait, diff selection, activity wheel, per-window layout reset, non-PNG paste, project drag fade, mygo ListState.Hold; Escape no longer stops generation — origin never binds it), left:
  - Real pptx rendering in design mode untested (o7 has no LibreOffice / resourcesPath).

## fa1 — main chat window feature audit vs origin 8a708b01 (2026-11-06; wt/fa1-out/AUDIT.md, REPORT.md)
- Fixed: edit resend payload carries the composer's tools/MCP/reasoning/fastMode/skills (fa1_edit.go); end-of-thread regenerate clears last turn's stages at once; data: file cards get origin's Download button instead of a click-anywhere card (fa1_media.go); composer submit error state (bg-destructive/10 + X, fa1_submit.go); isStandaloneToolPart exact "Task" (fa1_standalone.go); ProjectSidebar DiffStatsBadge (+N/-N per row, SWR 60s/120s; fa1_diffstats.go, api/fa1_diffstats.go); GTD sidebar label delete dialog uses sidebar.gtd.deleteLabel* wording (fa1_gtdlabel.go); dragged chip copy = the pressed chip's look (fa1_dnd.go); folder-drop cue fades out as well as in (200ms).
- Left:
  - The chip drag copy can't be shot against Electron (Chromium's drag image is composited by the OS, outside the page).
  - data: Download button and GTD delete wording have unit/code checks only (no e2e scenario seeds a data: file part or opens the GTD dialog).

- fa6 (Electron main-process audit, wt/fa6-out/AUDIT.md; packaging residuals; window capture). Done:
  - POST /api/window-capture (`alma capture`): server-patches/fa6-window-capture-host.patch + internal/app/fa6_capture_host.go, grabbing the main window with thread titles redacted.
  - powerMonitor and powerSaveBlocker for the server: server-patches/fa6-power-host.patch + internal/app/fa6_power.go. Feeds idle time and focus (phone push for finished replies), lock/unlock/suspend/resume (activity recorder), keep-awake (screen live).
  - Login-shell PATH, sidecar respawn and orphan reaping (Windows job object), the `alma` CLI wrapper, min size 800x600, `nativeTheme.themeSource`, process and shortcut AUMID, userData/logs and main-crash.log, View menu zoom (fa6_zoom.go).
  - Windows per-machine takeover, alma-server.exe signing hook, uninstaller Run value.
- fa6, left:
  - Sentry is not ported. Origin's main and server init only with a runtime `SENTRY_DSN` env var that no build sets, so shipped Electron builds send nothing either.
  - Electron→native switch is a full download. electron-updater's differential matches blocks of two solid-LZMA NSIS archives with different contents; nothing lines up.
  - Linux 2x HD: webkit_web_view_get_snapshot renders at the widget's scale, and GTK has no per-widget scale override. Page zoom would change the layout the phone sees.
  - VA-API: no Linux machine here has a VA device (WSL ubuntu-wsl has no /dev/dri; the Hyper-V VMs have synthetic video only). An untestable hw-frames path through purego libavcodec was not written.
  - The UAC-declined branch of the per-machine takeover is unseen, because the ssh session is elevated.
  - The o7 prebuilt server lacks the fa6 patches. The capture and power e2e skip on it and were run on a server built with them (mac1 ~/fa6-srv).

## fa2–fa5, fa7, z6b, fb1 — rest of the 8a708b01 audit (2026-11-06)
- fa2 (settings): Chromium-like number stepping, provider number fields, Claude code paste box disabled while submitting, plugin Connect disables only its own provider, base46 colours in support markdown. Left:
  - MCP env/header rows are shown sorted; Electron keeps insertion order. api.MCConfig holds them in Go maps, so the order is lost on save either way (no functional effect).
  - One extra GET after creating an MCP server (not visible).
- fa3 (artifacts, browser, Live Coding): RenderSVG shadows and rich spans, base46 code/diff backgrounds, zip text preview, xlsx wrap and column widths, plain text for .svg and unknown extensions, Live Coding bars, browser focus handle layer, Share viewer fling. Left (no CDP / OS limits):
  - Browser Inspect overlay padding boxes (needs CDP's box model).
  - Cookie import from Chrome on Windows/Linux (app-bound encryption / keyring).
  - pptx preview needs LibreOffice on the machine; xlsx preview capped at 20000 rows.
- fa4 (herdr): Chat/Terminal switch is a radiogroup for a11y, selection copy keeps blank lines, triple-click selects a line. Left:
  - The panel's spring settle tail differs below what the eye sees.
- fa5 (secondary windows): QuickChat error card, error-state send button, model placeholder, Cmd/Ctrl+Shift+Space closes the panel; Team relayout on language change and focus; personal agent guide card; Crystal no toast on prefill failure; Gallery keeps the shimmer on load failure; update dialog shows errors; Share debounce + spinner; PromptApp runner fixes. Left:
  - Analytics: done in gb1 (PostHog, see PARITY.md).
- fa7 (visual, refs re-shot from 8a708b01): retro top padding, home composer band, send button; retro diffs ~3–5% → ~1–2.8%.
- z6b: NFKC/CJK word selection verified on mac/win/linux; win98 dither no longer over the selected row's text; project tree count, chips, dashed lines, group header sizes; sidebar strip drop; settings tab basis; Test button bevel. w3 average diff 2.65% → 2.00%.
- fb1: markdown inline code / hr / bullets per surface; Live Coding inline `{…}` folds and snippet-field marks; image viewer annotate copy and ⌘↵ submit as origin.
- Round result: vet clean (darwin/windows/linux × e2e tags, mygo ui), all unit tests pass, full e2e 294/294 PASS.
- ge1: install on quit (origin autoInstallOnAppQuit): a downloaded, verified update installs silently when Alma quits normally, without relaunching; Windows/Linux only from a normal quit (crash or session end drops it, as electron-updater), macOS on any exit (Squirrel/ShipIt). relaunchAlma with an update staged goes through the helper. Unit tests on all helpers (mac1/wsl/win), e2e: k2 NSIS (win) and AppImage (wsl) scripts check the no-quit exit too.
- gf1 (origin 24a9de42 / 0.4.483 catch-up): e5f0ecea ported — a thread_updated broadcast no longer inserts cron runs (metadata.isCron or legacy '⏰ Cron:' title) into the sidebar, same filter as GET /api/threads (`hiddenFromThreadList`). 5fa03c2e (Grok x_search) and 23686590 (bundled skill state across AppImage mounts; native stages `bundled-skills` too) are server-side and ship with the packaged origin server. 10ffc97f (Linux canvas → green frames) does not apply: native encodes captures with its own H.264 path, no 2D canvas.
