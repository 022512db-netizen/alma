import XCTest

/// An open /loop card's Run now, against the stand-in Mac: the later run's
/// line opened, then the task sent. PNGs to DESIGN_SHOTS_DIR; skipped without it.
final class LoopRunNowShotsUITests: XCTestCase {
    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }

    private func shot(_ name: String) {
        guard let dir else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    func testRunNow() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_HERDR_OPEN": "p1", "ALMA_DEV_HERDR_LOOP": "1"]
        app.launch()
        let rerun = app.buttons.matching(NSPredicate(format: "label CONTAINS 'run 2'")).firstMatch
        XCTAssertTrue(rerun.waitForExistence(timeout: 30), "no later run's line")
        sleep(1)
        rerun.tap()
        let run = app.buttons["Run now"].firstMatch
        XCTAssertTrue(run.waitForExistence(timeout: 5), "an open /loop card has no Run now")
        sleep(1)
        shot("loop-1-open")
        run.tap()
        XCTAssertTrue(app.buttons["Sent"].firstMatch.waitForExistence(timeout: 5), "Run now didn't send")
        sleep(2)
        shot("loop-2-sent")
    }
}
