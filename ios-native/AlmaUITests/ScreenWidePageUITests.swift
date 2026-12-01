import XCTest

/// The full page wider than tall in mouse mode (an open iPhone Duo or an
/// iPad on its side, regular both ways): the picture is the page and the
/// trackpad; no pad of its own under it. The pad took a third of an open
/// Duo's screen under a strip of the Mac's display (photo, 2026-12-01).
/// Shots go to DESIGN_SHOTS_DIR when it is set.
@MainActor
final class ScreenWidePageUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }
    override func tearDown() { XCUIDevice.shared.orientation = .portrait }

    func testNoPadUnderThePictureOnAWidePage() throws {
        for fit in [true, false] {
            let app = XCUIApplication()
            app.launchEnvironment = [
                "ALMA_DEV_SCREEN_MOUSE": "cursor", "ALMA_DEV_SCREEN_FULL": "1",
                "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN_PHONE_DISPLAY": "1",
            ]
            app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US",
                                    "-screen.keysShown", "NO", "-screen.fitPhone", fit ? "YES" : "NO",
                                    "-screen.mouseHintSeen", "YES", "-screen.touchHintSeen", "YES"]
            app.launch()
            let tag = "wide-\(fit ? "fit" : "nofit")"
            XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "\(tag): no stage")
            // The page's own rotate button: the page pins the phone upright
            // otherwise, and a turned simulator stays as it was.
            let turn = app.buttons["Turn sideways"]
            if turn.waitForExistence(timeout: 5) { turn.tap() } else { XCUIDevice.shared.orientation = .landscapeLeft }
            sleep(4)
            let window = app.windows.firstMatch.frame
            // A simulator that can't turn (the iPhone Duo's) proves nothing.
            guard window.width > window.height else {
                app.terminate()
                throw XCTSkip("\(tag): this simulator never turned sideways")
            }
            if let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] {
                try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
                try? XCUIScreen.main.screenshot().pngRepresentation
                    .write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(tag).png"))
            }
            let pad = app.otherElements["screen.trackpad"]
            XCTAssertFalse(pad.exists && pad.frame.height > 0, "\(tag): a pad \(pad.frame) under the picture")
            let stages = app.otherElements.matching(identifier: "screen.stage").allElementsBoundByIndex
                .filter { $0.frame.width > 0 && $0.frame.height > 0 }
            let tallest = stages.map(\.frame.height).max() ?? 0
            print("wide-page: \(tag) window \(window) stages \(stages.map(\.frame))")
            XCTAssertGreaterThan(tallest, window.height * 0.6, "\(tag): the picture is a strip (\(tallest) of \(window.height))")
            if app.buttons["Turn upright"].exists { app.buttons["Turn upright"].tap() }
            app.terminate()
        }
    }
}
