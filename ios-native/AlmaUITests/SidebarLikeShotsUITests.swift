import XCTest

/// A phone's chat list laid out as the desktop sidebar (Discord: Alex): the
/// side switch on top, Settings and the layout at the foot, the search
/// field shown by a pull. PNGs go to DESIGN_SHOTS_DIR; skipped without it.
final class SidebarLikeShotsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }

    private func shot(_ name: String) {
        guard let dir else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    func testSidebarLikeList() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1"]
        app.launch()
        let side = app.segmentedControls["sidebarSideSwitch"].firstMatch
        XCTAssertTrue(side.waitForExistence(timeout: 30), "side switch")
        XCTAssertTrue(app.buttons["threadsSettings"].firstMatch.exists, "settings at the foot")
        XCTAssertTrue(app.buttons["threadsLayoutMenu"].firstMatch.exists, "layout at the foot")
        XCTAssertFalse(app.textFields["threadsSearch"].firstMatch.exists, "search hidden at first")
        sleep(1)
        shot("sidebar-list")
        let list = app.collectionViews.firstMatch.exists ? app.collectionViews.firstMatch : app.scrollViews.firstMatch
        let start = list.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.2))
        start.press(forDuration: 0.05, thenDragTo: list.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.32)))
        XCTAssertTrue(app.textFields["threadsSearch"].firstMatch.waitForExistence(timeout: 5), "search shown by a pull")
        sleep(1)
        shot("sidebar-search")
        app.buttons["threadsLayoutMenu"].firstMatch.tap()
        sleep(1)
        shot("sidebar-layout-menu")
        app.terminate()
    }
}
