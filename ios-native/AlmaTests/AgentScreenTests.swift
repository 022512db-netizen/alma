import XCTest
@testable import Alma

/// What the app reads off an agent's screen: Claude Code's questions and
/// the prompt it suggests next.
final class PendingPromptTests: XCTestCase {
    private let permission = """
    ╭──────────────────────────────────────────────────────────╮
    │ Bash command                                             │
    │                                                          │
    │   rm -rf build                                           │
    │   Remove the build folder                                │
    │                                                          │
    │ Do you want to proceed?                                  │
    │ ❯ 1. Yes                                                 │
    │   2. Yes, and don't ask again for rm commands in ~/x     │
    │   3. No, and tell Claude what to do differently (esc)    │
    ╰──────────────────────────────────────────────────────────╯
    """

    func testPermissionPrompt() throws {
        let p = try XCTUnwrap(PendingPrompt.parse(permission))
        XCTAssertEqual(p.question, "Do you want to proceed?")
        XCTAssertEqual(p.options.map(\.number), ["1", "2", "3"])
        XCTAssertEqual(p.options[1].label, "Yes, and don't ask again for rm commands in ~/x")
        XCTAssertEqual(p.cursor, 0)
        XCTAssertNil(p.submit)
        XCTAssertEqual(p.steps(to: p.row(ofOption: 2)), 2)
        XCTAssertEqual(p.context, .init(title: "Bash command", detail: ["Remove the build folder"], command: "rm -rf build"))
    }

    /// Claude Code in a new folder asks to trust it with a list that has no
    /// numbers (desktop's parseBarePrompt): the choices still show, and go
    /// by the cursor and Enter.
    func testTrustFolderBarePrompt() throws {
        let screen = """
        ╭─ 🥵 │  ~/workspace/projects/avante.nvim │ on   main      ✔ │ at 22:13:45
        ╰─ claude

        ────────────────────────────────────────────────────────────────
         Accessing workspace:

         /Users/me/workspace/projects/avante.nvim

         Quick safety check: Is this a project you created or one you trust? (Like your own code, a well-known open source project, or work from your
         team). If not, take a moment to review what's in this folder first.

         Claude Code'll be able to read, edit, and execute files here.

         Security guide

         ❯ No, exit
           Yes, I trust this folder

         Enter to confirm · Esc to cancel
        """
        let p = try XCTUnwrap(PendingPrompt.parse(screen))
        XCTAssertTrue(p.bare)
        XCTAssertTrue(p.cancel)
        XCTAssertEqual(p.question, "Accessing workspace:")
        XCTAssertEqual(p.options.map(\.label), ["No, exit", "Yes, I trust this folder"])
        XCTAssertEqual(p.cursor, 0)
        XCTAssertEqual(p.steps(to: p.row(ofOption: 1)), 1)
        XCTAssertEqual(p.context?.title, "/Users/me/workspace/projects/avante.nvim")
        XCTAssertEqual(p.context?.detail.first?.hasPrefix("Quick safety check:"), true)
        XCTAssertTrue(p.context?.detail.first?.hasSuffix("in this folder first.") ?? false)
    }

    /// A cursor marker with no key hints under it is not a dialog.
    func testBareListNeedsKeyHints() {
        XCTAssertNil(PendingPrompt.parse("> hello there\n  and more\n"))
    }

    func testCommandAboveTheQuestion() throws {
        let screen = """
        ✻ Waiting for 5 background agents to finish

        ──────────────────────────────────────────────────────────────│staged.
         Bash command · from the fork agent                           │Run `git add`
         Clone plugins repo and fetch PR heads                        │see counts.
        ╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌│
         │ cd ~/magpie-wt/ && git clone -q https://github.com/a/plug    │───────────
         │ plugins-rr && git log --oneline -1                           │ 167      }
        ╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌│ 168   return
         │ Dangerous rm operation not ruled out                         │ 169    }

         Do you want to proceed?                                      │ 170 -  var
         ❯ 1. Yes                                                     │ 170 +  var
           2. No                                                      │     +IP

         Esc to cancel · Tab to amend                                 │
        """
        let p = try XCTUnwrap(PendingPrompt.parse(screen))
        XCTAssertEqual(p.question, "Do you want to proceed?")
        XCTAssertEqual(p.options.map(\.label), ["Yes", "No"])
        XCTAssertEqual(p.context, .init(
            title: "Bash command · from the fork agent",
            detail: ["Clone plugins repo and fetch PR heads"],
            command: "cd ~/magpie-wt/ && git clone -q https://github.com/a/plug plugins-rr && git log --oneline -1",
            notes: ["Dangerous rm operation not ruled out"]))
    }

    func testNoContextWithoutAPanel() throws {
        let p = try XCTUnwrap(PendingPrompt.parse("Pick one\n❯ 1. Red\n  2. Blue"))
        XCTAssertNil(p.context)
    }

    func testCursorFollowsTheMarker() throws {
        let moved = permission
            .replacingOccurrences(of: "❯ 1. Yes ", with: "  1. Yes ")
            .replacingOccurrences(of: "  3. No,", with: "❯ 3. No,")
        let p = try XCTUnwrap(PendingPrompt.parse(moved))
        XCTAssertEqual(p.cursor, 2)
        XCTAssertEqual(p.steps(to: 0), -2)
    }

    func testMultipleChoiceWithSubmit() throws {
        let screen = """
         ☐ Features
        Which features should ship?
        ❯ 1. [ ] Search
          2. [✔] Sync
          3. [ ] Type something
          Submit
        """
        let p = try XCTUnwrap(PendingPrompt.parse(screen))
        XCTAssertEqual(p.question, "Which features should ship?")
        XCTAssertEqual(p.options.map(\.label), ["Search", "Sync", "Type something"])
        XCTAssertEqual(p.options.map(\.checked), [false, true, false])
        XCTAssertEqual(p.submit?.label, "Submit")
        XCTAssertEqual(p.submit?.row, 3)
        XCTAssertTrue(p.isFreeText(2))
        XCTAssertFalse(p.isFreeText(0))
    }

    /// A changes panel beside the question runs into the Submit row.
    func testSubmitBesidePanel() throws {
        let screen = """
        Which can go?
          1. [ ] Mine                                                         New file not yet staged.
        ❯ 2. [✔] Runs                                                         ───────────────────
          3. [ ] Type something                                               bun (untracked)
             Submit                                                           ───────────────────
        ──────────────────────────────────────────────────────────────────── ───────────────────
          5. Chat about this                                                  New file not yet staged.
        """
        let p = try XCTUnwrap(PendingPrompt.parse(screen))
        XCTAssertEqual(p.submit?.label, "Submit")
        XCTAssertEqual(p.submit?.row, 3)
        XCTAssertEqual(p.cursor, 1)
    }

    func testSidePanelIsCutOff() throws {
        let screen = """
        Edit file                         │ src/a.ts
                                          │ - let a = 1
        Do you want to make this edit?    │ + let a = 2
        ❯ 1. Yes                          │
          2. Yes, allow all edits         │ 3. not an option
          3. No                           │
        """
        let p = try XCTUnwrap(PendingPrompt.parse(screen))
        XCTAssertEqual(p.question, "Do you want to make this edit?")
        XCTAssertEqual(p.options.map(\.label), ["Yes", "Yes, allow all edits", "No"])
    }

    /// Claude Code's /diff panel draws its edge down rows left blank, so on
    /// a mostly empty screen few rows have text left of it; it is still cut.
    func testDiffPanelBesideAnEmptyScreenIsCutOff() throws {
        let screen = """
                                                                    │1 file changed +1
                                                                    │
                                                                    │new.ts       (untracked)
                                                                    │──────────────────────
                                                                    │new.ts         [ ask ]
                                                                    │──────────────────────
                                                                    │New file not yet staged.
                                                                    │
                                                                    │
         Do you want to proceed?                                    │
         ❯ 1. Yes                                                   │bun
           2. No                                                    │
                                                                    │
         Esc to cancel                                              │
                                                                    │
                                                                    │
                                                                    │
                                                                    │
        """
        let p = try XCTUnwrap(PendingPrompt.parse(screen))
        XCTAssertEqual(p.question, "Do you want to proceed?")
        XCTAssertEqual(p.options.map(\.label), ["Yes", "No"])
    }

    // The transcript's words over the screen's.

    private func call(_ json: String) throws -> HerdrToolCall {
        try XCTUnwrap(JSONValue.parse(json).flatMap(HerdrToolCall.init))
    }

    func testQuestionTakesTheTranscriptsWords() throws {
        // A preview beside the choices runs into every row.
        let screen = """
         ←  ☐ Home screen  ☐ Dark mode  ✔ Submit  →

        In the mockup the iOS home screen is one continuous    Run `git add :/android
        conversation with Alma. How should the real app work?  counts.

        ❯ 1. Personal thread on top (Recommended)   ┌────────────────
          2. Restyle only                           │ In the mockup
          3. Fully replace                     s/AgentComposerField.kt
          4. Type something.                   Run `git
          5. Chat about this
        """
        let ask = try call("""
        {"id":"t1","name":"AskUserQuestion","done":false,"input":{"questions":[
          {"question":"Today the app opens on a list of threads. How should the real app work?","header":"Home screen",
           "options":[{"label":"Personal thread on top (Recommended)","description":"Pin it above the list"},
                      {"label":"Restyle only","description":"Keep the list"},
                      {"label":"Fully replace","description":"One conversation"}]},
          {"question":"Dark mode?","header":"Dark mode","options":[{"label":"Follow the system"},{"label":"Always dark"}]}]}}
        """)
        let raw = try XCTUnwrap(PendingPrompt.parse(screen))
        let p = raw.aligned(with: [ask])
        XCTAssertEqual(p.question, "Today the app opens on a list of threads. How should the real app work?")
        XCTAssertEqual(p.header, "Home screen")
        XCTAssertEqual(p.options.map(\.label), ["Personal thread on top (Recommended)", "Restyle only", "Fully replace", "Type something.", "Chat about this"])
        XCTAssertEqual(p.options.map(\.detail), ["Pin it above the list", "Keep the list", "One conversation", nil, nil])
        XCTAssertNil(p.context)
        XCTAssertEqual(p.cursor, 0)
        XCTAssertTrue(p.isFreeText(3))
        // The preview changes as the cursor moves; the question stays the same one.
        let moved = screen.replacingOccurrences(of: "❯ 1.", with: "  1.").replacingOccurrences(of: "  2. Restyle only   ", with: "❯ 2. Restyle only   ")
            .replacingOccurrences(of: "s/AgentComposerField.kt", with: "  something else here")
        let q = try XCTUnwrap(PendingPrompt.parse(moved)).aligned(with: [ask])
        XCTAssertEqual(q.cursor, 1)
        XCTAssertTrue(q.isSameQuestion(as: p))
    }

    func testTheNextQuestionMatchesItsChoices() throws {
        let screen = "Dark mode?\n❯ 1. Follow the system      x\n  2. Always dark     y\n  3. Type something."
        let ask = try call("""
        {"id":"t1","name":"AskUserQuestion","input":{"questions":[
          {"question":"Home?","header":"Home","options":[{"label":"A"},{"label":"B"}]},
          {"question":"Dark mode?","header":"Dark mode","options":[{"label":"Follow the system"},{"label":"Always dark"}]}]}}
        """)
        let p = try XCTUnwrap(PendingPrompt.parse(screen)).aligned(with: [ask])
        XCTAssertEqual(p.header, "Dark mode")
        XCTAssertEqual(p.options.map(\.label), ["Follow the system", "Always dark", "Type something."])
    }

    /// pi's ask_user_question (rpiv), which the phone left unseen (GitHub: alma-releases#566).
    func testPiQuestionTakesTheTranscriptsWords() throws {
        let screen = " 选哪个方案？\n ❯ 1. 方案甲\n   2. 方案乙\n\n ↑↓ navigate · enter to select · esc to cancel"
        let ask = try call(#"{"id":"t1","name":"ask_user_question","done":false,"input":{"questions":[{"question":"选哪个方案？","header":"方案","options":[{"label":"方案甲","description":"快"},"方案乙"]}]}}"#)
        let p = try XCTUnwrap(PendingPrompt.parse(screen)).aligned(with: [ask])
        XCTAssertEqual(p.header, "方案")
        XCTAssertEqual(p.options.map(\.label), ["方案甲", "方案乙"])
        XCTAssertEqual(p.options.map(\.detail), ["快", nil])
        XCTAssertEqual(p.cursor, 0)
    }

    func testUnrelatedCallLeavesTheScreen() throws {
        let ask = try call(#"{"id":"t1","name":"AskUserQuestion","input":{"questions":[{"question":"Q","options":[{"label":"Red"},{"label":"Green"}]}]}}"#)
        let raw = try XCTUnwrap(PendingPrompt.parse(permission))
        XCTAssertEqual(raw.aligned(with: [ask]), raw)
    }

    func testPermissionTakesTheWholeCommand() throws {
        let screen = """
        ──────────────────────────────────────────
         Bash command
         Clone it
        ╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌
         │ cd ~/magpie-wt/ && git clone -q https://gi   │ 170 -  var
         │ plugins-rr && git log      │ 171 +
        ╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌

         Do you want to proceed?
         ❯ 1. Yes
           2. No
        """
        let bash = try call(#"{"id":"t2","name":"Bash","input":{"command":"cd ~/magpie-wt/ && git clone -q https://github.com/a/plugins plugins-rr && git log --oneline -1","description":"Clone plugins repo"}}"#)
        let other = try call(#"{"id":"t3","name":"Bash","input":{"command":"ls -la"}}"#)
        let p = try XCTUnwrap(PendingPrompt.parse(screen)).aligned(with: [bash, other])
        XCTAssertEqual(p.context?.command, "cd ~/magpie-wt/ && git clone -q https://github.com/a/plugins plugins-rr && git log --oneline -1")
        XCTAssertEqual(p.context?.detail, ["Clone plugins repo"])
        XCTAssertEqual(p.context?.title, "Bash command")
    }

    /// Left padded out to Claude Code's main column, then the /diff
    /// panel's text, which newer versions draw by its background alone.
    private func bgRow(_ left: String, _ panel: String = "") -> String {
        panel.isEmpty ? left : left + String(repeating: " ", count: max(1, 88 - left.count)) + panel
    }

    // A subagent's permission beside a /diff panel with no edge: the
    // panel's rows ran into the title, command and notes.
    func testPanelWithNoEdgeIsCutOff() throws {
        let screen = [
            bgRow("✻ Waiting for 2 background agents to finish", "2 tests/generated (show)"),
            bgRow("", "38517.port (untracked)"),
            bgRow("", "agy_s.txt"),
            bgRow("", "autogroup-kinds/"),
            bgRow("", "devin/config.json"),
            bgRow(String(repeating: "─", count: 86), String(repeating: "─", count: 40)),
            bgRow(" Bash command · from the general-purpose agent", "New file not yet staged."),
            bgRow(" Run shell command", "Run `git add :/38517.port` to see line counts."),
            bgRow(String(repeating: "╌", count: 86), String(repeating: "─", count: 40)),
            bgRow(" │ cd ~/dev/wt/magpie-acct-weight && F=($(cat", "agy_s.txt (untracked)"),
            bgRow(" │ ../magpie-acct-weight-scratch/files.txt)); timeout 3000", "New file not yet staged."),
            bgRow(String(repeating: "╌", count: 86), String(repeating: "─", count: 40)),
            bgRow(" │ Dangerous rm operation not ruled out", "Run `git add :/autogroup-kinds/` to see line counts."),
            "",
            " Do you want to proceed?",
            " ❯ 1. Yes",
            "   2. No",
            "",
            " Esc to cancel · Tab to amend",
        ].joined(separator: "\n")
        let p = try XCTUnwrap(PendingPrompt.parse(screen))
        XCTAssertEqual(p.question, "Do you want to proceed?")
        XCTAssertEqual(p.options.map(\.label), ["Yes", "No"])
        XCTAssertEqual(p.context?.title, "Bash command · from the general-purpose agent")
        XCTAssertEqual(p.context?.detail, ["Run shell command"])
        XCTAssertEqual(p.context?.command, "cd ~/dev/wt/magpie-acct-weight && F=($(cat ../magpie-acct-weight-scratch/files.txt)); timeout 3000")
        XCTAssertEqual(p.context?.notes, ["Dangerous rm operation not ruled out"])
        // The subagent's transcript has it whole.
        let whole = "cd ~/dev/wt/magpie-acct-weight && F=($(cat ../magpie-acct-weight-scratch/files.txt)); timeout 3000 mac-run node --test $F"
        let bash = try call(#"{"id":"s1","name":"Bash","input":{"command":"\#(whole)"}}"#)
        XCTAssertEqual(p.aligned(with: [bash]).context?.command, whole)
    }

    func testNoPanelInProse() {
        let rows = (0..<12).map { String(repeating: "word ", count: 10 + $0 % 5) + "end of a line that wraps somewhere" }
        XCTAssertNil(PendingPrompt.panelColumn(rows))
    }

    func testNoPrompt() {
        XCTAssertNil(PendingPrompt.parse("$ ls\nREADME.md\n1. only one item"))
    }

    // A tap answers only the question it was made on.

    func testSameQuestionIgnoresTheCursor() throws {
        let a = try XCTUnwrap(PendingPrompt.parse(permission))
        let b = try XCTUnwrap(PendingPrompt.parse(permission.replacingOccurrences(of: "❯ 1. Yes ", with: "  1. Yes ")
            .replacingOccurrences(of: "  2. Yes,", with: "❯ 2. Yes,")))
        XCTAssertNotEqual(a, b)
        XCTAssertTrue(a.isSameQuestion(as: b))
    }

    func testAnotherQuestionIsNotTheSame() throws {
        let a = try XCTUnwrap(PendingPrompt.parse(permission))
        let b = try XCTUnwrap(PendingPrompt.parse(permission.replacingOccurrences(of: "rm commands", with: "git commands")))
        XCTAssertFalse(a.isSameQuestion(as: b))
        let c = try XCTUnwrap(PendingPrompt.parse(permission.replacingOccurrences(of: "Do you want to proceed?", with: "Do you want to create x?")))
        XCTAssertFalse(a.isSameQuestion(as: c))
    }

    func testATickedBoxIsAnotherState() throws {
        let screen = "Pick\n❯ 1. [ ] A\n  2. [ ] B\n  Submit"
        let a = try XCTUnwrap(PendingPrompt.parse(screen))
        let b = try XCTUnwrap(PendingPrompt.parse(screen.replacingOccurrences(of: "[ ] A", with: "[✔] A")))
        XCTAssertFalse(a.isSameQuestion(as: b))
    }

    // Allow / Deny on a notification.

    func testNotificationKeys() throws {
        let seen = try XCTUnwrap(PendingPrompt.parse(permission))
        XCTAssertEqual(AgentsModel.notificationKeys(allow: true, seen: seen, now: seen), ["enter"])
        XCTAssertEqual(AgentsModel.notificationKeys(allow: false, seen: seen, now: seen), ["down", "down", "enter"])
        // The cursor moved on the Mac: the keys follow it.
        let moved = try XCTUnwrap(PendingPrompt.parse(permission.replacingOccurrences(of: "❯ 1. Yes ", with: "  1. Yes ")
            .replacingOccurrences(of: "  3. No,", with: "❯ 3. No,")))
        XCTAssertEqual(AgentsModel.notificationKeys(allow: true, seen: seen, now: moved), ["up", "up", "enter"])
    }

    func testNotificationKeysOnlyForTheSameQuestion() throws {
        let seen = try XCTUnwrap(PendingPrompt.parse(permission))
        let other = try XCTUnwrap(PendingPrompt.parse(permission.replacingOccurrences(of: "rm -rf build", with: "rm -rf /").replacingOccurrences(of: "rm commands", with: "git commands")))
        XCTAssertNil(AgentsModel.notificationKeys(allow: true, seen: seen, now: other))
    }
}

final class ClaudeSuggestionTests: XCTestCase {
    func testDimTextOnAnEmptyPrompt() {
        let screen = "some output\r\n────\r\n❯ \u{1B}[2mrun the tests\u{1B}[0m\r\n────\r\n"
        XCTAssertEqual(ClaudeSuggestion.parse(ansi: screen), "run the tests")
    }

    func testTypedTextIsNoSuggestion() {
        XCTAssertNil(ClaudeSuggestion.parse(ansi: "❯ hello there\r\n"))
    }

    func testNoPromptLine() {
        XCTAssertNil(ClaudeSuggestion.parse(ansi: "just output\n"))
    }
}

/// Stopped before it answers, Claude Code puts the prompt back in its
/// input box; the phone takes it from there (rows as Claude Code 2.1 draws them).
final class ClaudeInputTests: XCTestCase {
    private let rule = "\u{1B}[38;5;244m────────────────────\u{1B}[39m"
    private let status = "  \u{1B}[38;5;39mOpus\u{1B}[38;5;246m \u{1B}[2m│\u{1B}[0m 22%"

    private func screen(_ box: [String]) -> String {
        (["\u{1B}[38;5;246m\u{1B}[48;5;237m❯ \u{1B}[38;5;231mearlier message\u{1B}[39m", "⏺ An answer.", rule] + box + [rule, status]).joined(separator: "\r\n")
    }

    func testRestoredPrompt() {
        let s = screen(["\u{1B}[39m❯ alpha message one"])
        XCTAssertEqual(ClaudeInput.typedRows(ansi: s), ["alpha message one"])
    }

    func testRestoredLinesAndADrawnCursor() {
        let s = screen(["\u{1B}[39m❯ gamma line one", "  gamma line two\u{1B}[7m \u{1B}[27m"])
        XCTAssertEqual(ClaudeInput.typedRows(ansi: s), ["gamma line one", "gamma line two"])
    }

    func testEmptyBoxAndDimTextAreNothing() {
        XCTAssertNil(ClaudeInput.typedRows(ansi: screen(["\u{1B}[38;5;246m❯ \u{1B}[39m"])))
        XCTAssertNil(ClaudeInput.typedRows(ansi: screen(["❯ \u{1B}[2mrun the tests\u{1B}[0m"])))
        // The cursor sits on the placeholder's first letter.
        XCTAssertNil(ClaudeInput.typedRows(ansi: screen(["❯ \u{1B}[7mT\u{1B}[0;2mry \"fix lint errors\"\u{1B}[0m"])))
    }

    func testA256ColourIsNotDim() {
        // 38;5;2 is green, not SGR 2.
        XCTAssertEqual(ClaudeInput.typedRows(ansi: screen(["❯ \u{1B}[38;5;2mgreen words\u{1B}[39m"])), ["green words"])
    }

    func testNoBoxUnderTheLastPromptLine() {
        XCTAssertNil(ClaudeInput.typedRows(ansi: "❯ hello there\r\nsome output\r\n"))
    }

    func testRestoredAsSentWhenTheTerminalWrappedIt() {
        let sent = ["older", "a long message that the terminal wrapped onto two rows"]
        XCTAssertEqual(ClaudeInput.restored(["a long message that the terminal", "wrapped onto two rows"], sent: sent), sent[1])
    }

    func testQueuedPromptsComeBackOnTheirOwnLines() {
        XCTAssertEqual(ClaudeInput.restored(["queued two", "queued three"], sent: ["first", "queued two", "queued three"]),
                       "queued two\nqueued three")
    }

    func testUnknownTextComesBackAsDrawn() {
        XCTAssertEqual(ClaudeInput.restored(["typed on the Mac", "second row"], sent: ["something else"]),
                       "typed on the Mac\nsecond row")
    }
}

@MainActor
final class AgentListMoveTests: XCTestCase {
    private func move(_ id: String, to offset: Int, in items: [String], group: Set<String>? = nil) -> [String] {
        AgentsModel.moving(id, to: offset, in: items, id: { $0 }, inGroup: { group?.contains($0) ?? true })
    }

    func testDownCountsBeforeRemoval() {
        // A list's onMove offset: "before the item now at index 3".
        XCTAssertEqual(move("a", to: 3, in: ["a", "b", "c", "d"]), ["b", "c", "a", "d"])
        XCTAssertEqual(move("a", to: 4, in: ["a", "b", "c", "d"]), ["b", "c", "d", "a"])
    }

    func testUp() {
        XCTAssertEqual(move("d", to: 0, in: ["a", "b", "c", "d"]), ["d", "a", "b", "c"])
    }

    func testOnlyTheGroupMoves() {
        // Tabs of one workspace interleaved with another's keep their slots.
        let items = ["a1", "b1", "a2", "b2", "a3"]
        XCTAssertEqual(move("a3", to: 0, in: items, group: ["a1", "a2", "a3"]), ["a3", "b1", "a1", "b2", "a2"])
    }

    func testUnknownIdChangesNothing() {
        XCTAssertEqual(move("z", to: 0, in: ["a", "b"]), ["a", "b"])
    }
}

final class AgentStartTests: XCTestCase {
    func testFallsBackOnlyWithoutTheMethod() {
        XCTAssertTrue(AgentsModel.lacksMethod(AgentError(message: "invalid request: unknown variant `agent.start`, expected one of `ping`")))
        XCTAssertTrue(AgentsModel.lacksMethod(AgentError(message: "agent.start is not available from the phone")))
        // A start that timed out may already have typed the command.
        XCTAssertFalse(AgentsModel.lacksMethod(AgentError(message: "agent did not become ready")))
        XCTAssertTrue(AgentsModel.shellNotReady(AgentError(message: "agent target pane w2:pK is not an available shell")))
        XCTAssertFalse(AgentsModel.shellNotReady(AgentError(message: "agent did not become ready")))
        XCTAssertTrue(AgentsModel.notReady(AgentError(message: "agent w2:pT is not an active named agent")))
    }
}

final class AgentCacheTests: XCTestCase {
    func testRoundTripAndPrune() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: dir) }
        let cache = AgentCache(dir: dir)
        XCTAssertNil(cache.snapshot())
        cache.save(snapshot: ["version": "1"])
        cache.save(chat: ["start": 0, "end": 10, "items": []], pane: "w1:p1")
        cache.save(chat: ["start": 0, "end": 5, "items": []], pane: "w1:p2")
        try await settle { cache.chat("w1:p2") != nil }
        XCTAssertEqual(cache.snapshot()?["version"]?.string, "1")
        XCTAssertEqual(HerdrChatPage(cache.chat("w1:p1"))?.end, 10)
        cache.prune(keeping: ["w1:p1"])
        try await settle { cache.chat("w1:p2") == nil }
        XCTAssertNotNil(cache.chat("w1:p1"))
    }

    /// Writes go out on a background queue.
    private func settle(_ done: () -> Bool) async throws {
        for _ in 0..<50 where !done() { try await Task.sleep(for: .milliseconds(20)) }
        XCTAssertTrue(done())
    }
}

final class AgentStatusLineTests: XCTestCase {
    func testSidePanelAndNarrowPane() {
        let screen = """
        · Beaming… (3m 12s · ↓ 911 tok                                │6 files changed
          ⎿  Tip: run /remote-control                                  │electron-builder.yml +4

        ────────────────────────────────────────────────────────────────│──────────
        ❯                                                               │…on-builder.yml
        """
        XCTAssertEqual(AgentStatusLine.parse(screen)?.text, "Beaming…")
    }

    func testClaudeSpinner() {
        let screen = """
          ⎿  $ ls
        \u{20}
        ✽ Beaming… (45s · ↓ 3.1k tokens · thought for 2s)
          ⎿ \u{a0}Tip: Control this session from the Claude mobile app
        \u{20}
        ────────────────────────────────
        ❯
        ────────────────────────────────
          Opus 5.5 │ alma (main*)
        """
        XCTAssertEqual(AgentStatusLine.parse(screen)?.text, "Beaming…")
    }

    func testWaitingForAgentsWithTextInTheBox() {
        let screen = "Next scan is at about 21:55.\r\n\r\n* Waiting for 3 background agents to finish\r\n\r\n────\r\n❯ 继续\r\n────\r\n  current ●●○○ 20%"
        XCTAssertEqual(AgentStatusLine.parse(screen)?.text, "Waiting for 3 background agents to finish")
    }

    func testDropsCellsOfEarlierFramesOnTheSpinnerRow() {
        let line = AgentStatusLine.parse("✻ Whatchamacalliting… (4s · ↓ 145 tokens)                    22985   else {\n\n────\n❯ \n────")
        XCTAssertEqual(line?.text, "Whatchamacalliting…")
        XCTAssertEqual(line?.elapsed, 4)
        XCTAssertEqual(AgentStatusLine.parse("* Waiting for 3 background agents to finish      if (x) {\n\n────\n❯ \n────")?.text, "Waiting for 3 background agents to finish")
    }

    func testCountersAndLiveness() {
        let compacting = AgentStatusLine.parse("✳ Compacting conversation… (1m 40s · ↓ 2.6k tokens)\n\n────\n❯ \n────")
        XCTAssertEqual(compacting, AgentStatusLine(text: "Compacting conversation…", elapsed: 100, live: true))
        XCTAssertEqual(AgentStatusLine.parse("✻ Running PreCompact hooks… (running PreCompact hook · 0s)\n\n────\n❯ \n────")?.live, true)
        XCTAssertEqual(AgentStatusLine.parse("✻ Sautéed for 2s · done 11:01 PM\n\n────\n❯ \n────")?.live, false)
    }

    func testBoxDrawingOnTheSpinnerRow() {
        let screen = "✻ Onioning… (22s · ↓ 767 tokens)      ╭──────────\n\n────\n❯ \n────"
        XCTAssertEqual(AgentStatusLine.parse(screen), AgentStatusLine(text: "Onioning…", elapsed: 22, live: true))
        XCTAssertEqual(AgentStatusLine.parse("✻ Onioning… (22s · ↓ 767 tokens) ────────\n\n────\n❯ \n────")?.text, "Onioning…")
    }

    func testCodex() {
        XCTAssertEqual(AgentStatusLine.parse("• Ran ls\n\n• Working (12s • esc to interrupt)\n\n› Ask Codex")?.text, "Working")
        XCTAssertNil(AgentStatusLine.parse("• Ran ls\n\n› Ask Codex"))
    }

    func testNoSpinner() {
        XCTAssertNil(AgentStatusLine.parse("⏺ Done.\n\n────\n❯\n────"))
        XCTAssertNil(AgentStatusLine.parse("plain shell $"))
    }
}

final class HerdrPaneChatTests: XCTestCase {
    private func pane(_ extra: String) -> HerdrPane? {
        HerdrPane(JSONValue.parse(#"{"pane_id":"w1:p1","workspace_id":"w1","tab_id":"w1:t1""# + extra + "}")!)
    }

    /// A new Codex tab names no session until its first message; it opens
    /// on the chat all the same, so that message can be sent from there.
    func testNewCodexOpensChat() {
        let fresh = pane(#","agent":"codex""#)
        XCTAssertEqual(fresh?.hasChat, false)
        XCTAssertEqual(fresh?.opensInChat, true)
        XCTAssertEqual(pane(#","agent":"codex","agent_session":{"agent":"codex","kind":"id","value":"x"}"#)?.opensInChat, true)
        XCTAssertEqual(pane("")?.opensInChat, false)
        XCTAssertEqual(pane(#","agent":"gemini""#)?.opensInChat, false)
    }

    /// An agy pane opens on its chat: the Mac names its conversation from
    /// the lock agy holds. It has no resume the Mac can restart it with.
    func testAgyOpensChat() {
        XCTAssertEqual(pane(#","agent":"agy""#)?.opensInChat, true)
        let named = pane(#","agent":"agy","agent_session":{"agent":"agy","kind":"id","value":"7b4b53b1-0bb4-4391-b86e-680cea68e587"}"#)
        XCTAssertEqual(named?.hasChat, true)
        XCTAssertEqual(named?.canRestart, false)
        XCTAssertEqual(named?.agentName, "Antigravity")
    }

    /// omp (oh-my-pi) is in the new-tab menu and opens on its chat: the Mac
    /// gives its session out as pi's, restarts it with `omp --resume`, and
    /// still calls it omp.
    func testOmpOpensChat() {
        XCTAssertTrue(AgentKind.allCases.contains(.omp))
        XCTAssertEqual(AgentKind.omp.image, "AgentPi")
        XCTAssertEqual(pane(#","agent":"omp""#)?.opensInChat, true)
        let named = pane(#","agent":"omp","agent_session":{"agent":"pi","kind":"path","value":"/Users/u/.omp/agent/sessions/x.jsonl"}"#)
        XCTAssertEqual(named?.hasChat, true)
        XCTAssertEqual(named?.canRestart, true)
        XCTAssertEqual(named?.agentName, "omp")
        XCTAssertEqual(named?.commandShowsOnScreen("/model"), true)
    }
}

/// agy prints a refused turn only on its screen; the chat reads it there.
final class ScreenFailureTests: XCTestCase {
    private let rule = String(repeating: "─", count: 60)

    private func screen(_ body: [String]) -> String {
        (["      ▄▀▀▄        Antigravity CLI 1.5.10", "     ▀▀▀▀▀▀       Gemini 3.8 Flash (High)", rule] + body
            + [rule, ">", rule, "? for shortcuts                       auto · Gemini 3.8 Flash · high"]).joined(separator: "\n")
    }

    func testTheWarningAfterTheMessageSent() {
        let s = screen([
            "> 测试一下",
            "⚠ This service has been disabled in this account for violation of Terms of Service. Please submit an appeal to continue using this product.",
            "Error ID: 19fb867c-c336-456b-b6cd-69ba8552f134-1",
        ])
        let f = ScreenFailure.parse(s)
        XCTAssertEqual(f?.message, "This service has been disabled in this account for violation of Terms of Service. Please submit an appeal to continue using this product.")
        XCTAssertEqual(f?.errorID, "19fb867c-c336-456b-b6cd-69ba8552f134-1")
    }

    func testAWrappedWarningAndMessage() {
        let s = screen([
            "> a long message that wraps",
            "  onto a second row",
            "",
            "⚠ This service has been disabled in this",
            "account for violation of Terms of Service.",
            "Error ID: abc-1",
        ])
        XCTAssertEqual(ScreenFailure.parse(s)?.message, "This service has been disabled in this account for violation of Terms of Service.")
    }

    func testAReplyIsNoFailure() {
        XCTAssertNil(ScreenFailure.parse(screen(["> 测试一下", "", "Hello! How can I help?"])))
        XCTAssertNil(ScreenFailure.parse(screen(["> hi", "⚠ quota low", "", "Here you go."])), "the agent went on after it")
        XCTAssertNil(ScreenFailure.parse(screen([])), "nothing sent yet")
    }
}
