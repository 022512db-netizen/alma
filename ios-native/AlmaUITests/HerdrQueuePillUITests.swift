import XCTest

/// The pill that stands in for Needs You once the list scrolled past it
/// takes you somewhere (2026-11-27, iPad: a tap did nothing): to the first
/// chat waiting on you, or, with none, to the newest finished one.
/// Shots go to DESIGN_SHOTS_DIR when it is set.
final class HerdrQueuePillUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    private func launch(_ env: [String: String] = [:]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_MANY": "1"].merging(env) { $1 }
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        return app
    }

    /// Scrolls until the pill shows, taps it, and waits for `row`.
    private func tapPill(_ app: XCUIApplication, lands row: XCUIElement, _ name: String) {
        let pill = app.buttons.matching(NSPredicate(format: "label CONTAINS 'waiting on you'")).firstMatch
        for _ in 0..<8 where !(pill.exists && pill.isHittable) {
            app.swipeUp()
        }
        XCTAssertTrue(pill.waitForExistence(timeout: 5), "no pill once scrolled down")
        XCTAssertFalse(row.isHittable, "\(name): the row was in view before the tap")
        shot("pill-\(name)-before")
        pill.tap()
        sleep(2)
        shot("pill-\(name)-tapped")
        let shown = expectation(for: NSPredicate(format: "isHittable == true"), evaluatedWith: row)
        wait(for: [shown], timeout: 5)
        sleep(1)
        shot("pill-\(name)-after")
    }

    func testPillGoesToWhatWaitsOnYou() throws {
        let app = launch()
        let row = app.staticTexts["Fix the iOS archive"].firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 30))
        sleep(2)
        tapPill(app, lands: row, "blocked")
    }

    /// Nothing waits on you: the pill counts finished chats only, and goes
    /// to the newest of them, its section unfolded, not to the top.
    func testPillGoesToNewestFinished() throws {
        let app = launch(["ALMA_DEV_HERDR_ANSWERED": "1"])
        XCTAssertTrue(app.staticTexts["Fix the iOS archive"].firstMatch.waitForExistence(timeout: 30))
        let row = app.staticTexts["Find the month-old crash"].firstMatch
        sleep(2)
        tapPill(app, lands: row, "done")
    }
}
