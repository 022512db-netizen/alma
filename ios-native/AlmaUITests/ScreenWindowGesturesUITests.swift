import XCTest

/// One window as the target (Control → a window: the "standalone page"),
/// in trackpad (mouse) mode and in touch mode: the pinch zooms the picture
/// and Alma's scroll strip and drags scroll, as they do on the whole
/// desktop (Discord: Been, System Settings picked from the Dock).
@MainActor
final class ScreenWindowGesturesUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }
    override func tearDown() { XCUIDevice.shared.orientation = .portrait }

    private func launch(_ env: [String: String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = env.merging(["ALMA_DEV_NO_SAFE_MODE": "1"]) { a, _ in a }
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        return app
    }

    /// The way people get there: the picker, a window.
    private func chooseWindow(_ env: [String: String]) -> XCUIApplication {
        let app = launch(env.merging(["ALMA_DEV_SCREEN_WINDOWS": "picker"]) { a, _ in a })
        let card = app.buttons["Safari, Apple Developer Documentation"].firstMatch
        XCTAssertTrue(card.waitForExistence(timeout: 20), "no window list")
        card.tap()
        XCTAssertTrue(card.waitForNonExistence(timeout: 5), "the picker stayed up")
        XCTAssertTrue(app.otherElements["screen.stage"].waitForExistence(timeout: 10), "no stage")
        // Let the stand-in Mac's reconnect land, as a real one's does.
        sleep(3)
        return app
    }

    /// The full page, on one window from the start.
    private func fullPageOnWindow(_ env: [String: String]) -> XCUIApplication {
        let app = launch(["ALMA_DEV_SCREEN_FULL": "1", "ALMA_DEV_SCREEN_WINDOWS": "window"].merging(env) { _, b in b })
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        sleep(2)
        let full = app.buttons["Full screen"].firstMatch
        if !app.buttons["Turn sideways"].firstMatch.exists, full.exists { full.tap(); sleep(2) }
        sleep(1)
        return app
    }

    private func scrolls(_ app: XCUIApplication) -> Int {
        let label = app.staticTexts["screen.debugScrolls"].firstMatch.label
        return Int(label.split(separator: " ").last ?? "") ?? -1
    }

    /// Pinches `on` (the picture unless said) and checks the picture grew:
    /// the box it shows through grows with a zoom, up to the room.
    private func pinchZooms(_ app: XCUIApplication, _ what: String, on target: XCUIElement? = nil) {
        let stage = app.otherElements["screen.stage"].firstMatch
        let before = stage.frame
        (target ?? stage).pinch(withScale: 2.5, velocity: 2)
        sleep(1)
        let after = stage.frame
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        XCTAssertGreaterThan(after.width * after.height, before.width * before.height * 1.3,
                             "\(what): the pinch did not zoom (stage \(before) → \(after))")
    }

    private func stripScrolls(_ app: XCUIApplication, _ what: String) {
        let strip = app.descendants(matching: .any)["screen.scrollStrip"].firstMatch
        XCTAssertTrue(strip.waitForExistence(timeout: 10), "\(what): no scroll strip")
        let before = scrolls(app)
        XCTAssertGreaterThanOrEqual(before, 0, "\(what): no scroll counter")
        let from = strip.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3))
        let to = strip.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.7))
        from.press(forDuration: 0.1, thenDragTo: to)
        sleep(1)
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        XCTAssertGreaterThan(scrolls(app), before, "\(what): dragging the scroll strip sent no scroll")
    }

    // MARK: Screen tab, a window picked in Control

    func testWindowTrackpadPinchZooms() {
        pinchZooms(chooseWindow(["ALMA_DEV_SCREEN_MOUSE": "cursor"]), "window, trackpad")
    }

    func testWindowScrollStripScrolls() {
        stripScrolls(chooseWindow(["ALMA_DEV_SCREEN_MOUSE": "cursor", "ALMA_DEV_SCREEN_SCROLL_INFO": "1"]), "window, trackpad")
    }

    func testWindowScrollStripScrollsAfterZoom() {
        let app = chooseWindow(["ALMA_DEV_SCREEN_MOUSE": "cursor", "ALMA_DEV_SCREEN_SCROLL_INFO": "1"])
        pinchZooms(app, "window, trackpad")
        stripScrolls(app, "window, trackpad, zoomed")
    }

    func testWindowTouchDragScrolls() {
        let app = chooseWindow(["ALMA_DEV_SCREEN_MOUSE": "touch"])
        let stage = app.otherElements["screen.stage"].firstMatch
        let before = scrolls(app)
        stage.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.7))
            .press(forDuration: 0.05, thenDragTo: stage.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3)))
        sleep(1)
        XCTAssertGreaterThan(scrolls(app), before, "window, touch: a drag sent no scroll")
        pinchZooms(app, "window, touch")
    }

    // MARK: Full page on a window

    func testFullPageWindowTrackpadPinchAndStrip() {
        let app = fullPageOnWindow(["ALMA_DEV_SCREEN_MOUSE": "cursor", "ALMA_DEV_SCREEN_SCROLL_INFO": "1"])
        stripScrolls(app, "full page window, trackpad")
        pinchZooms(app, "full page window, trackpad")
        stripScrolls(app, "full page window, trackpad, zoomed")
    }

    func testFullPageWindowTouchPinch() {
        pinchZooms(fullPageOnWindow(["ALMA_DEV_SCREEN_MOUSE": "touch"]), "full page window, touch")
    }

    // MARK: A tall window sideways (System Settings): the picture is an island

    private func sidewaysSettings(_ mouse: String, scrollInfo: Bool = false) -> XCUIApplication {
        var env = ["ALMA_DEV_SCREEN_WINDOWS": "settings", "ALMA_DEV_SCREEN_MOUSE": mouse, "ALMA_DEV_ORIENTATION": "landscape"]
        if scrollInfo { env["ALMA_DEV_SCREEN_SCROLL_INFO"] = "1" }
        let app = fullPageOnWindow(env)
        sleep(2)
        let stage = app.otherElements["screen.stage"].firstMatch
        let window = app.windows.firstMatch.frame
        XCTAssertGreaterThan(window.width, window.height, "not sideways")
        XCTAssertLessThan(stage.frame.width, window.width * 0.7, "the window's picture is not narrow: \(stage.frame) in \(window)")
        return app
    }

    /// A pinch on the black beside the picture zooms, as one on it does.
    func testSidewaysTallWindowTouchPinchBesidePicture() {
        let app = sidewaysSettings("touch")
        let margin = app.otherElements["screen.debugMargin"].firstMatch
        XCTAssertTrue(margin.waitForExistence(timeout: 5), "no black beside the picture")
        pinchZooms(app, "tall window sideways, touch, beside the picture", on: margin)
    }

    func testSidewaysTallWindowTrackpadPinchBesidePicture() {
        let app = sidewaysSettings("cursor")
        let margin = app.otherElements["screen.debugMargin"].firstMatch
        XCTAssertTrue(margin.waitForExistence(timeout: 5), "no black beside the picture")
        pinchZooms(app, "tall window sideways, trackpad, beside the picture", on: margin)
    }

    /// The scroll strip is at the screen's right edge, not mid-screen at the
    /// narrow picture's, and scrolls.
    func testSidewaysTallWindowStripAtScreenEdge() {
        let app = sidewaysSettings("cursor", scrollInfo: true)
        let stage = app.otherElements["screen.stage"].firstMatch.frame
        let strip = app.descendants(matching: .any)["screen.scrollStrip"].firstMatch
        XCTAssertTrue(strip.waitForExistence(timeout: 10), "no scroll strip")
        XCTAssertGreaterThan(strip.frame.minX, stage.maxX + 20, "the strip sits at the picture's edge: \(strip.frame), picture \(stage)")
        stripScrolls(app, "tall window sideways, trackpad")
    }

    /// A tap on the black beside the picture clicks nothing (touch mode).
    func testSidewaysTallWindowTapBesidePictureClicksNothing() {
        let app = sidewaysSettings("touch")
        let margin = app.otherElements["screen.debugMargin"].firstMatch
        XCTAssertTrue(margin.waitForExistence(timeout: 5), "no black beside the picture")
        let clicks = app.staticTexts["screen.debugClicks"].firstMatch
        let before = clicks.label
        margin.tap()
        sleep(1)
        XCTAssertEqual(clicks.label, before, "a tap beside the picture clicked")
        app.otherElements["screen.stage"].firstMatch.tap()
        sleep(1)
        XCTAssertNotEqual(clicks.label, before, "a tap on the picture did not click")
    }
}
