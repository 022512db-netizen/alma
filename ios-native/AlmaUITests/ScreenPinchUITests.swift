import XCTest

/// Pinching the Computer page's picture zooms it, on the whole desktop and
/// on one window alike (the stand-in Mac of ALMA_DEV_SCREEN_WINDOWS), and
/// the picture fills the box it shows through, before and after.
final class ScreenPinchUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func launch(_ env: [String: String]) -> XCUIApplication {
        let app = XCUIApplication()
        // Each test ends by killing the app; that is not a launch that failed.
        app.launchEnvironment = env.merging(["ALMA_DEV_NO_SAFE_MODE": "1"]) { a, _ in a }
        // The checks read English labels, whatever the simulator speaks.
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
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

    /// Mouse mode draws the pointer in the Mac's own shape (an I-beam here),
    /// its hotspot on the pointer's spot, as big as the Mac draws it in the
    /// picture's scale (the stand-in Mac is 1512 points wide).
    func testMousePointerTakesMacCursorShape() {
        let app = launch(["ALMA_DEV_SCREEN_MOUSE": "cursor", "ALMA_DEV_SCREEN_CURSOR_SHAPE": "1"])
        let stage = app.otherElements["screen.stage"]
        XCTAssertTrue(stage.waitForExistence(timeout: 20), "no stage")
        let cursor = app.images["screen.cursorShape"]
        XCTAssertTrue(cursor.waitForExistence(timeout: 10), "the pointer is not the Mac's shape")
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        let f = cursor.frame
        let s = stage.frame
        let k = s.width / 1512
        XCTAssertEqual(f.height, max(18 * k, 18), accuracy: 1, "pointer \(f)")
        XCTAssertEqual(f.width, max(18 * k, 18) / 2, accuracy: 1, "pointer \(f)")
        // It starts in the middle of the picture: the hotspot is there.
        XCTAssertEqual(f.midX, s.midX, accuracy: 3, "pointer \(f) on stage \(s)")
        XCTAssertEqual(f.midY, s.midY, accuracy: 3, "pointer \(f) on stage \(s)")
    }

    /// Mouse mode with the pointer over a scroll area (nearly everywhere on
    /// a real Mac): the right edge shows no scrollbar at rest, only under a
    /// finger. Drawn all the time it read as a scrollbar stuck on the screen.
    func testScrollStripHiddenAtRest() {
        let app = launch(["ALMA_DEV_SCREEN_MOUSE": "cursor", "ALMA_DEV_SCREEN_SCROLL_INFO": "1"])
        let strip = app.descendants(matching: .any)["screen.scrollStrip"]
        XCTAssertTrue(strip.waitForExistence(timeout: 20), "no scroll strip")
        sleep(3)
        let rest = XCUIScreen.main.screenshot()
        add(XCTAttachment(screenshot: rest))
        XCTAssertLessThan(brightShare(rest, in: thumbColumn(strip.frame)), 0.02, "a scrollbar shows at rest")
        let held = strip.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
        held.press(forDuration: 2.5)
        // XCUITest can't shoot while the finger is down: check right after
        // it lifts, inside the moment the bar lingers.
        let touched = XCUIScreen.main.screenshot()
        add(XCTAttachment(screenshot: touched))
        XCTAssertGreaterThan(brightShare(touched, in: thumbColumn(strip.frame)), 0.05, "the scrollbar does not show under a finger")
        sleep(3)
        let after = XCUIScreen.main.screenshot()
        add(XCTAttachment(screenshot: after))
        XCTAssertLessThan(brightShare(after, in: thumbColumn(strip.frame)), 0.02, "the scrollbar stays after the finger left")
    }

    /// The strip's middle: where its thumb is drawn, the picture's menu bar left out.
    private func thumbColumn(_ f: CGRect) -> CGRect {
        CGRect(x: f.midX - 2, y: f.minY + f.height * 0.15, width: 4, height: f.height * 0.8)
    }

    /// The share of `r` lit brighter than the stand-in desktop behind it.
    private func brightShare(_ shot: XCUIScreenshot, in r: CGRect) -> Double {
        let img = shot.image
        guard let cg = img.cgImage else { return 0 }
        let k = CGFloat(cg.width) / img.size.width
        let px = CGRect(x: r.minX * k, y: r.minY * k, width: r.width * k, height: r.height * k).integral
        guard let crop = cg.cropping(to: px) else { return 0 }
        let w = crop.width, h = crop.height
        var data = [UInt8](repeating: 0, count: w * h * 4)
        guard let ctx = CGContext(data: &data, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
                                  space: CGColorSpaceCreateDeviceRGB(),
                                  bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return 0 }
        ctx.draw(crop, in: CGRect(x: 0, y: 0, width: w, height: h))
        var lit = 0, total = 0
        for i in stride(from: 0, to: data.count, by: 4) {
            total += 1
            if Int(data[i]) + Int(data[i + 1]) + Int(data[i + 2]) > 330 { lit += 1 }
        }
        return Double(lit) / Double(max(total, 1))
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
        let card = app.buttons["Safari, Apple Developer Documentation"].firstMatch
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

    /// A still window's picture outlasts the drawable going blank, as it
    /// does on a phone a couple of seconds after frames stop (Discord: Been).
    func testStillVideoOutlastsBlankDrawable() {
        let app = chooseWindow(["ALMA_DEV_SCREEN_VIDEO": "static", "ALMA_DEV_SCREEN_BLANK_DRAWABLE": "1"])
        let stage = app.otherElements["screen.stage"]
        XCTAssertTrue(stage.waitForExistence(timeout: 20), "no stage")
        let live = app.staticTexts.containing(NSPredicate(format: "label CONTAINS ' · Live'")).firstMatch
        XCTAssertTrue(live.waitForExistence(timeout: 10), "the video never showed")
        sleep(5)
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        XCTAssertLessThan(blackShare(stage), 0.02, "the picture went black once frames stopped")
    }

    /// A tap on a still screen whose drawable went blank shows what the
    /// tap did at once, without a zoom: the frames it brings are drawn
    /// over the dead drawable, not handed to it (Discord: Been).
    func testTapResultShowsOverBlankDrawable() {
        let app = chooseWindow(["ALMA_DEV_SCREEN_VIDEO": "static", "ALMA_DEV_SCREEN_BLANK_DRAWABLE": "1",
                                "ALMA_DEV_SCREEN_TAP_RED": "1"])
        let stage = app.otherElements["screen.stage"]
        XCTAssertTrue(stage.waitForExistence(timeout: 20), "no stage")
        let live = app.staticTexts.containing(NSPredicate(format: "label CONTAINS ' · Live'")).firstMatch
        XCTAssertTrue(live.waitForExistence(timeout: 10), "the video never showed")
        sleep(5)
        XCTAssertLessThan(redShare(stage), 0.05, "red before the tap")
        stage.tap()
        usleep(700_000)
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        let red = redShare(stage)
        XCTAssertGreaterThan(red, 0.5, "the tap's picture did not show (\(Int(red * 100))% red, \(Int(blackShare(stage) * 100))% black)")
        sleep(3)
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        XCTAssertGreaterThan(redShare(stage), 0.5, "the tap's picture did not stay")
    }

    /// A still screen whose drawable went blank, that then keeps moving:
    /// once the frames flow the picture goes back to a Metal view, and it
    /// must be one that draws. The old drawable drew nothing new, so the
    /// phone showed black for as long as the Mac's screen moved.
    func testMovingPictureAfterBlankDrawableShows() {
        let app = chooseWindow(["ALMA_DEV_SCREEN_VIDEO": "static", "ALMA_DEV_SCREEN_BLANK_DRAWABLE": "1",
                                "ALMA_DEV_SCREEN_TAP_RED": "1", "ALMA_DEV_SCREEN_TAP_FRAMES": "160"])
        let stage = app.otherElements["screen.stage"]
        XCTAssertTrue(stage.waitForExistence(timeout: 20), "no stage")
        let live = app.staticTexts.containing(NSPredicate(format: "label CONTAINS ' · Live'")).firstMatch
        XCTAssertTrue(live.waitForExistence(timeout: 10), "the video never showed")
        sleep(5)
        stage.tap()
        // Past the hand-back (1.5 s of flowing frames), still flowing.
        sleep(4)
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        let red = redShare(stage)
        XCTAssertGreaterThan(red, 0.5, "the moving picture went black (\(Int(red * 100))% red, \(Int(blackShare(stage) * 100))% black)")
    }

    /// The share of the stage box that is red.
    private func redShare(_ stage: XCUIElement) -> Double {
        let shot = XCUIScreen.main.screenshot().image
        guard let cg = shot.cgImage else { return 0 }
        let k = CGFloat(cg.width) / shot.size.width
        let r = stage.frame.insetBy(dx: 2, dy: 2)
        let px = CGRect(x: r.minX * k, y: r.minY * k, width: r.width * k, height: r.height * k).integral
        guard let crop = cg.cropping(to: px) else { return 0 }
        let w = crop.width, h = crop.height
        var data = [UInt8](repeating: 0, count: w * h * 4)
        guard let ctx = CGContext(data: &data, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
                                  space: CGColorSpaceCreateDeviceRGB(),
                                  bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return 0 }
        ctx.draw(crop, in: CGRect(x: 0, y: 0, width: w, height: h))
        var red = 0, total = 0
        for y in stride(from: 0, to: h, by: 3) {
            for x in stride(from: 0, to: w, by: 3) {
                let i = (y * w + x) * 4
                total += 1
                if data[i] > 180, data[i + 1] < 80, data[i + 2] < 80 { red += 1 }
            }
        }
        return Double(red) / Double(max(total, 1))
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

    // MARK: The keyboard

    /// Mean per-channel difference (0…255) between two shots over a rect.
    private func difference(_ a: XCUIScreenshot, _ b: XCUIScreenshot, in r: CGRect) -> Double {
        func pixels(_ shot: XCUIScreenshot) -> [UInt8] {
            let img = shot.image
            guard let cg = img.cgImage else { return [] }
            let k = CGFloat(cg.width) / img.size.width
            let px = CGRect(x: r.minX * k, y: r.minY * k, width: r.width * k, height: r.height * k).integral
            guard let crop = cg.cropping(to: px) else { return [] }
            var data = [UInt8](repeating: 0, count: crop.width * crop.height * 4)
            guard let ctx = CGContext(data: &data, width: crop.width, height: crop.height, bitsPerComponent: 8, bytesPerRow: crop.width * 4,
                                      space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return [] }
            ctx.draw(crop, in: CGRect(x: 0, y: 0, width: crop.width, height: crop.height))
            return data
        }
        let x = pixels(a), y = pixels(b)
        guard !x.isEmpty, x.count == y.count else { return 255 }
        var sum = 0
        for i in stride(from: 0, to: x.count, by: 4) {
            sum += abs(Int(x[i]) - Int(y[i])) + abs(Int(x[i + 1]) - Int(y[i + 1])) + abs(Int(x[i + 2]) - Int(y[i + 2]))
        }
        return Double(sum) / Double(x.count / 4 * 3)
    }

    /// The keyboard coming up only covers the bottom of the picture: the
    /// part still in sight is the same picture at the same place, its zoom
    /// kept (the 1× fit shrank to the shorter room and moved, before).
    private func keyboardKeepsPicture(pinch: Bool) {
        let app = launch(["ALMA_DEV_SCREEN_MOUSE": "touch"])
        let stage = app.otherElements["screen.stage"]
        XCTAssertTrue(stage.waitForExistence(timeout: 20), "no stage")
        sleep(3)
        if pinch {
            stage.pinch(withScale: 2.5, velocity: 2)
            XCTAssertTrue(app.buttons["screen.zoomReset"].waitForExistence(timeout: 3), "the pinch did not zoom")
            sleep(1)
        }
        let show = app.buttons["Show Keyboard"]
        let hide = app.buttons["Hide Keyboard"]
        if hide.exists { hide.tap(); sleep(1) }
        XCTAssertTrue(show.waitForExistence(timeout: 5), "no keyboard button: \(app.buttons.allElementsBoundByIndex.map { $0.label })")
        let box = stage.frame
        let before = XCUIScreen.main.screenshot()
        add(XCTAttachment(screenshot: before))
        show.tap()
        // No software keyboard means the simulator's hardware keyboard is
        // connected: nothing would take the room's bottom.
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5), "the software keyboard never came up")
        sleep(1)
        let after = XCUIScreen.main.screenshot()
        add(XCTAttachment(screenshot: after))
        if pinch { XCTAssertTrue(app.buttons["screen.zoomReset"].exists, "the keyboard undid the zoom") }
        // The top of the box, well clear of the keyboard and its bar.
        let top = CGRect(x: box.minX + 4, y: box.minY + 4, width: box.width - 8, height: min(box.height * 0.25, 80))
        let d = difference(before, after, in: top)
        XCTAssertLessThan(d, 4, "the picture moved or changed size when the keyboard came up (mean difference \(d))")
    }

    func testKeyboardKeepsZoom() { keyboardKeepsPicture(pinch: true) }
    func testKeyboardKeepsFit() { keyboardKeepsPicture(pinch: false) }
}
