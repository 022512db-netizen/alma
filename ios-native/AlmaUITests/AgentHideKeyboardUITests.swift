import XCTest

/// A new agent chat opens with the keyboard up, and its middle raises the
/// keyboard when tapped: an iPhone keyboard has no key to put it away. A
/// button over the composer's corner does, on the new chat's page and in a
/// running chat alike, and goes with the keyboard.
@MainActor
final class AgentHideKeyboardUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
        if let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] {
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
        }
    }

    private func launch(_ env: [String: String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1"].merging(env) { $1 }
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        return app
    }

    private func hidesAndComesBack(_ app: XCUIApplication, _ name: String) {
        let field = app.textViews.firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 30), "no composer")
        let hide = app.buttons.matching(identifier: "agentHideKeyboard").firstMatch
        let keyboard = app.keyboards.firstMatch
        if !keyboard.waitForExistence(timeout: 3) { field.tap() }
        XCTAssertTrue(keyboard.waitForExistence(timeout: 5), "no keyboard")
        XCTAssertTrue(hide.waitForExistence(timeout: 3), "no Hide Keyboard button over the keyboard")
        XCTAssertTrue(hide.isHittable, "Hide Keyboard can't be tapped")
        XCTAssertLessThan(hide.frame.maxY, keyboard.frame.minY, "Hide Keyboard under the keyboard")
        shot("\(name)-keyboard-up")

        hide.tap()
        expectation(for: NSPredicate(format: "exists == false"), evaluatedWith: keyboard)
        waitForExpectations(timeout: 5)
        XCTAssertFalse(hide.waitForExistence(timeout: 1), "Hide Keyboard stayed with the keyboard gone")
        shot("\(name)-keyboard-away")

        // And it comes back with the keyboard.
        field.tap()
        XCTAssertTrue(keyboard.waitForExistence(timeout: 5), "no keyboard the second time")
        let back = hide.waitForExistence(timeout: 3)
        shot("\(name)-keyboard-again")
        if !back { print("HKDEBUG keyboard=\(keyboard.frame)\n\(app.debugDescription)") }
        XCTAssertTrue(back, "no Hide Keyboard button the second time")
    }

    func testNewAgentChatKeyboardHides() {
        hidesAndComesBack(launch(["ALMA_DEV_HERDR_NEWTAB": "w1"]), "agent-new")
    }

    /// With a photo attached and the keyboard up, iPhone Duo's outer screen
    /// has too little room for the page: the composer's card was squashed and
    /// send hung out of its lower edge (the owner, 12-24, under a keyboard
    /// taller than the system's; a few lines of draft make up for that here).
    /// The page's mark and words give up their room instead.
    func testNewAgentChatWithAPhotoKeepsSendInTheCard() {
        let app = launch(["ALMA_DEV_HERDR_NEWTAB": "w2", "ALMA_DEV_HERDR_NEWTAB_PHOTO": "1"])
        let field = app.textViews.firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 30), "no composer")
        let keyboard = app.keyboards.firstMatch
        if !keyboard.waitForExistence(timeout: 3) { field.tap() }
        XCTAssertTrue(keyboard.waitForExistence(timeout: 5), "no keyboard")
        let remove = app.buttons["Remove photo"].firstMatch
        XCTAssertTrue(remove.waitForExistence(timeout: 5), "no photo")
        let hide = app.buttons.matching(identifier: "agentHideKeyboard").firstMatch
        XCTAssertTrue(hide.waitForExistence(timeout: 3), "no Hide Keyboard button")
        let line = field.frame.height
        field.typeText("The send button hangs out of the card on the outer screen when a photo is attached and the keyboard is up, so make the card keep its height there. ")
        Thread.sleep(forTimeInterval: 1)
        shot("agent-new-photo")
        XCTAssertGreaterThan(field.frame.height, line + 40, "the draft did not wrap")

        let send = app.buttons["Send"].firstMatch
        // 8pt inside the card, and the card 8pt over the keyboard.
        XCTAssertGreaterThanOrEqual(keyboard.frame.minY - send.frame.maxY, 14, "send is out of the card: \(send.frame), keyboard \(keyboard.frame)")
        // The card's padding and the field's own, under the hide button's gap.
        XCTAssertGreaterThanOrEqual(field.frame.minY - hide.frame.maxY, 14, "the field is out of the card: \(field.frame), hide \(hide.frame)")
        XCTAssertGreaterThanOrEqual(send.frame.minY, field.frame.maxY, "send runs into the field")
        let title = app.staticTexts["New chat"].firstMatch
        if title.exists {
            XCTAssertLessThanOrEqual(title.frame.maxY, remove.frame.minY + 6, "the page's words run into the photo: \(title.frame), \(remove.frame)")
        }
        field.typeText(String(repeating: "Then check the longest draft the field shows. ", count: 8))
        Thread.sleep(forTimeInterval: 1)
        shot("agent-new-photo-long")
        // The longest draft is more than the page has: it scrolls in the card.
        XCTAssertGreaterThanOrEqual(keyboard.frame.minY - send.frame.maxY, 14, "a long draft pushed send out: \(send.frame), keyboard \(keyboard.frame)")
        XCTAssertGreaterThanOrEqual(field.frame.minY - hide.frame.maxY, 14, "a long draft left the card: \(field.frame), hide \(hide.frame)")
        XCTAssertGreaterThanOrEqual(send.frame.minY, field.frame.maxY, "send runs into a long draft")
        XCTAssertTrue(remove.isHittable, "a long draft pushed the photo under the title: \(remove.frame)")
    }

    func testAgentChatKeyboardHides() {
        hidesAndComesBack(launch(["ALMA_DEV_HERDR_OPEN": "p3"]), "agent-chat")
    }
}
