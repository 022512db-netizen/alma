import XCTest

/// "Fit to phone screen", measured: the room told the Mac (the canvas), the
/// display the Mac makes for it, the picture drawn, and the container the
/// picture has (below the top bar, above the keys bar or trackpad, clear of
/// the sides). The picture fills the container one way, within a point,
/// with the same black on both sides the other way, however the page is
/// laid out and whether the keys bar shows; and the top bar never covers
/// it. (A Duo half folded showed the top bar over the Mac's menu bar and
/// black above and below the picture, 2026-11-30.) Values and shots go to
/// DESIGN_SHOTS_DIR when it is set.
@MainActor
final class ScreenCanvasFitUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }
    override func tearDown() { XCUIDevice.shared.orientation = .portrait }

    /// `keys` nil: the keys bar left to the app, so its own button can turn
    /// it (a launch argument outranks what the app sets: tapping Hide keys
    /// did nothing).
    private func launch(folded: Bool, keys: Bool?) -> XCUIApplication {
        let app = XCUIApplication()
        var env = [
            "ALMA_DEV_SCREEN_MOUSE": "cursor", "ALMA_DEV_SCREEN_FULL": "1",
            "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN_PHONE_DISPLAY": "1",
        ]
        if folded { env["ALMA_DEV_SCREEN_LAPTOP"] = "1" }
        app.launchEnvironment = env
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US",
                                "-screen.fitPhone", "YES",
                                // The display at the room's own points: the
                                // other sizes tell the Mac 1.3× or 1.6× it.
                                "-screen.fitPhoneSize", "larger",
                                "-screen.mouseHintSeen", "YES", "-screen.touchHintSeen", "YES"]
        if let keys { app.launchArguments += ["-screen.keysShown", keys ? "YES" : "NO"] }
        app.launch()
        return app
    }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }
    private var suffix: String { ProcessInfo.processInfo.environment["DESIGN_SHOTS_SUFFIX"] ?? "" }

    private func save(_ name: String) {
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        guard let dir else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation
            .write(to: URL(fileURLWithPath: dir).appendingPathComponent("canvas-\(name)\(suffix).png"))
    }

    private func note(_ line: String) {
        print("canvas-fit: \(line)")
        guard let dir else { return }
        let url = URL(fileURLWithPath: dir).appendingPathComponent("canvas\(suffix).txt")
        let data = Data((line + "\n").utf8)
        if let h = try? FileHandle(forWritingTo: url) {
            h.seekToEndOfFile(); h.write(data); try? h.close()
        } else {
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? data.write(to: url)
        }
    }

    private static func text(_ r: CGRect) -> String {
        String(format: "%.1f,%.1f %.1f×%.1f", r.minX, r.minY, r.width, r.height)
    }

    private struct Probe {
        var told: CGSize?
        var mac: CGSize
        var container: CGRect
    }

    /// "told WxH mac WxH container x,y,w,h" (ScreenFullView.probe).
    private func probe(_ app: XCUIApplication) -> Probe? {
        let els = app.otherElements.matching(identifier: "screen.fitProbe").allElementsBoundByIndex.filter(\.exists)
        guard let label = els.last?.label else { return nil }
        let parts = label.split(separator: " ").map(String.init)
        guard parts.count == 6 else { return nil }
        func size(_ s: String) -> CGSize? {
            let n = s.split(separator: "x").compactMap { Double($0) }
            return n.count == 2 ? CGSize(width: n[0], height: n[1]) : nil
        }
        let c = parts[5].split(separator: ",").compactMap { Double($0) }
        guard c.count == 4, let mac = size(parts[3]) else { return nil }
        return Probe(told: size(parts[1]), mac: mac, container: CGRect(x: c[0], y: c[1], width: c[2], height: c[3]))
    }

    /// The picture drawn: the stage that tells the Mac its room (DEBUG
    /// value "… tells canvas"). The Screen tab's, under the full page,
    /// keeps a picture at its own room and tells nothing.
    private func stage(_ app: XCUIApplication, folded: Bool) -> CGRect? {
        let all = app.otherElements.matching(identifier: "screen.stage").allElementsBoundByIndex
            .filter { $0.exists && $0.frame.width > 0 && $0.frame.height > 0 }
        let telling = all.filter { ($0.value as? String)?.hasSuffix("tells canvas") == true }
        return (telling.last ?? all.last)?.frame
    }

    /// Picture `p` in container `c`: one way equal, the other centred.
    private static func fills(_ p: CGRect, _ c: CGRect) -> Bool {
        let w = abs(p.width - c.width) <= 1, h = abs(p.height - c.height) <= 1
        let inside = p.minX >= c.minX - 1 && p.maxX <= c.maxX + 1 && p.minY >= c.minY - 1 && p.maxY <= c.maxY + 1
        let across = abs((p.minX - c.minX) - (c.maxX - p.maxX)) <= 1
        let down = abs((p.minY - c.minY) - (c.maxY - p.maxY)) <= 1
        return inside && (w || h) && across && down
    }

    private func measure(_ tag: String, _ app: XCUIApplication, folded: Bool) {
        var last: (Probe, CGRect)?
        // The canvas is told 0.6 s after the room settles, the stand-in Mac
        // answers 0.3 s later, and the picture holds its old shape until a
        // frame of the new one: up to 20 s for all four to agree.
        for _ in 0..<40 {
            if let p = probe(app), let box = stage(app, folded: folded) {
                // The stage's frame is its box before the lid's scale, wider
                // than the lid when the picture is narrower than the page
                // (the bar in the lid's band): then the picture as drawn.
                let s = Self.fills(box, p.container) ? box : (ScreenFill.drawn(app, in: p.container) ?? box)
                last = (p, s)
                if let told = p.told, abs(told.width - p.container.width) <= 1, abs(told.height - p.container.height) <= 1,
                   p.mac.width > 0, p.mac.height > 0, told.height > 0,
                   abs(p.mac.width / p.mac.height - told.width / told.height) <= told.width / told.height * 0.005,
                   Self.fills(s, p.container) { break }
            }
            usleep(500_000)
        }
        guard let (p, picture) = last else { return XCTFail("\(tag): no probe or stage") }
        let window = app.windows.firstMatch.frame
        // The Close in sight: in the top bar's band, or on the deck below
        // the lid when half folded with room (the page under the cover
        // keeps one of its own, out of sight).
        let closes = app.buttons.matching(NSPredicate(format: "label == 'Close'")).allElementsBoundByIndex
        let bar = (closes.first { $0.isHittable } ?? closes.first { $0.exists })?.frame ?? .zero
        let told = p.told ?? .zero
        let c = p.container
        let marginX = (picture.minX - c.minX, c.maxX - picture.maxX)
        let marginY = (picture.minY - c.minY, c.maxY - picture.maxY)
        let ratio = { (s: CGSize) in s.height > 0 ? s.width / s.height : 0 }
        note("\(tag): window \(Int(window.width))×\(Int(window.height))"
             + " | told \(Int(told.width))×\(Int(told.height)) (\(String(format: "%.4f", ratio(told))))"
             + " | mac \(Int(p.mac.width))×\(Int(p.mac.height)) (\(String(format: "%.4f", ratio(p.mac))))"
             + " | picture \(Self.text(picture)) (\(String(format: "%.4f", ratio(picture.size))))"
             + " | container \(Self.text(c)) (\(String(format: "%.4f", ratio(c.size))))"
             + " | Δw \(String(format: "%.1f", c.width - picture.width)) Δh \(String(format: "%.1f", c.height - picture.height))"
             + " margins L/R \(String(format: "%.1f/%.1f", marginX.0, marginX.1)) T/B \(String(format: "%.1f/%.1f", marginY.0, marginY.1))"
             + " | top bar button bottom \(String(format: "%.1f", bar.maxY))")
        // Every stage on screen, for when the one taken is not the one drawn.
        let stages = app.otherElements.matching(identifier: "screen.stage").allElementsBoundByIndex.filter { $0.exists }
        note("\(tag): stages " + stages.map { "\(Self.text($0.frame)) [\(($0.value as? String) ?? "")]" }.joined(separator: " ; "))
        save(tag)
        XCTAssertEqual(told.width, c.width, accuracy: 1, "\(tag): told \(told) for a container \(c)")
        XCTAssertEqual(told.height, c.height, accuracy: 1, "\(tag): told \(told) for a container \(c)")
        XCTAssertEqual(ratio(p.mac), ratio(told), accuracy: ratio(told) * 0.005, "\(tag): the Mac's \(p.mac) is not the told shape \(told)")
        XCTAssertTrue(Self.fills(picture, c), "\(tag): picture \(picture) doesn't fill container \(c)")
        // The bar never covers the picture: above it, or below it on the deck.
        let clear = { (r: CGRect) in bar.maxY <= r.minY + 0.5 || bar.minY >= r.maxY - 0.5 }
        XCTAssertTrue(clear(c), "\(tag): the top bar \(bar) over the container \(c)")
        XCTAssertTrue(clear(picture), "\(tag): the top bar \(bar) over the picture \(picture)")
    }

    private func toggleKeys(_ app: XCUIApplication, show: Bool) {
        // The page under the cover keeps a top bar of its own, out of sight.
        // Its button still reads as hittable, so tap each until the
        // keys button turns over.
        let label = show ? "Show keys" : "Hide keys", other = show ? "Hide keys" : "Show keys"
        // Flat, the bar waits behind its handle: down for its button.
        ScreenFill.showBar(app)
        let all = app.buttons.matching(identifier: label)
        XCTAssertTrue(all.firstMatch.waitForExistence(timeout: 10), "no \(label) button")
        let shown = { app.buttons.matching(identifier: other).allElementsBoundByIndex.filter(\.isHittable).count }
        let before = shown()
        for b in all.allElementsBoundByIndex where b.isHittable {
            b.tap()
            for _ in 0..<10 where shown() <= before { usleep(300_000) }
            if shown() > before { ScreenFill.hideBar(app); return }
        }
        XCTFail("no \(label) button in sight turned the keys")
    }

    /// The keys bar up by its own button, if a run before left it down.
    private func keysUp(_ app: XCUIApplication) {
        ScreenFill.showBar(app)
        defer { ScreenFill.hideBar(app) }
        let show = app.buttons.matching(identifier: "Show keys")
        if show.firstMatch.waitForExistence(timeout: 3), show.allElementsBoundByIndex.contains(where: \.isHittable) {
            toggleKeys(app, show: true)
        }
    }

    /// A Duo half folded (the laptop: the lid above the hinge), with the
    /// keys bar chosen shown and hidden (the deck's keys take its place).
    func testHalfFolded() {
        for keys in [true, false] {
            let app = launch(folded: true, keys: keys)
            XCTAssertTrue(app.buttons["laptop.key.1"].waitForExistence(timeout: 30), "no laptop keyboard")
            measure("folded-keys-\(keys ? "on" : "off")", app, folded: true)
            app.terminate()
        }
    }

    /// Flat, upright, in mouse mode: the picture over the trackpad. The
    /// keys bar hidden then shown again: the canvas is told again each time.
    func testFlat() {
        let app = launch(folded: false, keys: nil)
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        keysUp(app)
        measure("flat-keys-on", app, folded: false)
        toggleKeys(app, show: false)
        measure("flat-keys-off", app, folded: false)
        toggleKeys(app, show: true)
        measure("flat-keys-on-again", app, folded: false)
    }

    /// Sideways (an iPhone, an iPad): between the bars, clear of the sides.
    func testSideways() {
        let app = launch(folded: false, keys: nil)
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        keysUp(app)
        XCUIDevice.shared.orientation = .landscapeLeft
        sleep(2)
        measure("sideways-keys-on", app, folded: false)
        toggleKeys(app, show: false)
        measure("sideways-keys-off", app, folded: false)
    }
}
