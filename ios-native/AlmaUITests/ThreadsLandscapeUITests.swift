import XCTest

/// The chat list turned sideways on a phone, dark: the band with the layout
/// switch, the bar above it and the column beside it by the Dynamic Island
/// are all the list's own colour (ALMA_DEV_SCREEN=threads). PNGs go to
/// DESIGN_SHOTS_DIR.
final class ThreadsLandscapeUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }
    override func tearDown() { XCUIDevice.shared.orientation = .portrait }

    func testLandscapeTopIsOneColour() throws {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
        // A phone turned sideways, its island on the right, stands in for
        // the iPhone Duo with the bar stood up along the rail.
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_RAIL": "1"]
        XCUIDevice.shared.orientation = .landscapeLeft
        app.launch()
        sleep(8)
        // Rows scrolled under the band bring out the bar's edge effect.
        let list = app.collectionViews.firstMatch
        let from = list.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.7))
        from.press(forDuration: 0.05, thenDragTo: list.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.45)))
        sleep(2)
        let shot = XCUIScreen.main.screenshot()
        if let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] {
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? shot.pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("threads-landscape.png"))
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        }
    }
}
