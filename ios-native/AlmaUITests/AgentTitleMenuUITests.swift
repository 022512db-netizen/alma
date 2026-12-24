import XCTest

/// The menu under a herdr conversation's title is made as it opens
/// (CapsuleMenuButton), not with every pass of the page: it opens at a tap,
/// with its rows, and once more after it was closed.
final class AgentTitleMenuUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }

    private func opensTwice(_ app: XCUIApplication, _ name: String) {
        let title = app.buttons["agentTitleMenu"].firstMatch
        XCTAssertTrue(title.waitForExistence(timeout: 20), "no title menu")
        let row = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Restart & Continue")).firstMatch
        for i in 1...2 {
            title.tap()
            XCTAssertTrue(row.waitForExistence(timeout: 8), "the title's menu didn't open, time \(i)")
            shot("\(name)-\(i)")
            app.coordinate(withNormalizedOffset: CGVector(dx: 0.3, dy: 0.92)).tap()
            XCTAssertTrue(row.waitForNonExistence(timeout: 8), "the title's menu didn't close, time \(i)")
        }
    }

    /// The page's own header: the herdr tab with Alma's home on.
    func testOpensFromThePagesHeader() {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_THREADS_PERSONAL": "1",
                                 "ALMA_DEV_THREADS_HERDR": "1"]
        app.launch()
        let chats = app.buttons["Chats and search"].firstMatch
        XCTAssertTrue(chats.waitForExistence(timeout: 20))
        chats.tap()
        let herdr = app.tabBars.buttons["herdr"].firstMatch
        XCTAssertTrue(herdr.waitForExistence(timeout: 10), "no herdr tab under the list")
        herdr.tap()
        let row = app.staticTexts["Settings redesign"].firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 10))
        row.tap()
        let back = app.buttons["Back"].firstMatch
        XCTAssertTrue(back.waitForExistence(timeout: 10))
        XCTAssertFalse(app.navigationBars.firstMatch.isHittable, "the page isn't drawing its own header")
        opensTwice(app, "page-header")
    }

    /// The system's bar.
    func testOpensFromTheBar() {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p1"]
        app.launch()
        opensTwice(app, "bar")
    }
}
