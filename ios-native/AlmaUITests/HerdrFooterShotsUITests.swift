import XCTest

/// An agent's chat with a finished turn's footer (Worked for, time, Copy,
/// +N −M) and the changes sheet it opens, a file's diff unfolded,
/// against the stand-in Mac, written to DESIGN_SHOTS_DIR.
final class HerdrFooterShotsUITests: XCTestCase {
    func testFooter() throws {
        let env = ProcessInfo.processInfo.environment
        let dir = try XCTUnwrap(env["DESIGN_SHOTS_DIR"])
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p1"]
        app.launch()
        XCTAssertTrue(app.staticTexts["Raise the deployment target to iOS 17."].firstMatch.waitForExistence(timeout: 30))
        sleep(3)
        let save = { (name: String) in
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(env["DESIGN_SHOTS_SUFFIX"] ?? "").png"))
        }
        save("footer-1")
        let copy = app.buttons.matching(NSPredicate(format: "label IN {'Copy', '复制'}")).firstMatch
        XCTAssertTrue(copy.exists)
        copy.tap()
        usleep(400_000)
        save("footer-2-copied")
        let changes = app.buttons.matching(NSPredicate(format: "label IN {'Changes', '改动'}")).firstMatch
        XCTAssertTrue(changes.exists)
        changes.tap()
        XCTAssertTrue(app.staticTexts["ChatView.swift"].waitForExistence(timeout: 5))
        sleep(1)
        save("footer-3-changes")
        // The file's diff, highlighted as Swift (X: diffs had no colours).
        app.staticTexts["ChatView.swift"].tap()
        sleep(2)
        save("footer-4-diff")
    }
}
