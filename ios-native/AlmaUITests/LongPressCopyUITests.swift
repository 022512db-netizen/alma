import XCTest

/// A long press on a message's text still lifts its menu (Copy, Select
/// Text) with the water on its text (SendRipple, TouchRipple): selectable
/// text under a layer effect kept the press and lifted nothing, and the
/// touch's own rings stir that water while the finger is held.
@MainActor
final class LongPressCopyUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private func launch() -> XCUIApplication {
        let app = XCUIApplication()
        let env = ["ALMA_DEV_SCREEN": "design", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_DESIGN_IDLE": "1"]
        app.launchEnvironment = env
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        return app
    }

    private func shot(_ name: String) {
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }

    private func pressShowsMenu(_ app: XCUIApplication, _ text: String, _ name: String) {
        let row = app.staticTexts.containing(NSPredicate(format: "label CONTAINS %@", text)).firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 20), "no \(name) text")
        row.press(forDuration: 1.2)
        let copy = app.buttons["Copy"].firstMatch
        let shown = copy.waitForExistence(timeout: 4)
        shot("\(name)-pressed")
        XCTAssertTrue(shown, "a long press on the \(name) lifted no menu")
        if shown {
            copy.tap()
            XCTAssertTrue(copy.waitForNonExistence(timeout: 3), "the menu stayed up after Copy")
        }
        sleep(1)
    }

    func testLongPressCopies() throws {
        let app = launch()
        let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 20), "no chat")
        sleep(2)
        shot("chat")
        pressShowsMenu(app, "What changed in the release workflow", "user bubble")
        pressShowsMenu(app, "Three commits touched it", "answer")
        XCTAssertEqual(app.state, .runningForeground)
    }
}
