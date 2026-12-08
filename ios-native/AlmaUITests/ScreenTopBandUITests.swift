import XCTest

/// The full-screen Computer page flat, every shape it comes in (a phone
/// upright and sideways, an iPad, an open iPhone Duo): a real full screen,
/// as Yosei's (2026-12-06). The picture has the screen from under the
/// camera's housing (the top edge on a Duo and sideways), no band of buttons over it; the bar waits behind a handle at the
/// top and comes down over the picture when it is tapped; the keys come up
/// from a corner button and float over the picture. (Folded, the bar keeps
/// its band: ScreenFoldFitUITests.) Shots and rects go to DESIGN_SHOTS_DIR.
@MainActor
final class ScreenTopBandUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }
    override func tearDown() { XCUIDevice.shared.orientation = .portrait }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }
    private var suffix: String { ProcessInfo.processInfo.environment["DESIGN_SHOTS_SUFFIX"] ?? "" }

    /// `touch`: touch mode, so the page upright is the picture over the
    /// keys bar (in mouse mode it is the picture over a trackpad).
    /// `keys` nil: the keys bar left to the app, so its own toggle can
    /// change it (a launch argument outranks what the app sets).
    private func launch(fit: Bool, keys: Bool?, full: Bool = true, touch: Bool = false) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN_MOUSE": touch ? "touch" : "cursor", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN_PHONE_DISPLAY": "1",
        ]
        if full { app.launchEnvironment["ALMA_DEV_SCREEN_FULL"] = "1" }
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-screen.mouseMode", touch ? "NO" : "YES",
                                "-screen.fitPhone", fit ? "YES" : "NO",
                                "-screen.mouseHintSeen", "YES", "-screen.touchHintSeen", "YES"]
        if let keys { app.launchArguments += ["-screen.keysShown", keys ? "YES" : "NO"] }
        app.launch()
        return app
    }

    private func note(_ line: String) {
        print("top-band: \(line)")
        guard let dir else { return }
        let url = URL(fileURLWithPath: dir).appendingPathComponent("top-band\(suffix).txt")
        let data = Data((line + "\n").utf8)
        if let h = try? FileHandle(forWritingTo: url) {
            h.seekToEndOfFile(); h.write(data); try? h.close()
        } else {
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? data.write(to: url)
        }
    }

    private func save(_ name: String) {
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        guard let dir else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation
            .write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(suffix).png"))
    }

    private static func text(_ r: CGRect) -> String {
        String(format: "%.0f,%.0f %.0f×%.0f", r.minX, r.minY, r.width, r.height)
    }

    /// The full page's stage: the topmost one in front (the Screen tab's,
    /// under the cover, keeps its own; folded, the lid's is the top one).
    private func picture(_ app: XCUIApplication) -> CGRect? {
        let stages = app.otherElements.matching(identifier: "screen.stage")
        XCTAssertTrue(stages.firstMatch.waitForExistence(timeout: 30), "no stage")
        let all = stages.allElementsBoundByIndex.filter { $0.frame.width > 0 && $0.frame.height > 0 }
        if let shown = ScreenFill.shown(app, of: all) { return shown.frame }
        let hittable = all.filter(\.isHittable)
        return (hittable.isEmpty ? all : hittable).min { $0.frame.minY < $1.frame.minY }?.frame
    }

    private func trackpad(_ app: XCUIApplication) -> CGRect? {
        app.otherElements.matching(identifier: "screen.trackpad").allElementsBoundByIndex
            .filter { $0.exists && $0.frame.height > 0 && $0.frame.width > 0 }.last?.frame
    }

    /// At rest: no bar, the handle at the top, the picture the screen's
    /// from its top edge down to the bottom edge (fitting the
    /// phone, with no trackpad under it). Then the handle brings the bar
    /// down over the picture and puts it back. Returns the picture's room.
    @discardableResult
    private func check(_ app: XCUIApplication, _ tag: String, fit: Bool, keysOver: Bool = false) -> CGRect? {
        let handle = ScreenFill.handle(app)
        guard handle.waitForExistence(timeout: 30) else { XCTFail("\(tag): no handle"); return nil }
        // The stand-in Mac makes its display at the asked shape a beat later.
        sleep(4)
        guard let box = picture(app) else { XCTFail("\(tag): no picture"); return nil }
        // What is drawn, when the shot shows it; the stage's box otherwise.
        let drawn = ScreenFill.room(app, of: box).flatMap { ScreenFill.drawn(app, in: $0) }
        let picture = drawn ?? box
        let bar = app.otherElements["screen.topBar"].firstMatch
        let window = app.windows.firstMatch.frame
        note("\(tag): window \(Self.text(window)) handle \(Self.text(handle.frame)) picture \(Self.text(picture))\(drawn == nil ? " (stage box)" : " (drawn; stage box \(Self.text(box)))")")
        save(tag)
        XCTAssertFalse(bar.exists, "\(tag): the bar is down over the picture at rest")
        XCTAssertLessThanOrEqual(handle.frame.minY - window.minY, 70, "\(tag): the handle \(handle.frame) not at the top of \(window)")
        XCTAssertLessThanOrEqual(picture.maxY, window.maxY + 0.5, "\(tag): the picture \(picture) runs off \(window)")
        guard let room = ScreenFill.room(app, around: picture) else {
            XCTFail("\(tag): no room around \(picture) among \(ScreenFill.all(app)); stages \(ScreenFill.stages(app))"); return nil
        }
        note("\(tag): \(ScreenFill.describe(picture, in: room))")
        // Nothing above it but the camera's housing: an upright iPhone's
        // Dynamic Island hid a menu opened in the Mac's menu bar (Discord:
        // Been, 2026-12-08). An open Duo's top inset stays tall with the
        // status bar gone and no camera there: the picture kept below it
        // left a band across the top (photo, 2026-12-07 04:55).
        let duo = ProcessInfo.processInfo.environment["SIMULATOR_MODEL_IDENTIFIER"] == "iPhone19,4"
        let housed = !duo && UIDevice.current.userInterfaceIdiom == .phone && window.width < window.height
        XCTAssertLessThanOrEqual(room.minY - window.minY, fit && !housed ? 0.5 : 70, "\(tag): the room \(room) starts below the top of \(window)")
        if fit, housed {
            XCTAssertGreaterThanOrEqual(room.minY - window.minY, 30, "\(tag): the room \(room) runs under the camera at the top of \(window)")
        }
        if fit, trackpad(app) == nil {
            // Down to the bottom edge, home indicator and all; the keys bar
            // (and the keyboard) float over it. With the keys up the room's
            // marker is what shows above them; the stage still runs under
            // them to the edge.
            let bottom = keysOver && keysBar(app) != nil ? box : room
            XCTAssertEqual(bottom.maxY, window.maxY, accuracy: 1, "\(tag): the picture's room \(bottom) stops short of the bottom of \(window)")
        } else if !keysOver, let keys = keysBar(app) {
            XCTAssertLessThanOrEqual(room.maxY, keys.minY + 0.5, "\(tag): the room \(room) under the keys bar \(keys)")
        }
        ScreenFill.check(picture, in: room, tag, both: fit)

        // The handle brings the bar down, over the picture's top.
        handle.tap()
        guard bar.waitForExistence(timeout: 3) else { XCTFail("\(tag): the handle brought no bar"); return room }
        save("\(tag)-bar")
        XCTAssertLessThanOrEqual(bar.frame.minY - window.minY, 100, "\(tag): the bar \(bar.frame) not at the top of \(window)")
        for label in ["Close", "Dictate"] {
            let b = app.buttons[label].firstMatch
            guard b.exists else { continue }
            XCTAssertGreaterThanOrEqual(b.frame.height, 29, "\(tag): \(label) squeezed \(b.frame)")
            XCTAssertLessThanOrEqual(b.frame.maxY, bar.frame.maxY + 0.5, "\(tag): \(label) \(b.frame) out of the bar \(bar.frame)")
        }
        // The picture stays where it was under it.
        if let again = self.picture(app) {
            XCTAssertEqual(again.minY, box.minY, accuracy: 1, "\(tag): the picture moved for the bar \(box) → \(again)")
        }
        // The same handle puts it away.
        handle.tap()
        XCTAssertTrue(bar.waitForNonExistence(timeout: 3), "\(tag): the handle left the bar down")
        return room
    }

    /// The floating keys bar's frame, when it is up.
    private func keysBar(_ app: XCUIApplication) -> CGRect? {
        let bar = app.otherElements["screen.keysBar"].firstMatch
        return bar.exists && bar.frame.height > 0 ? bar.frame : nil
    }

    private func turnSideways(_ app: XCUIApplication) {
        XCUIDevice.shared.orientation = .landscapeLeft
        sleep(2)
        if app.windows.firstMatch.frame.width < app.windows.firstMatch.frame.height {
            // Under a rotation lock the page turns by its own button.
            _ = ScreenFill.tapBar(app, "Turn sideways", timeout: 3)
            sleep(1)
        }
    }

    func testUpright() {
        let app = launch(fit: false, keys: false)
        check(app, "upright", fit: false)
    }

    func testUprightFit() {
        let app = launch(fit: true, keys: true)
        check(app, "upright-fit", fit: true, keysOver: true)
    }

    func testSideways() {
        let app = launch(fit: false, keys: false)
        XCTAssertTrue(ScreenFill.handle(app).waitForExistence(timeout: 30))
        turnSideways(app)
        let w = app.windows.firstMatch.frame
        XCTAssertGreaterThan(w.width, w.height, "never turned sideways")
        check(app, "sideways", fit: false)
    }

    /// The keys bar up, down and up again, upright and sideways: by the
    /// bar's button, and by the corner keyboard button that waits in its
    /// place. Fitting the phone, the keys float over the picture, which
    /// keeps its room; otherwise the picture fills what the keys leave.
    func testKeysShownAndHidden() {
        for (fit, sideways) in [(false, false), (true, false), (false, true), (true, true)] {
            // Left to the app (a launch argument outranks what it sets),
            // so the keys start as a run before left them: put them away.
            let app = launch(fit: fit, keys: nil, touch: true)
            let name = "\(sideways ? "sideways" : "upright")-touch\(fit ? "-fit" : "")"
            XCTAssertTrue(ScreenFill.handle(app).waitForExistence(timeout: 30))
            if keysBar(app) != nil { _ = ScreenFill.tapBar(app, "Hide keys"); sleep(1) }
            if sideways { turnSideways(app) }
            check(app, "\(name)-nokeys", fit: fit)
            let bare = picture(app)
            XCTAssertNil(keysBar(app), "\(name): keys up at the start")
            // The corner keyboard button: the keys come up over the picture.
            let corner = app.buttons["screen.keyboardButton"].firstMatch
            XCTAssertTrue(corner.waitForExistence(timeout: 5), "\(name): no corner keyboard button")
            corner.tap()
            sleep(2)
            XCTAssertNotNil(keysBar(app), "\(name): the corner button brought no keys")
            XCTAssertFalse(corner.exists, "\(name): the corner button stayed beside the keys")
            save("\(name)-corner-keys")
            // The keyboard came up with them: down first (the row's own
            // keyboard button), then the row's hide button shows.
            let kb = app.buttons["screen.keyboardToggle"].firstMatch
            if kb.waitForExistence(timeout: 3), kb.label == "Hide Keyboard" { kb.tap(); sleep(2) }
            if app.keyboards.firstMatch.exists, kb.exists, kb.label == "Hide Keyboard" { kb.tap(); sleep(2) }
            save("\(name)-corner-keys-down")
            // Their own hide button: back to the corner button.
            let hide = app.buttons["screen.keysHide"].firstMatch
            XCTAssertTrue(hide.waitForExistence(timeout: 5), "\(name): no hide button on the keys")
            hide.tap()
            sleep(2)
            XCTAssertNil(keysBar(app), "\(name): the keys stayed")
            XCTAssertTrue(corner.waitForExistence(timeout: 5), "\(name): no corner button after hiding the keys")
            // The bar's button.
            XCTAssertTrue(ScreenFill.tapBar(app, "Show keys"), "\(name): no Show keys in the bar")
            check(app, "\(name)-keys", fit: fit, keysOver: fit)
            let keyed = picture(app)
            XCTAssertNotNil(keysBar(app), "\(name): no keys bar")
            if fit, let bare, let keyed {
                XCTAssertEqual(keyed.height, bare.height, accuracy: 1, "\(name): the picture shrank for the keys \(bare) → \(keyed)")
                XCTAssertEqual(keyed.minY, bare.minY, accuracy: 1, "\(name): the picture moved for the keys \(bare) → \(keyed)")
            }
            XCTAssertTrue(ScreenFill.tapBar(app, "Hide keys"), "\(name): no Hide keys")
            check(app, "\(name)-nokeys-again", fit: fit)
            XCTAssertNil(keysBar(app), "\(name): the keys bar stayed")
            XCUIDevice.shared.orientation = .portrait
            app.terminate()
        }
    }
}
