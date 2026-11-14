import XCTest

/// The main conversation has no title bar: its model (and thinking level)
/// is switched from the composer's + menu. Needs a running Mac server whose
/// main conversation is set: `TEST_RUNNER_ALMA_UITEST_PAIR=alma://connect?u=…`
/// with at least two models.
final class PersonalModelPickerUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ app: XCUIApplication) {
        let a = XCTAttachment(screenshot: app.screenshot())
        a.lifetime = .keepAlways
        add(a)
    }

    func testPlusMenuSwitchesTheMainConversationsModel() throws {
        guard let pair = ProcessInfo.processInfo.environment["ALMA_UITEST_PAIR"] else {
            throw XCTSkip("no ALMA_UITEST_PAIR server")
        }
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_PAIR": pair, "ALMA_DEV_NO_SAFE_MODE": "1"]
        // Home is Alma's conversation, whatever this simulator last chose.
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-home.personal", "YES"]
        app.launch()

        let attach = app.buttons["Attach"]
        // The simulator may reopen on another page (Agents): back to Alma.
        if !attach.waitForExistence(timeout: 20), app.buttons["BackButton"].exists {
            app.buttons["BackButton"].tap()
        }
        XCTAssertTrue(attach.waitForExistence(timeout: 40), "the main conversation's composer never showed")
        shot(app)
        attach.tap()

        // The menu names the model the conversation goes out with.
        let item = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'gpt-'")).firstMatch
        XCTAssertTrue(item.waitForExistence(timeout: 5), "no model item in the + menu")
        shot(app)
        let before = item.label
        item.tap()

        XCTAssertTrue(app.navigationBars["Model"].waitForExistence(timeout: 5), "the model picker did not open")
        let other = before == "gpt-a" ? "gpt-b" : "gpt-a"
        let row = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", other)).firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 10), "\(other) is not offered")
        shot(app)
        row.tap()

        // Picked: the sheet closes and the menu now names the new model.
        XCTAssertTrue(attach.waitForExistence(timeout: 5))
        sleep(2)
        attach.tap()
        let now = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", other)).firstMatch
        XCTAssertTrue(now.waitForExistence(timeout: 5), "the main conversation did not switch to \(other)")
        shot(app)
    }
}
