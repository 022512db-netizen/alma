import XCTest

/// A herdr draft past one line takes the composer's whole width, the
/// buttons under it, and goes back to one row when it is short again —
/// the keyboard staying up throughout.
final class HerdrComposerExpandUITests: XCTestCase {
    func testDraftExpands() throws {
        let env = ProcessInfo.processInfo.environment
        let dir = env["DESIGN_SHOTS_DIR"]
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p1"]
        app.launch()
        let save = { (name: String) in
            guard let dir else { return }
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(env["DESIGN_SHOTS_SUFFIX"] ?? "").png"))
        }
        let field = app.textViews.firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 30))
        field.tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5))
        let narrow = field.frame.width
        field.typeText("Check the release notes")
        sleep(1)
        save("expand-1-short")
        field.typeText(" and then the widget extension, the share sheet and the watch app before we tag")
        sleep(1)
        save("expand-2-long")
        let wide = field.frame.width
        if env["EXPECT_EXPANDED"] == "1" {
            XCTAssertGreaterThan(wide, narrow + 60, "the long draft didn't widen the field")
            XCTAssertTrue(app.keyboards.firstMatch.exists, "the keyboard went with the move")
            XCTAssertLessThan(field.frame.minX, 50, "the field doesn't start at the row's edge")
            let send = app.buttons.matching(NSPredicate(format: "label IN {'Send', '发送'}")).firstMatch
            XCTAssertGreaterThan(send.frame.minY, field.frame.maxY - 1, "the buttons aren't under the field")
            // Back to one short line: one row again.
            field.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: 90))
            field.typeText("ok")
            sleep(1)
            XCTAssertLessThan(field.frame.width, narrow + 5, "a short draft stayed wide")
            save("expand-3-short-again")
        }
    }
}
