import XCTest

/// The hold-to-talk panel (Alex, Discord): held, on Polish, and slid out of
/// the semicircle. ALMA_DEV_DICTATION_SAMPLE streams sample words. A press
/// blocks the test, so for each it writes `hold-<name>.req` into
/// DESIGN_SHOTS_DIR and the host takes the shot (`simctl io screenshot`)
/// while it holds; skipped without the folder.
final class HoldPanelShotsUITests: XCTestCase {
    private var env: [String: String] { ProcessInfo.processInfo.environment }
    private var dir: String? { env["DESIGN_SHOTS_DIR"] }

    func testHoldPanel() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        try? FileManager.default.createDirectory(atPath: dir!, withIntermediateDirectories: true)
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_THREADS_OPEN": "c2", "ALMA_DEV_DICTATION_SAMPLE": "1"]
        app.launch()
        let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 30), "no composer")
        sleep(3)
        let w = app.windows.firstMatch.frame
        let origin = app.coordinate(withNormalizedOffset: .zero)
        func at(_ x: CGFloat, _ y: CGFloat) -> XCUICoordinate { origin.withOffset(CGVector(dx: x, dy: y)) }
        let start = at(field.frame.midX, field.frame.midY)
        // Where the panel puts Polish (right third) and a point above it all.
        let dome = min(w.width * 0.42, 176) + 34
        let polish = at(w.width - max(12, w.width * 0.06) - (w.width - 2 * max(12, w.width * 0.06)) / 6, w.height - dome - 22 - 24 - 32)
        let away = at(w.width / 2, w.height * 0.35)

        func req(_ name: String) { try? Data().write(to: URL(fileURLWithPath: dir!).appendingPathComponent("hold-\(name).req")) }
        req("held")
        start.press(forDuration: 5)
        sleep(2)
        req("away")
        start.press(forDuration: 1.5, thenDragTo: away, withVelocity: .slow, thenHoldForDuration: 4)
        sleep(2)
        req("polish")
        start.press(forDuration: 1.5, thenDragTo: polish, withVelocity: .slow, thenHoldForDuration: 4)
        func shot(_ name: String) { try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir!).appendingPathComponent("\(name).png")) }
        shot("polished0")
        sleep(1)
        shot("polished1")
        sleep(3)
        shot("polished4")
        sleep(1)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir!).appendingPathComponent("after.png"))
    }
}
