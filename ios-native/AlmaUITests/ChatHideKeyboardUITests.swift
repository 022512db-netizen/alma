import XCTest

/// A new chat opens with the keyboard up and nothing to tap or drag to put
/// it away; an iPhone keyboard has no key for it. A button over the
/// composer's corner does, and goes with the keyboard.
@MainActor
final class ChatHideKeyboardUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }

    func testNewChatKeyboardHides() {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1"]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        let compose = app.buttons.matching(identifier: "threadsNewChat").firstMatch
        XCTAssertTrue(compose.waitForExistence(timeout: 30), "no New Chat button")
        compose.tap()

        let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 15), "no composer")
        let hide = app.buttons.matching(identifier: "chatHideKeyboard").firstMatch
        XCTAssertFalse(hide.exists, "a hide button with no keyboard up")
        field.tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5), "no keyboard")
        XCTAssertTrue(hide.waitForExistence(timeout: 3), "no Hide Keyboard button over the keyboard")
        XCTAssertTrue(hide.isHittable, "Hide Keyboard can't be tapped")
        // Above the composer, not under the keyboard.
        XCTAssertLessThan(hide.frame.maxY, app.keyboards.firstMatch.frame.minY)
        shot("keyboard up")

        hide.tap()
        let gone = NSPredicate(format: "exists == false")
        expectation(for: gone, evaluatedWith: app.keyboards.firstMatch)
        expectation(for: gone, evaluatedWith: hide)
        waitForExpectations(timeout: 5)
        shot("keyboard put away")

        // And it comes back with the keyboard.
        field.tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5), "no keyboard the second time")
        XCTAssertTrue(hide.waitForExistence(timeout: 3), "no Hide Keyboard button the second time")
    }
}
