import XCTest

/// An agent's terminal screen takes typing straight into the pane, the way
/// a terminal app does: no field of its own, the keyboard stays up through
/// Return and scrolling, and the strip's first key puts it away. The stand-in
/// Mac (ALMA_DEV_SCREEN=herdr) echoes what reaches the pane as "❯ …" and
/// "sent: …" lines. Screenshots go to DESIGN_SHOTS_DIR when it is set.
final class HerdrScreenTypingUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }

    private func shot(_ name: String) {
        guard let dir else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("typing-\(name).png"))
    }

    private func screenShows(_ app: XCUIApplication, _ text: String, timeout: TimeInterval = 8) -> Bool {
        app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", text)).firstMatch
            .waitForExistence(timeout: timeout)
    }

    func testTypingGoesStraightToThePane() throws {
        let app = XCUIApplication()
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p1"]
        app.launch()
        let toScreen = app.buttons["Show screen"].firstMatch
        XCTAssertTrue(toScreen.waitForExistence(timeout: 30))
        toScreen.tap()
        XCTAssertTrue(screenShows(app, "Do you want to proceed?", timeout: 15))

        // Arriving on the screen brings the keyboard up, with no field.
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5))
        XCTAssertFalse(app.textFields["Type a command"].exists)
        shot("1-arrived")

        // Each keystroke reaches the pane as typed, before any Return.
        app.typeText("ls -la")
        XCTAssertTrue(screenShows(app, "❯ ls -la"))
        app.typeText(XCUIKeyboardKey.delete.rawValue + XCUIKeyboardKey.delete.rawValue + "h")
        XCTAssertTrue(screenShows(app, "❯ ls -h"))
        // The terminal's cursor sits after what was typed (a figure space
        // drawn as a block where there is no character).
        XCTAssertTrue(screenShows(app, "❯ ls -h\u{2007}"))
        shot("2-typed")

        // Return sends it and the keyboard stays up for the next command.
        app.typeText("\n")
        XCTAssertTrue(screenShows(app, "sent: ls -h"))
        XCTAssertTrue(app.keyboards.firstMatch.exists)
        app.typeText("pwd")
        XCTAssertTrue(screenShows(app, "❯ pwd"))

        // Reading back up keeps the keyboard.
        let screen = app.scrollViews.firstMatch
        screen.swipeDown()
        screen.swipeUp()
        XCTAssertTrue(app.keyboards.firstMatch.exists)

        // A strip key takes what was typed first, then goes.
        app.buttons["esc"].firstMatch.tap()
        XCTAssertTrue(screenShows(app, "sent: <esc>"))
        XCTAssertTrue(screenShows(app, "❯ pwd"))
        shot("3-after-keys")

        // The strip's first key puts the keyboard away, and the strip goes
        // with it; a tap brings both back.
        app.buttons["Hide keyboard"].firstMatch.tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForNonExistence(timeout: 5))
        XCTAssertTrue(app.buttons["Show keyboard"].firstMatch.exists)
        XCTAssertFalse(app.buttons["esc"].firstMatch.exists)
        shot("4-keyboard-away")
        screen.tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5))
        XCTAssertTrue(app.buttons["esc"].firstMatch.waitForExistence(timeout: 3))
        app.typeText(" -L")
        XCTAssertTrue(screenShows(app, "❯ pwd -L"))
        shot("5-back")

        // A symbol key types its symbol, and Backspace takes it back.
        // The symbols sit past the keys; the strip scrolls to them.
        let pipe = app.buttons["|"].firstMatch
        let window = app.windows.firstMatch.frame
        let stripY = app.buttons["esc"].firstMatch.frame.midY
        func dragStrip(_ dx: CGFloat) {
            let origin = app.coordinate(withNormalizedOffset: .zero)
            origin.withOffset(CGVector(dx: window.midX - dx / 2, dy: stripY))
                .press(forDuration: 0.05, thenDragTo: origin.withOffset(CGVector(dx: window.midX + dx / 2, dy: stripY)))
        }
        for _ in 0..<4 where !window.contains(pipe.frame) { dragStrip(-260) }
        pipe.tap()
        XCTAssertTrue(screenShows(app, "❯ pwd -L|"))
        app.typeText(XCUIKeyboardKey.delete.rawValue)
        XCTAssertTrue(app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "❯ pwd -L|"))
            .firstMatch.waitForNonExistence(timeout: 8))

        // ⌃ tapped twice stays held: every letter is a chord until it is
        // tapped off.
        let ctrl = app.buttons["Control"].firstMatch
        for _ in 0..<4 where !window.contains(ctrl.frame) { dragStrip(260) }
        ctrl.doubleTap()
        XCTAssertEqual(ctrl.value as? String, "Locked")
        app.typeText("c")
        XCTAssertTrue(screenShows(app, "<ctrl+c>"))
        app.typeText("d")
        XCTAssertTrue(screenShows(app, "<ctrl+d>"))
        shot("6-ctrl-locked")
        ctrl.tap()
        XCTAssertEqual(ctrl.value as? String, "Off")

        // A tap on the screen with the keyboard up puts it away.
        screen.tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForNonExistence(timeout: 5))
        shot("7-full-screen")
    }
}
