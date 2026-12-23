import XCTest

/// Typing in a pane's screen, then going back to its chat: the chat's
/// composer must stand over the keyboard (X: @Simonli0618).
final class AgentKeyboardAfterScreenUITests: XCTestCase {
    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }

    private func shot(_ name: String) {
        guard let dir else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    private func report(_ app: XCUIApplication, _ label: String, _ field: XCUIElement? = nil) -> CGFloat {
        let composer = field ?? app.textViews.firstMatch
        let keyboard = app.keyboards.firstMatch
        guard composer.exists else {
            print("KBCHECK \(label) composer=none keyboard=\(keyboard.exists ? keyboard.frame : .zero)")
            return -999
        }
        print("KBCHECK \(label) composer=\(composer.frame) keyboard=\(keyboard.exists ? keyboard.frame : .zero)")
        return keyboard.exists ? composer.frame.maxY - keyboard.frame.minY : -999
    }

    /// A thread's composer sits under the hold-to-talk zone until focused:
    /// tap its placeholder, then the field is there.
    private func focusComposer(_ app: XCUIApplication) {
        let placeholder = app.descendants(matching: .any).matching(NSPredicate(format: "identifier == 'composerPlaceholder' OR label == 'Hold to talk'")).firstMatch
        XCTAssertTrue(placeholder.waitForExistence(timeout: 30) || app.textViews.firstMatch.exists)
        sleep(2)
        if placeholder.exists { placeholder.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).tap() } else { app.textViews.firstMatch.tap() }
        sleep(2)
    }

    private func press(_ app: XCUIApplication, _ label: String) {
        let button = app.descendants(matching: .any).matching(NSPredicate(format: "label == %@ OR identifier == %@", label, label)).firstMatch
        if !button.waitForExistence(timeout: 5) { print("TREE\n\(app.debugDescription)") }
        button.tap()
    }

    /// The view switch: in the bar where there's room, else under More (its
    /// menu says "Show Screen"). A Duo's short bar puts More itself in the
    /// system's overflow menu, so there it is pressed twice.
    private func switchView(_ app: XCUIApplication, _ label: String) {
        let item = app.buttons.matching(NSPredicate(format: "label ==[c] %@", label)).firstMatch
        if !item.exists { press(app, "More") }
        let nested = app.collectionViews.buttons["More"].firstMatch
        if !item.waitForExistence(timeout: 2), nested.exists { nested.tap() }
        if !item.waitForExistence(timeout: 5) { print("TREE\n\(app.debugDescription)") }
        item.tap()
    }

    func testComposerClearsKeyboardAfterTypingOnScreen() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p3"]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        XCTAssertTrue(app.textViews.firstMatch.waitForExistence(timeout: 30))
        sleep(2)

        // The chat alone first: the composer over the keyboard.
        app.textViews.firstMatch.tap()
        sleep(2)
        app.textViews.firstMatch.typeText("hi")
        sleep(1)
        let before = report(app, "chat-only")
        shot("kb-1-chat")
        switchView(app, "Show screen")
        sleep(3)
        let keys = app.textFields["agentScreen.keys"]
        if !app.keyboards.firstMatch.exists { press(app, "Show keyboard"); sleep(1) }
        keys.typeText("ls")
        sleep(1)
        shot("kb-2-screen")
        switchView(app, "Show chat")
        sleep(3)
        shot("kb-3-back")
        app.textViews.firstMatch.tap()
        sleep(2)
        app.textViews.firstMatch.typeText("x")
        sleep(1)
        let after = report(app, "after-screen")
        shot("kb-4-typing")
        XCTAssertLessThanOrEqual(before, 0, "composer under the keyboard before the screen")
        XCTAssertLessThanOrEqual(after, 0, "composer under the keyboard after the screen")
    }

    /// The folder's Terminal (a sheet), typed in, then closed: the chat's
    /// composer stands over the keyboard. KB_PINYIN=1 types with Pinyin.
    func testComposerClearsKeyboardAfterDockTerminal() throws {
        let app = XCUIApplication()
        var env = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p3", "ALMA_DEV_DOCK": "terminal"]
        env["ALMA_DEV_HERDR_REPLY"] = ProcessInfo.processInfo.environment["KB_REPLY"]
        app.launchEnvironment = env
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        if ProcessInfo.processInfo.environment["KB_PINYIN"] == "1" {
            app.launchArguments += ["-AppleKeyboards", "(\"zh_Hans-Pinyin@sw=Pinyin10-Simplified;hw=US\")"]
        }
        app.launch()
        XCTAssertTrue(app.staticTexts["Terminal 1"].firstMatch.waitForExistence(timeout: 30))
        sleep(3)
        shot("d-1-terminal")
        // Into the terminal: a tap on its grid brings the keyboard.
        let window = app.windows.firstMatch
        window.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.45)).tap()
        sleep(2)
        print("KBCHECK terminal-kb keyboard=\(app.keyboards.firstMatch.exists ? app.keyboards.firstMatch.frame : .zero)")
        if app.keyboards.firstMatch.exists { app.typeText(ProcessInfo.processInfo.environment["KB_PINYIN"] == "1" ? "pao" : "ls") }
        sleep(1)
        shot("d-2-typed")
        switch ProcessInfo.processInfo.environment["KB_CLOSE"] {
        case "swipe":
            // The sheet pulled down by its top, the keyboard still up.
            let top = window.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.12))
            top.press(forDuration: 0.05, thenDragTo: window.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.95)))
        case "kbswipe":
            // The keyboard dragged away over the terminal, then Done.
            let grid = window.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.4))
            grid.press(forDuration: 0.05, thenDragTo: window.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.98)))
            sleep(2)
            shot("d-2b-kbswiped")
            app.buttons["Done"].firstMatch.tap()
        default:
            app.buttons["Done"].firstMatch.tap()
        }
        sleep(3)
        shot("d-3-closed")
        print("KBCHECK after-close keyboard=\(app.keyboards.firstMatch.exists ? app.keyboards.firstMatch.frame : .zero)")
        XCTAssertTrue(app.textViews.firstMatch.waitForExistence(timeout: 10))
        app.textViews.firstMatch.tap()
        sleep(2)
        app.textViews.firstMatch.typeText("hi")
        sleep(1)
        let gap = report(app, "after-dock")
        shot("d-4-typing")
        XCTAssertLessThanOrEqual(gap, 0, "composer under the keyboard after the terminal")
    }

    /// The composer over the keyboard with a very tall message in the chat
    /// and the finger's water stirred while typing (X: @Simonli0618: a
    /// pasted terminal output drew as streaks and the keyboard covered
    /// the composer).
    func testComposerOverTallMessage() throws {
        let env = ProcessInfo.processInfo.environment
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_THREADS_OPEN": "c2",
                                 "ALMA_DEV_THREADS_TALL": env["KB_TALL"] ?? "150"]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        // Under a message this tall the composer's placeholder is not
        // reliably in the tree: tap where the composer stands.
        sleep(8)
        shot("k-0-open")
        app.windows.firstMatch.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.935)).tap()
        sleep(2)
        let field = app.textViews.firstMatch
        app.typeText("hi")
        sleep(1)
        let first = report(app, "tall-typing", field)
        shot("k-1-typing")
        // Up the conversation and back, with the keyboard up.
        let window = app.windows.firstMatch
        for _ in 0..<2 {
            window.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.2)).press(forDuration: 0.05, thenDragTo: window.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)))
            usleep(400_000)
        }
        sleep(1)
        let stirred = report(app, "tall-stirred", field)
        shot("k-2-stirred")
        app.typeText("\n")
        sleep(3)
        let sent = report(app, "tall-sent", field)
        shot("k-3-sent")
        XCTAssertLessThanOrEqual(first, 0)
        XCTAssertLessThanOrEqual(stirred, 0)
        XCTAssertLessThanOrEqual(sent, 0)
    }

    /// A very tall message (a terminal's output pasted in) with the finger's
    /// water running over it: shots to look for streaks under its text.
    /// KB_TALL=<lines>, KB_TALL_REPLY=1 for a reply's paragraph instead.
    func testTallMessageUnderWater() throws {
        let env = ProcessInfo.processInfo.environment
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_THREADS_OPEN": "c2",
                                 "ALMA_DEV_THREADS_TALL": env["KB_TALL"] ?? "150", "ALMA_DEV_THREADS_TALL_REPLY": env["KB_TALL_REPLY"] ?? "0",
                                 "ALMA_DEV_TOUCH_RIPPLE": "1.5"]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        // KB_PLAIN=1: the water off, to tell its effect from the rest.
        if env["KB_PLAIN"] == "1" { app.launchArguments += ["-chat.water", "NO"] }
        app.launch()
        XCTAssertTrue(app.windows.firstMatch.waitForExistence(timeout: 30))
        sleep(5)
        for n in 0..<6 {
            shot("t-\(n)")
            usleep(250_000)
        }
        // Up the conversation, into the tall message's middle and top.
        let window = app.windows.firstMatch
        for k in 0..<4 {
            window.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3)).press(forDuration: 0.05, thenDragTo: window.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.75)))
            usleep(600_000)
            shot("t-up\(k)")
        }
    }
}
