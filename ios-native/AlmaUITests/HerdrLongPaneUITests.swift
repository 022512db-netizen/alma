import XCTest

/// A weeks-long pane whose agent never stops (X: @Orz_C): thousands of items
/// and a step every half second. Run with PROFILE=1 for a time profile of
/// the chat while it streams and while the composer is typed in.
final class HerdrLongPaneUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    func testLongPaneStreams() throws {
        let app = XCUIApplication()
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p4",
                                 "ALMA_DEV_HERDR_LONG": ProcessInfo.processInfo.environment["LONG_ITEMS"] ?? "3000"]
        app.launch()
        let field = app.textViews.firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 30))
        // Streaming alone.
        sleep(10)
        // Typing while it streams.
        field.tap()
        for _ in 0..<3 { field.typeText("the quick brown fox "); sleep(1) }
        sleep(4)
        XCTAssertTrue(field.exists)
    }
}
