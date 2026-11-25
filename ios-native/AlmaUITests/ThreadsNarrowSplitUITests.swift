import XCTest

/// A list too narrow for its whole bar (an iPad mini upright, an open Duo):
/// with no chat open, the page beside it carries Settings and the
/// computer, not just the sidebar button (ALMA_DEV_SCREEN=threads).
/// PNGs go to DESIGN_SHOTS_DIR.
final class ThreadsNarrowSplitUITests: XCTestCase {
    func testEmptyPageCarriesTools() throws {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN", "-threadListWidth", "0"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1"]
        XCUIDevice.shared.orientation = .portrait
        app.launch()
        let control = app.buttons.matching(NSPredicate(format: "label IN {'Control Computer', '控制电脑'}")).firstMatch
        XCTAssertTrue(control.waitForExistence(timeout: 30), "no Control Computer beside the empty page")
        let settings = app.buttons.matching(NSPredicate(format: "label IN {'Settings', '设置'}"))
        XCTAssertEqual(settings.count, 1, "Settings twice: the list's gear menu stayed")
        sleep(2)
        if let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] {
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("threads-narrow-split.png"))
        }
    }
}
