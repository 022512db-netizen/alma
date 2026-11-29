import XCTest

/// The full-screen Computer page, every shape it comes in (a phone upright
/// and sideways, an iPad, an iPhone Duo open or folded): the top bar has
/// a band of its own at the top and the picture starts at its bottom edge,
/// never under it. Floating over the picture, the bar sat under a Duo's
/// tall status bar, right over the Mac's menu bar and Chrome's tabs (photo,
/// 2026-11-29 21:45). Shots and rects go to DESIGN_SHOTS_DIR when set.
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

    private func check(_ app: XCUIApplication, _ tag: String, fit: Bool) {
        let topBar = app.otherElements["screen.topBar"].firstMatch
        guard topBar.waitForExistence(timeout: 30) else { XCTFail("\(tag): no top bar"); return }
        // The stand-in Mac makes its display at the asked shape a beat later.
        sleep(4)
        guard let box = picture(app) else { XCTFail("\(tag): no picture"); return }
        // What is drawn, when the shot shows it; the stage's box otherwise.
        let drawn = ScreenFill.room(app, of: box).flatMap { ScreenFill.drawn(app, in: $0) }
        let picture = drawn ?? box
        let bar = topBar.frame
        let window = app.windows.firstMatch.frame
        note("\(tag): window \(Self.text(window)) top bar \(Self.text(bar)) picture \(Self.text(picture))\(drawn == nil ? " (stage box)" : " (drawn; stage box \(Self.text(box)))")")
        save(tag)
        XCTAssertLessThanOrEqual(bar.maxY, picture.minY + 0.5, "\(tag): the top bar \(bar) over the picture \(picture)")
        XCTAssertLessThanOrEqual(bar.minY - window.minY, 70, "\(tag): the top bar \(bar) not at the top of \(window)")
        XCTAssertLessThanOrEqual(picture.maxY, window.maxY + 0.5, "\(tag): the picture \(picture) runs off \(window)")
        // Every button stays in the bar, a full tap target.
        for label in ["Close", "Dictate"] {
            let b = app.buttons[label].firstMatch
            guard b.exists else { continue }
            XCTAssertGreaterThanOrEqual(b.frame.height, 29, "\(tag): \(label) squeezed \(b.frame)")
            XCTAssertLessThanOrEqual(b.frame.maxY, bar.maxY + 0.5, "\(tag): \(label) \(b.frame) out of the bar \(bar)")
        }
        if fit {
            // The capsule, then its band's 6-point bottom margin, then the picture.
            XCTAssertLessThanOrEqual(picture.minY - bar.maxY, 7, "\(tag): black between the bar \(bar) and the picture \(picture)")
        }
        // The picture fills the room the bars leave.
        guard let room = ScreenFill.room(app, around: picture) else { XCTFail("\(tag): no room around \(picture) among \(ScreenFill.all(app)); stages \(ScreenFill.stages(app))"); return }
        note("\(tag): \(ScreenFill.describe(picture, in: room))")
        XCTAssertGreaterThanOrEqual(room.minY, bar.maxY - 0.5, "\(tag): the room \(room) under the top bar \(bar)")
        XCTAssertLessThanOrEqual(room.maxY, window.maxY + 0.5, "\(tag): the room \(room) off \(window)")
        if let keys = keysBar(app) {
            XCTAssertLessThanOrEqual(room.maxY, keys.minY + 0.5, "\(tag): the room \(room) under the keys bar \(keys)")
            XCTAssertLessThanOrEqual(picture.maxY, keys.minY + 0.5, "\(tag): the picture \(picture) under the keys bar \(keys)")
        }
        ScreenFill.check(picture, in: room, tag, both: fit)
    }

    /// The full page's button: the Screen tab's, under it, has the same name.
    private func tap(_ app: XCUIApplication, _ label: String) {
        let all = app.buttons.matching(identifier: label).allElementsBoundByIndex
        guard let b = all.first(where: \.isHittable) else {
            XCTFail("no \(label) to tap among \(all.count)"); return
        }
        b.tap()
    }

    /// The floating keys bar's frame, when it is up.
    private func keysBar(_ app: XCUIApplication) -> CGRect? {
        let bar = app.otherElements["screen.keysBar"].firstMatch
        return bar.exists && bar.frame.height > 0 ? bar.frame : nil
    }

    func testUpright() {
        let app = launch(fit: false, keys: false)
        check(app, "upright", fit: false)
    }

    func testUprightFit() {
        let app = launch(fit: true, keys: true)
        check(app, "upright-fit", fit: true)
    }

    func testSideways() {
        let app = launch(fit: false, keys: false)
        XCTAssertTrue(app.otherElements["screen.topBar"].firstMatch.waitForExistence(timeout: 30))
        XCUIDevice.shared.orientation = .landscapeLeft
        sleep(2)
        if app.windows.firstMatch.frame.width < app.windows.firstMatch.frame.height {
            // Under a rotation lock the page turns by its own button.
            let turn = app.buttons["Turn sideways"].firstMatch
            if turn.exists { turn.tap(); sleep(2) }
        }
        let w = app.windows.firstMatch.frame
        XCTAssertGreaterThan(w.width, w.height, "never turned sideways")
        check(app, "sideways", fit: false)
    }

    /// The keys bar up, down and up again, upright and sideways: each time
    /// the picture fills what is left, never the room it had before.
    func testKeysShownAndHidden() {
        for (fit, sideways) in [(false, false), (true, false), (false, true)] {
            let app = launch(fit: fit, keys: nil, touch: true)
            let name = "\(sideways ? "sideways" : "upright")-touch\(fit ? "-fit" : "")"
            XCTAssertTrue(app.otherElements["screen.topBar"].firstMatch.waitForExistence(timeout: 30))
            if sideways {
                XCUIDevice.shared.orientation = .landscapeLeft
                sleep(2)
                if app.windows.firstMatch.frame.width < app.windows.firstMatch.frame.height {
                    let turn = app.buttons["Turn sideways"].firstMatch
                    if turn.exists { turn.tap(); sleep(2) }
                }
            }
            // Keys up first, by the bar's own button.
            if keysBar(app) == nil {
                tap(app, "Show keys")
                sleep(1)
            }
            check(app, "\(name)-keys", fit: fit)
            XCTAssertNotNil(keysBar(app), "\(name): no keys bar")
            tap(app, "Hide keys")
            sleep(1)
            check(app, "\(name)-nokeys", fit: fit)
            XCTAssertNil(keysBar(app), "\(name): the keys bar stayed")
            tap(app, "Show keys")
            sleep(1)
            check(app, "\(name)-keys-again", fit: fit)
            XCUIDevice.shared.orientation = .portrait
            app.terminate()
        }
    }

    /// The Screen tab, not full screen: its status line (and the Full
    /// screen button on it) is a row above the picture, never over it.
    func testTabPage() {
        let app = launch(fit: false, keys: false, full: false)
        let full = app.buttons["Full screen"].firstMatch
        guard full.waitForExistence(timeout: 30) else { XCTFail("tab: no Full screen button"); return }
        sleep(4)
        guard let picture = picture(app) else { XCTFail("tab: no picture"); return }
        note("tab: window \(Self.text(app.windows.firstMatch.frame)) full screen button \(Self.text(full.frame)) picture \(Self.text(picture))")
        save("tab")
        XCTAssertLessThanOrEqual(full.frame.maxY, picture.minY + 0.5, "tab: the status line's button \(full.frame) over the picture \(picture)")
    }
}
