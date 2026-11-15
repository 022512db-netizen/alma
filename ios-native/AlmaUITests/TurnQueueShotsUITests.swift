import XCTest

/// The chat page mid-turn (ALMA_DEV_SCREEN=design): the turn's capsules,
/// the long-press menu on Send and the queue, written as PNGs to
/// DESIGN_SHOTS_DIR (pass it as TEST_RUNNER_DESIGN_SHOTS_DIR). Skipped without it.
final class TurnQueueShotsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }
    private var suffix: String { ProcessInfo.processInfo.environment["DESIGN_SHOTS_SUFFIX"] ?? "" }

    private func launch(_ env: [String: String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "design", "ALMA_DEV_NO_SAFE_MODE": "1"].merging(env) { $1 }
        app.launch()
        XCTAssertTrue(app.descendants(matching: .any).matching(identifier: "composerField").firstMatch.waitForExistence(timeout: 30))
        sleep(2)
        return app
    }

    private func shot(_ name: String) {
        guard let dir else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(suffix).png"))
    }

    func testShots() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        var app = launch([:])
        shot("1-working")
        app.swipeDown(velocity: .slow)
        sleep(2)
        shot("2-scrolled")
        app.terminate()

        // Long press on Send, then wait for the reply: the message joins the queue.
        app = launch([:])
        let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
        field.tap()
        let input = app.textViews.firstMatch.exists ? app.textViews.firstMatch : app.textFields.firstMatch
        input.tap()
        sleep(1)
        input.typeText("Also check the widget extension")
        let send = app.descendants(matching: .any).matching(identifier: "composerSend").firstMatch
        XCTAssertTrue(send.waitForExistence(timeout: 10))
        send.press(forDuration: 0.8)
        sleep(2)
        shot("3-menu")
        let wait = app.buttons.matching(NSPredicate(format: "label IN {'Send After This Reply', '等这条回复结束再发'}")).firstMatch
        XCTAssertTrue(wait.waitForExistence(timeout: 5))
        wait.tap()
        sleep(2)
        XCTAssertTrue(app.staticTexts["Also check the widget extension"].exists, "the queued message shows above the field")
        shot("4-queued-one")
        app.terminate()

        app = launch(["ALMA_DEV_QUEUED": "Then bump the build number|Post the result in #ios when it's green"])
        shot("5-queued-two")
        app.terminate()

        app = launch(["ALMA_DEV_DESIGN_IDLE": "1"])
        shot("6-idle")
        app.terminate()
    }
}
