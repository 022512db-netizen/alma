import XCTest

/// The full-screen computer page in the laptop layout (forced on, as a
/// half-folded iPhone Duo shows it): the screen above, keys and trackpad
/// below with nothing overlapping, ⇧ latching for one key. Shots go to
/// DESIGN_SHOTS_DIR when it is set.
@MainActor
final class ScreenLaptopShotsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    /// ScreenLaptopMetrics.barSide plus the gap beside the trackpad.
    static let barSide: CGFloat = 76

    func testLaptopLayout() throws {
        let env = ProcessInfo.processInfo.environment
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN_MOUSE": "cursor", "ALMA_DEV_SCREEN_FULL": "1",
            "ALMA_DEV_SCREEN_LAPTOP": "1", "ALMA_DEV_NO_SAFE_MODE": "1",
        ]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()

        let save = { (name: String) in
            guard let dir = env["DESIGN_SHOTS_DIR"] else { return }
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? XCUIScreen.main.screenshot().pngRepresentation
                .write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(env["DESIGN_SHOTS_SUFFIX"] ?? "").png"))
        }

        let one = app.buttons["laptop.key.1"]
        XCTAssertTrue(one.waitForExistence(timeout: 30), "no laptop keyboard")
        sleep(3)
        save("laptop-1")
        // The page under the cover has a stage too: the laptop's is the top one.
        let stages = app.otherElements.matching(identifier: "screen.stage").allElementsBoundByIndex
        let stage = try XCTUnwrap(stages.min { $0.frame.minY < $1.frame.minY }, "no stage")

        // The screen stays above the keys, and the keys above the trackpad.
        let esc = app.buttons["laptop.key.esc"]
        XCTAssertLessThanOrEqual(stage.frame.maxY, app.buttons["laptop.key.`"].frame.minY + 1,
                                 "the screen runs into the keys (\(stage.frame))")
        let pad = app.otherElements["screen.trackpad"]
        if pad.exists {
            XCTAssertLessThanOrEqual(app.buttons["laptop.key.space"].frame.maxY, pad.frame.minY + 1)
            XCTAssertLessThanOrEqual(pad.frame.maxY, app.windows.firstMatch.frame.maxY)
            // With room beside the trackpad the page's bar is there, not
            // over the top of the computer's screen.
            let keys = app.buttons["laptop.key.`"].frame
            if pad.frame.minX - keys.minX >= ScreenLaptopShotsUITests.barSide {
                let close = try XCTUnwrap(app.buttons.matching(NSPredicate(format: "label == 'Close'"))
                    .allElementsBoundByIndex.first { $0.isHittable }, "no Close")
                XCTAssertGreaterThanOrEqual(close.frame.minY, pad.frame.minY - 1, "Close is over the screen (\(close.frame))")
                XCTAssertLessThanOrEqual(close.frame.maxX, pad.frame.minX + 1)
            }
        }
        XCTAssertTrue(esc.exists)

        // ⇧ latches for one key, as the bar's does.
        XCTAssertEqual(one.label, "1")
        app.buttons["laptop.key.shift"].tap()
        XCTAssertEqual(one.label, "!")
        save("laptop-2-shift")
        one.tap()
        XCTAssertEqual(one.label, "1")

        // fn turns the number row into F-keys.
        app.buttons["laptop.key.fn"].tap()
        XCTAssertEqual(one.label, "F1")
        save("laptop-3-fn")
        one.tap()
        XCTAssertEqual(one.label, "1")
    }

    /// Folded while the Screen tab shows in the sheet (not the full page):
    /// the full page opens by itself, in the laptop layout.
    func testFoldOnTheScreenTabOpensTheLaptop() throws {
        let env = ProcessInfo.processInfo.environment
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN_MOUSE": "cursor", "ALMA_DEV_SCREEN_LAPTOP": "1", "ALMA_DEV_NO_SAFE_MODE": "1",
        ]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        XCTAssertTrue(app.buttons["laptop.key.1"].waitForExistence(timeout: 30), "folding on the tab did not open the laptop")
        sleep(2)
        if let dir = env["DESIGN_SHOTS_DIR"] {
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? XCUIScreen.main.screenshot().pngRepresentation
                .write(to: URL(fileURLWithPath: dir).appendingPathComponent("laptop-4-from-tab\(env["DESIGN_SHOTS_SUFFIX"] ?? "").png"))
        }
    }
}
