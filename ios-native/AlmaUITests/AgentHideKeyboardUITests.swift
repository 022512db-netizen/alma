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

    func testAgentChatKeyboardHides() {
        hidesAndComesBack(launch(["ALMA_DEV_HERDR_OPEN": "p3"]), "agent-chat")
    }
}
