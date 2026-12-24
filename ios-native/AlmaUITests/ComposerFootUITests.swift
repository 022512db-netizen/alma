import XCTest

/// Where a chat's composer ends at the window's foot (BottomLine). On a
/// folded iPhone Duo the system stands Alma | herdr | Remote Desktop in the
/// rail beside the page, its foot 24pt off the screen's edge, inside the
/// home indicator's band; the composer rested over the band, 18pt higher
/// (10 in Alma's own chats). It ends on the rail's line now. Beside an
/// iPad's sidebar it ends 16pt off, on the search field's line; a phone
/// held upright has nothing beside it and stays over the band. Its lowest
/// points take a tap in each, and it keeps its 8pt on the keyboard. Shots
/// go to DESIGN_SHOTS_DIR.
final class ComposerFootUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private func shot(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    /// A software keyboard on screen. With a hardware one attached an iPad
    /// keeps its keyboard element, folded away under the window's foot.
    private func up(_ app: XCUIApplication) -> Bool {
        let keyboard = app.keyboards.firstMatch
        return keyboard.exists && keyboard.frame.height > 100 && keyboard.frame.minY < app.windows.firstMatch.frame.maxY - 100
    }

    /// `upright`: from the card's lower edge to the window's on a phone
    /// with nothing beside the page.
    private func check(_ name: String, _ env: [String: String], tabs: Bool, upright: CGFloat) {
        let app = XCUIApplication()
        app.launchEnvironment = env.merging(["ALMA_DEV_NO_SAFE_MODE": "1"]) { a, _ in a }
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-appearance", "dark", "-chat.water", "NO"]
        app.launch()
        let attach = app.buttons["Attach"].firstMatch
        XCTAssertTrue(attach.waitForExistence(timeout: 40), "\(name): no composer")
        sleep(3)
        if up(app) {
            // A new chat opens with the keyboard up. An iPad's keyboard has
            // its own key for this, and the composer no button.
            let hide = app.buttons["agentHideKeyboard"].firstMatch
            let key = app.keyboards.buttons.matching(NSPredicate(format: "label CONTAINS[c] 'hide keyboard'")).firstMatch
            if hide.exists { hide.tap() } else if key.exists { key.tap() }
            sleep(3)
            XCTAssertFalse(up(app), "\(name): the keyboard stayed")
        }
        let window = app.windows.firstMatch.frame
        let wide = window.width > 520
        // A Duo's rail holds the page's own buttons too, tabs or not.
        let rail = !wide && app.buttons.allElementsBoundByIndex.contains {
            $0.exists && $0.frame.width > 10 && $0.frame.minX >= window.maxX - 90 && $0.frame.minY > 150 && $0.frame.maxY < window.maxY - 300
        } && attach.frame.width > 0 && window.height < 700
        if rail, tabs { XCTAssertTrue(app.sideTab("Remote Desktop").exists, "\(name): no tabs in the rail") }

        // +'s hit area hangs 1pt under the row it is in, 8pt inside the card.
        func foot() -> CGFloat { attach.frame.maxY - 1 + 8 }
        let line: CGFloat = rail ? 24 : wide ? 16 : upright
        print("COMPOSERFOOT \(name) window=\(window) rail=\(rail) attach=\(attach.frame) off=\(window.maxY - foot()) line=\(line)")
        shot("foot-\(name)")
        XCTAssertEqual(window.maxY - foot(), line, accuracy: 1, "\(name): the composer is off its line")

        // Its lowest point still takes a tap, clear of the row's buttons (on
        // an iPad the model's is 180pt in). An iPad with a hardware keyboard
        // shows no software one: there the field's focus is the answer. A new
        // chat's field may keep the focus it opened with there, and then
        // this proves nothing (`focused before=true`).
        let field = app.textViews.matching(NSPredicate(format: "hasKeyboardFocus == true")).firstMatch
        if field.exists {
            app.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: window.midX, dy: window.midY)).tap()
            sleep(1)
        }
        let before = field.exists
        let x = wide ? window.maxX - 140 : attach.frame.minX + 180
        app.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: x, dy: foot() - 2)).tap()
        sleep(3)
        print("COMPOSERFOOT \(name) focused before=\(before) after=\(field.exists) up=\(up(app)) foot=\(foot())")
        shot("foot-\(name)-keyboard")
        XCTAssertTrue(up(app) || field.exists, "\(name): the composer's lowest point took no tap")
        if up(app) { XCTAssertLessThan(foot(), app.keyboards.firstMatch.frame.minY, "\(name): the composer is under the keyboard") }
        app.terminate()
    }

    func testAgentChat() {
        check("agent", ["ALMA_DEV_SCREEN": "board", "ALMA_DEV_BOARD_REAL": "1", "ALMA_DEV_BOARD_PANE": "p3"], tabs: true, upright: 42)
    }

    func testAlmaChat() {
        check("alma", ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_THREADS_HERDR": "1", "ALMA_DEV_THREADS_OPEN": "c2"], tabs: true, upright: 34)
    }

    func testNewAgentChat() {
        check("new", ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_HERDR_NEWTAB": "w1"], tabs: false, upright: 42)
    }
}
