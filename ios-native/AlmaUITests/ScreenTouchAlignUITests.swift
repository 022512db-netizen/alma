import XCTest

/// "Fit to phone screen", touched: real taps on the picture, read back as
/// the fraction of the Mac's display the app sends (DEBUG
/// "screen.debugLastClick"), against where the tap was on the picture as
/// drawn (from a screenshot). In touch mode a finger on the picture's four
/// corners and its middle clicks within 2 of the Mac's pixels of what is
/// under it; in mouse mode (a Duo half folded always is) a tap clicks
/// where the pointer is drawn, also after the pointer is slid into each
/// corner. (A Duo half folded, 2026-11-30: taps that missed what they were
/// on.) Values and shots go to DESIGN_SHOTS_DIR when it is set.
@MainActor
final class ScreenTouchAlignUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }
    override func tearDown() { XCUIDevice.shared.orientation = .portrait }

    private func launch(folded: Bool, mouse: Bool, keys: Bool = true) -> XCUIApplication {
        let app = XCUIApplication()
        var env = [
            "ALMA_DEV_SCREEN_MOUSE": mouse ? "cursor" : "touch", "ALMA_DEV_SCREEN_FULL": "1",
            "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN_PHONE_DISPLAY": "1",
        ]
        if folded { env["ALMA_DEV_SCREEN_LAPTOP"] = "1" }
        if mouse { env["ALMA_DEV_SCREEN_CURSOR_SHAPE"] = "1" }
        app.launchEnvironment = env
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US",
                                "-screen.fitPhone", "YES", "-screen.keysShown", keys ? "YES" : "NO",
                                "-screen.mouseHintSeen", "YES", "-screen.touchHintSeen", "YES"]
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
            .write(to: URL(fileURLWithPath: dir).appendingPathComponent("touch-\(name)\(suffix).png"))
    }

    private func note(_ line: String) {
        print("touch-align: \(line)")
        guard let dir else { return }
        let url = URL(fileURLWithPath: dir).appendingPathComponent("touch\(suffix).txt")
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

    private static func size(_ s: Substring) -> CGSize? {
        let n = s.split(separator: "x").compactMap { Double($0) }
        return n.count == 2 ? CGSize(width: n[0], height: n[1]) : nil
    }

    /// The probe, "told WxH mac WxH container x,y,w,h" (ScreenFullView).
    private func probe(_ app: XCUIApplication) -> (told: CGSize?, mac: CGSize, container: CGRect)? {
        let els = app.otherElements.matching(identifier: "screen.fitProbe").allElementsBoundByIndex.filter(\.exists)
        guard let parts = els.last?.label.split(separator: " "), parts.count == 6, let mac = Self.size(parts[3]) else { return nil }
        let c = parts[5].split(separator: ",").compactMap { Double($0) }
        guard c.count == 4 else { return nil }
        return (Self.size(parts[1]), mac, CGRect(x: c[0], y: c[1], width: c[2], height: c[3]))
    }

    /// The Mac display and the picture as drawn, once the canvas is told,
    /// the Mac's display is of its shape and the picture fills the room.
    private func settle(_ tag: String, _ app: XCUIApplication) -> (mac: CGSize, picture: CGRect, container: CGRect)? {
        var last: (CGSize, CGRect, CGRect)?
        for _ in 0..<40 {
            if let p = probe(app), let told = p.told, told.height > 0, p.mac.height > 0,
               let drawn = ScreenFill.edged(app, in: p.container) {
                last = (p.mac, drawn, p.container)
                // The room told is the container's (rotated, folded, the
                // keys bar in or out), the Mac's display is its shape, and
                // the picture fills it.
                let told = abs(told.width - p.container.width) <= 1.5 && abs(told.height - p.container.height) <= 1.5
                let agree = abs(p.mac.width / p.mac.height - p.container.width / p.container.height) <= p.container.width / p.container.height * 0.005
                let fills = abs(drawn.width - p.container.width) <= 1.5 && abs(drawn.height - p.container.height) <= 1.5
                if told, agree, fills { break }
            }
            usleep(500_000)
        }
        guard let (mac, picture, container) = last else { XCTFail("\(tag): no probe or picture"); return nil }
        let ratio = { (s: CGSize) in s.height > 0 ? s.width / s.height : 0 }
        note("\(tag): container \(Self.text(container)) mac \(Int(mac.width))×\(Int(mac.height))"
             + " picture \(Self.text(picture)) ratios \(String(format: "%.4f %.4f %.4f", ratio(container.size), ratio(mac), ratio(picture.size)))")
        return (mac, picture, container)
    }

    /// The last click sent: "click fx,fy in WxH #n".
    private func lastClick(_ app: XCUIApplication) -> (f: CGPoint, display: CGSize, n: Int)? {
        let els = app.staticTexts.matching(identifier: "screen.debugLastClick").allElementsBoundByIndex.filter(\.exists)
        for el in els.reversed() {
            let parts = el.label.split(separator: " ")
            guard parts.count == 5, parts[0] == "click", let display = Self.size(parts[3]) else { continue }
            let f = parts[1].split(separator: ",").compactMap { Double($0) }
            guard f.count == 2, let n = Int(parts[4].dropFirst()) else { continue }
            return (CGPoint(x: f[0], y: f[1]), display, n)
        }
        return nil
    }

    private func clickAfter(_ n: Int, _ app: XCUIApplication) -> (f: CGPoint, display: CGSize, n: Int)? {
        for _ in 0..<20 {
            if let c = lastClick(app), c.n > n { return c }
            usleep(150_000)
        }
        return nil
    }

    /// The phone's screen has round corners: a picture running to the
    /// edges (flat, as Yosei's) reaches into them, where there is no glass
    /// to touch and a tap goes nowhere. A corner point there moves along
    /// the picture's side edge until it is on the glass.
    static func onGlass(_ p: CGPoint, _ w: CGRect) -> CGPoint {
        let r: CGFloat = 60
        let nearX = p.x - w.minX < r || w.maxX - p.x < r, nearY = p.y - w.minY < r || w.maxY - p.y < r
        guard nearX, nearY else { return p }
        // Along the edge the point is closest to.
        if min(p.x - w.minX, w.maxX - p.x) <= min(p.y - w.minY, w.maxY - p.y) {
            return CGPoint(x: p.x, y: p.y - w.minY < r ? w.minY + r : w.maxY - r)
        }
        return CGPoint(x: p.x - w.minX < r ? w.minX + r : w.maxX - r, y: p.y)
    }

    private func point(_ app: XCUIApplication, _ p: CGPoint) -> XCUICoordinate {
        let w = app.windows.firstMatch.frame
        return app.windows.firstMatch.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: p.x - w.minX, dy: p.y - w.minY))
    }

    /// Touch mode: a finger on the picture's corners (2 points in) and its
    /// middle clicks the Mac where the picture shows it.
    private func tapCorners(_ tag: String, _ app: XCUIApplication) {
        guard let (mac, pic, _) = settle(tag, app) else { return }
        save(tag)
        let i: CGFloat = 2
        let w = app.windows.firstMatch.frame
        let spots = [("top-left", CGPoint(x: pic.minX + i, y: pic.minY + i)), ("top-right", CGPoint(x: pic.maxX - i, y: pic.minY + i)),
                     ("bottom-left", CGPoint(x: pic.minX + i, y: pic.maxY - i)), ("bottom-right", CGPoint(x: pic.maxX - i, y: pic.maxY - i)),
                     ("middle", CGPoint(x: pic.midX, y: pic.midY))].map { ($0.0, Self.onGlass($0.1, w)) }
        var worst: CGFloat = 0
        for (name, p) in spots {
            let before = lastClick(app)?.n ?? 0
            point(app, p).tap()
            guard let c = clickAfter(before, app) else { XCTFail("\(tag) \(name): no click sent for a tap at \(p)"); continue }
            let want = CGPoint(x: (p.x - pic.minX) / pic.width, y: (p.y - pic.minY) / pic.height)
            let err = hypot((c.f.x - want.x) * c.display.width, (c.f.y - want.y) * c.display.height)
            worst = max(worst, err)
            note(String(format: "%@ %@: tap %.1f,%.1f → sent %.4f,%.4f of %.0f×%.0f, under the finger %.4f,%.4f → off by %.2f Mac px",
                        tag, name, p.x, p.y, c.f.x, c.f.y, c.display.width, c.display.height, want.x, want.y, err))
            XCTAssertEqual(c.display.width, mac.width, accuracy: 0.5, "\(tag): clicks go to \(c.display), the Mac made \(mac)")
            XCTAssertLessThanOrEqual(err, 2, "\(tag) \(name): the click landed \(err) Mac px from what the tap was on")
            usleep(700_000)  // never a double click
        }
        note(String(format: "%@: worst %.2f Mac px", tag, worst))
    }

    /// The pointer drawn over the picture in front (its centre is the
    /// stand-in Mac's I-beam's hot spot).
    private func pointer(_ app: XCUIApplication, in pic: CGRect) -> CGPoint? {
        let front = app.images.matching(identifier: "screen.cursorShape").allElementsBoundByIndex
            .filter { $0.exists && ($0.value as? String) == "front" }
        guard let f = front.last?.frame else { return nil }
        return CGPoint(x: f.midX, y: f.midY)
    }

    /// Mouse mode: the pointer slid into each corner and back to the
    /// middle; a tap clicks where it is drawn.
    private func clickWherePointerIs(_ tag: String, _ app: XCUIApplication) {
        guard let (_, pic, _) = settle(tag, app) else { return }
        let mid = CGPoint(x: pic.midX, y: pic.midY)
        let slides: [(String, CGVector)] = [("as it starts", .zero),
                                            ("top-left", CGVector(dx: -1, dy: -1)), ("bottom-right", CGVector(dx: 1, dy: 1)),
                                            ("top-right", CGVector(dx: 1, dy: -1)), ("bottom-left", CGVector(dx: -1, dy: 1)),
                                            ("back in", CGVector(dx: 0.35, dy: -0.3))]
        var worst: CGFloat = 0
        for (name, way) in slides {
            if way != .zero {
                let times = name == "back in" ? 1 : 3
                for _ in 0..<times {
                    let start = point(app, CGPoint(x: mid.x - way.dx * pic.width * 0.3, y: mid.y - way.dy * pic.height * 0.3))
                    start.press(forDuration: 0.05, thenDragTo: start.withOffset(CGVector(dx: way.dx * pic.width * 0.6, dy: way.dy * pic.height * 0.6)))
                    usleep(400_000)
                }
            }
            usleep(600_000)
            guard let drawn = pointer(app, in: pic) else { XCTFail("\(tag) \(name): no pointer drawn"); continue }
            if name == "bottom-right" { save("\(tag)-pointer-bottom-right") }
            let before = lastClick(app)?.n ?? 0
            point(app, mid).tap()
            guard let c = clickAfter(before, app) else { XCTFail("\(tag) \(name): no click sent"); continue }
            let want = CGPoint(x: (drawn.x - pic.minX) / pic.width, y: (drawn.y - pic.minY) / pic.height)
            let err = hypot((c.f.x - want.x) * c.display.width, (c.f.y - want.y) * c.display.height)
            worst = max(worst, err)
            note(String(format: "%@ pointer %@: drawn at %.1f,%.1f (%.4f,%.4f of the picture) → click sent %.4f,%.4f of %.0f×%.0f → off by %.2f Mac px",
                        tag, name, drawn.x, drawn.y, want.x, want.y, c.f.x, c.f.y, c.display.width, c.display.height, err))
            XCTAssertLessThanOrEqual(err, 2, "\(tag) \(name): the click went \(err) Mac px from the pointer drawn at \(drawn)")
            usleep(700_000)
        }
        note(String(format: "%@: worst %.2f Mac px", tag, worst))
        save(tag)
    }

    /// A Duo half folded (the laptop), keys bar on and off: always the
    /// trackpad, so a tap clicks at the pointer.
    func testHalfFoldedClicksWhereThePointerIs() {
        for keys in [true, false] {
            let app = launch(folded: true, mouse: true, keys: keys)
            XCTAssertTrue(app.buttons["laptop.key.1"].waitForExistence(timeout: 30), "no laptop keyboard")
            clickWherePointerIs("folded-keys-\(keys ? "on" : "off")", app)
            app.terminate()
        }
    }

    /// Upright (a Duo opened out flat) in touch mode.
    func testUprightTapsLandOnWhatTheyAreOn() {
        let app = launch(folded: false, mouse: false)
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        tapCorners("upright-touch", app)
    }

    /// Sideways (an iPhone, an iPad) in touch mode.
    func testSidewaysTapsLandOnWhatTheyAreOn() {
        let app = launch(folded: false, mouse: false)
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        XCUIDevice.shared.orientation = .landscapeLeft
        sleep(2)
        tapCorners("sideways-touch", app)
    }

    /// Sideways in mouse mode: a tap clicks where the pointer is drawn.
    func testSidewaysClicksWhereThePointerIs() {
        let app = launch(folded: false, mouse: true)
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        XCUIDevice.shared.orientation = .landscapeLeft
        sleep(2)
        clickWherePointerIs("sideways-mouse", app)
    }
}
