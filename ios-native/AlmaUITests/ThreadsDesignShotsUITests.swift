import XCTest

/// The chat list, today and as proposed (ALMA_DEV_SCREEN=threads), written as
/// PNGs to DESIGN_SHOTS_DIR. Skipped without it.
final class ThreadsDesignShotsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }
    private var suffix: String { ProcessInfo.processInfo.environment["DESIGN_SHOTS_SUFFIX"] ?? "" }

    private func launch(_ after: Bool, _ env: [String: String] = [:]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
        var e = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_TOAST_HOLD": "1"]
        if after { e["ALMA_DEV_THREADS_DESIGN"] = "after" }
        app.launchEnvironment = e.merging(env) { $1 }
        app.launch()
        XCTAssertTrue(app.staticTexts["Why is Friday's TestFlight build missing"].waitForExistence(timeout: 30))
        sleep(2)
        return app
    }

    private func shot(_ name: String) {
        guard let dir else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(suffix).png"))
    }

    private func reveal(_ app: XCUIApplication, _ title: String) {
        let row = app.staticTexts[title]
        let start = row.coordinate(withNormalizedOffset: CGVector(dx: 0.8, dy: 0.5))
        start.press(forDuration: 0.05, thenDragTo: start.withOffset(CGVector(dx: -170, dy: 0)))
        sleep(1)
    }

    func testShots() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        for after in [true] {
            let tag = after ? "after" : "now"
            var app = launch(after)
            shot("1-list-\(tag)")
            reveal(app, "Why is Friday's TestFlight build missing")
            shot("2-swipe-\(tag)")
            if after {
                app.buttons["稍后"].firstMatch.tap()
                sleep(1)
                shot("3-later-menu-\(tag)")
                app.buttons.matching(NSPredicate(format: "label BEGINSWITH '明早'")).firstMatch.tap()
                sleep(1)
                shot("4-later-toast-\(tag)")
                app.terminate()
                app = launch(after)
                reveal(app, "Why is Friday's TestFlight build missing")
                app.buttons["删除"].firstMatch.tap()
                sleep(1)
                shot("5-deleted-toast-\(tag)")
                app.terminate()
                app = launch(after, ["ALMA_DEV_THREADS_LATER": "c5"])
                app.swipeUp(velocity: .slow)
                sleep(1)
                shot("6-later-section-\(tag)")
            }
            app.terminate()
            app = launch(after)
            let field = after ? app.searchFields.firstMatch : app.textFields.firstMatch
            field.tap()
            sleep(1)
            shot("7-search-\(tag)")
            field.typeText("ios")
            sleep(1)
            shot("8-results-\(tag)")
            app.terminate()
        }
    }
}
