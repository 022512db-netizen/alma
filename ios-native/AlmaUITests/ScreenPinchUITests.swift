import XCTest

/// Pinching the Computer page's picture zooms it, on the whole desktop and
/// on one window alike (the stand-in Mac of ALMA_DEV_SCREEN_WINDOWS), and
/// the picture fills the box it shows through, before and after.
final class ScreenPinchUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func launch(_ env: [String: String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = env
        app.launch()
        return app
    }

    /// The share of the stage box that is black: box with no picture in it.
    private func blackShare(_ stage: XCUIElement) -> Double {
        let shot = XCUIScreen.main.screenshot().image
        guard let cg = shot.cgImage else { return 1 }
        let k = CGFloat(cg.width) / shot.size.width
        let r = stage.frame.insetBy(dx: 2, dy: 2)
        let px = CGRect(x: r.minX * k, y: r.minY * k, width: r.width * k, height: r.height * k).integral
        guard let crop = cg.cropping(to: px) else { return 1 }
        let w = crop.width, h = crop.height
        var data = [UInt8](repeating: 0, count: w * h * 4)
        guard let ctx = CGContext(data: &data, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
                                  space: CGColorSpaceCreateDeviceRGB(),
                                  bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return 1 }
        ctx.draw(crop, in: CGRect(x: 0, y: 0, width: w, height: h))
        var black = 0, total = 0
        for y in stride(from: 0, to: h, by: 3) {
            for x in stride(from: 0, to: w, by: 3) {
                let i = (y * w + x) * 4
                total += 1
                if data[i] < 10, data[i + 1] < 10, data[i + 2] < 10 { black += 1 }
            }
        }
        return Double(black) / Double(max(total, 1))
    }

    private func pinchZooms(_ app: XCUIApplication, video: Bool = false, file: StaticString = #filePath, line: UInt = #line) {
        let stage = app.otherElements["screen.stage"]
        XCTAssertTrue(stage.waitForExistence(timeout: 20), "no stage", file: file, line: line)
        if video {
            // The picture is the video now, not the still shot under it.
            let live = app.staticTexts.containing(NSPredicate(format: "label CONTAINS ' · Live'")).firstMatch
            XCTAssertTrue(live.waitForExistence(timeout: 10), "the video never showed", file: file, line: line)
        }
        // Let the stand-in Mac's messages land, as a real one's keep landing.
        sleep(3)
        let before = stage.frame
        let blackBefore = blackShare(stage)
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        XCTAssertLessThan(blackBefore, 0.02, "the picture leaves part of its box black at 1× (\(before))", file: file, line: line)
        stage.pinch(withScale: 2.5, velocity: 2)
        let reset = app.buttons["screen.zoomReset"]
        XCTAssertTrue(reset.waitForExistence(timeout: 3), "the pinch did not zoom (stage \(before) → \(stage.frame))", file: file, line: line)
        sleep(1)
        let after = stage.frame
        let blackAfter = blackShare(stage)
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        XCTAssertGreaterThan(after.height * after.width, before.height * before.width * 1.2,
                             "the box did not grow with the pinch (\(before) → \(after))", file: file, line: line)
        XCTAssertLessThan(blackAfter, 0.02, "the zoomed picture does not fill its box (\(after)): \(Int(blackAfter * 100))% black",
                          file: file, line: line)
    }

    func testPinchZoomsDesktop() {
        pinchZooms(launch(["ALMA_DEV_SCREEN_MOUSE": "touch"]))
    }

    /// The desktop as live video, frames coming all the time.
    func testPinchZoomsDesktopVideo() {
        pinchZooms(launch(["ALMA_DEV_SCREEN_MOUSE": "touch", "ALMA_DEV_SCREEN_VIDEO": "live"]), video: true)
    }

    /// The way people get there: the picker, a window, then the pinch.
    private func chooseWindow(_ env: [String: String]) -> XCUIApplication {
        let app = launch(env.merging(["ALMA_DEV_SCREEN_WINDOWS": "picker"]) { a, _ in a })
        let card = app.buttons["Safari, Apple Developer Documentation"]
        XCTAssertTrue(card.waitForExistence(timeout: 20), "no window list")
        card.tap()
        XCTAssertTrue(card.waitForNonExistence(timeout: 5), "the picker stayed up")
        return app
    }

    func testPinchZoomsWindowChosenInPicker() {
        pinchZooms(chooseWindow([:]))
    }

    /// A window streams as ScreenCaptureKit sends it: a frame when its
    /// content changes, none while it sits still.
    func testPinchZoomsStillWindowVideo() {
        pinchZooms(chooseWindow(["ALMA_DEV_SCREEN_VIDEO": "static"]), video: true)
    }

    func testPinchZoomsLiveWindowVideo() {
        pinchZooms(chooseWindow(["ALMA_DEV_SCREEN_VIDEO": "live"]), video: true)
    }

    /// A stream still sized for the window's old shape (it was resized):
    /// the window sits top-left in it with black beside. Pinch still zooms.
    func testPinchZoomsMisfitWindowVideo() {
        let app = chooseWindow(["ALMA_DEV_SCREEN_VIDEO": "2400x1400"])
        let stage = app.otherElements["screen.stage"]
        XCTAssertTrue(stage.waitForExistence(timeout: 20))
        sleep(3)
        let before = stage.frame
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        stage.pinch(withScale: 2.5, velocity: 2)
        XCTAssertTrue(app.buttons["screen.zoomReset"].waitForExistence(timeout: 3), "the pinch did not zoom")
        sleep(1)
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        XCTAssertGreaterThan(stage.frame.width * stage.frame.height, before.width * before.height * 1.2)
    }
}
