import XCTest

/// The picture against the room it is laid out in (the stage's DEBUG
/// "screen.room": what the top bar, the keys bar or trackpad and the safe
/// area leave): aspect-fit, one side edge to edge, the black on the other
/// even. A Duo's picture "only moved up" instead (2026-11-29 21:46).
@MainActor
enum ScreenFill {
    // MARK: The full page's bar

    // Flat, the full page is the picture edge to edge and its bar (Close,
    // Turn, Mouse mode, keys...) waits behind a handle at the top (as
    // Yosei's, 2026-12-06). A tap on the handle brings the bar down; the
    // same tap, or one beside it, puts it away.

    static func handle(_ app: XCUIApplication) -> XCUIElement {
        app.buttons.matching(identifier: "screen.controlsHandle").firstMatch
    }

    /// Whatever shows the full page is up: its bar, or the handle it
    /// waits behind (flat with a picture).
    static func fullPage(_ app: XCUIApplication) -> XCUIElement {
        app.descendants(matching: .any)
            .matching(NSPredicate(format: "identifier IN %@", ["screen.topBar", "screen.controlsHandle"])).firstMatch
    }

    /// The full page is up: its handle, or its bar (no picture yet, folded).
    static func isFull(_ app: XCUIApplication) -> Bool {
        handle(app).exists || app.buttons["Turn sideways"].firstMatch.exists || app.buttons["Turn upright"].firstMatch.exists
    }

    /// The full page's zoom, read off its probe; 1 when there is none.
    static func zoom(_ app: XCUIApplication) -> Double {
        let label = app.otherElements["screen.padProbe"].firstMatch.label
        guard let r = label.range(of: "zoom=") else { return 1 }
        return Double(label[r.upperBound...].prefix { "0123456789.".contains($0) }) ?? 1
    }

    /// Waits up to `timeout` for the page to be zoomed in.
    static func zoomed(_ app: XCUIApplication, timeout: TimeInterval = 3) -> Bool {
        let end = Date().addingTimeInterval(timeout)
        repeat {
            if zoom(app) > 1.01 { return true }
            usleep(200_000)
        } while Date() < end
        return false
    }

    /// Brings the bar down when it is put away.
    static func showBar(_ app: XCUIApplication) {
        let h = handle(app)
        guard h.exists, h.label == "Show Controls" else { return }
        h.tap()
        _ = app.otherElements["screen.topBar"].firstMatch.waitForExistence(timeout: 3)
    }

    /// Puts the bar away again, so a touch on the picture reaches the Mac.
    static func hideBar(_ app: XCUIApplication) {
        let h = handle(app)
        guard h.exists, h.isHittable, h.label == "Hide Controls" else { return }
        h.tap()
        sleep(1)
    }

    /// The bar's button `label`, the bar brought down for it when it is
    /// not there already (the keys bar has a Hide keys of its own).
    static func barButton(_ app: XCUIApplication, _ label: String, timeout: TimeInterval = 10) -> XCUIElement {
        let b = app.buttons[label].firstMatch
        if !(b.exists && b.isHittable) { showBar(app) }
        _ = b.waitForExistence(timeout: timeout)
        return b
    }

    /// Taps the bar's button `label` and puts the bar away after.
    static func tapBar(_ app: XCUIApplication, _ label: String, timeout: TimeInterval = 10) -> Bool {
        let b = barButton(app, label, timeout: timeout)
        guard b.exists else { hideBar(app); return false }
        b.tap()
        sleep(1)
        hideBar(app)
        return true
    }

    /// The room around the picture `p` (the smallest, the page's stage
    /// under the cover has its own).
    static func room(_ app: XCUIApplication, around p: CGRect) -> CGRect? {
        all(app)
            .filter { $0.width > 0 && $0.height > 0 && $0.insetBy(dx: -1, dy: -1).contains(p) }
            .min { $0.width * $0.height < $1.width * $1.height }
    }

    /// Every room marker's frame, whatever element type it comes as.
    static func all(_ app: XCUIApplication) -> [CGRect] {
        app.descendants(matching: .any).matching(identifier: "screen.room").allElementsBoundByIndex.map(\.frame)
    }

    /// Of `stages`, the one shown: only a shown stage has a room marker
    /// (the Screen tab's under the full page keeps its stage, hittable to
    /// XCUI, at the same top). Nil when none sits in a room.
    static func shown(_ app: XCUIApplication, of stages: [XCUIElement]) -> XCUIElement? {
        let rooms = all(app).filter { $0.width > 0 && $0.height > 0 }
        return stages.first { s in rooms.contains { $0.insetBy(dx: -1, dy: -1).contains(s.frame) } }
    }

    /// The room the stage with frame `box` is shown in: the smallest
    /// marker that holds most of it (the stage's own frame is the box
    /// before the lid's scale, and runs under the home indicator).
    static func room(_ app: XCUIApplication, of box: CGRect) -> CGRect? {
        all(app).filter { r in
            guard r.width > 0, r.height > 0 else { return false }
            let i = r.intersection(box)
            return !i.isNull && i.width * i.height >= r.width * r.height / 2
        }.min { $0.width * $0.height < $1.width * $1.height }
    }

    /// The picture as drawn, from a screenshot: what isn't black in the
    /// room (and the 3 points above it, so a picture reaching up toward
    /// the top bar shows), in the window's points. Rows and columns count
    /// when they hold at least half as much as the fullest one, so the
    /// Duo's status pill or a cursor isn't taken for the picture. The
    /// shot is in the screen's portrait; sideways, it is turned to the
    /// window. This is what a person sees, where the stage's frame is
    /// the box before the lid's scale. Nil when nothing is found.
    static func drawn(_ app: XCUIApplication, in room: CGRect) -> CGRect? {
        let window = app.windows.firstMatch.frame
        guard window.width > 0, let cg = XCUIScreen.main.screenshot().image.cgImage else { return nil }
        let w = cg.width, h = cg.height
        // Sideways: the window is wide, the shot tall.
        let turned = (window.width > window.height) != (w > h)
        let k = CGFloat(turned ? h : w) / window.width
        var px = [UInt8](repeating: 0, count: w * h * 4)
        let drew: Bool = px.withUnsafeMutableBytes { buf in
            guard let ctx = CGContext(data: buf.baseAddress, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
                                      space: CGColorSpaceCreateDeviceRGB(),
                                      bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return false }
            ctx.draw(cg, in: CGRect(x: 0, y: 0, width: w, height: h))
            return true
        }
        guard drew else { return nil }
        let left = XCUIDevice.shared.orientation != .landscapeRight
        // The shot's pixel under the window's pixel (x, y).
        func at(_ x: Int, _ y: Int) -> Int {
            guard turned else { return (y * w + x) * 4 }
            // Turned left, the window's top is the shot's right edge;
            // turned right, its left edge.
            return left ? (x * w + (w - 1 - y)) * 4 : ((h - 1 - x) * w + y) * 4
        }
        let ww = turned ? h : w, wh = turned ? w : h
        let r = room.offsetBy(dx: -window.minX, dy: -window.minY)
        let x0 = max(0, Int((r.minX * k).rounded())), x1 = min(ww, Int((r.maxX * k).rounded()))
        let y0 = max(0, Int(((r.minY - 3) * k).rounded())), y1 = min(wh, Int((r.maxY * k).rounded()))
        guard x1 > x0, y1 > y0 else { return nil }
        var rows = [Int](repeating: 0, count: y1 - y0), cols = [Int](repeating: 0, count: x1 - x0)
        px.withUnsafeBufferPointer { p in
            for y in y0..<y1 {
                for x in x0..<x1 {
                    let i = at(x, y)
                    if max(p[i], p[i + 1], p[i + 2]) > 28 { rows[y - y0] += 1; cols[x - x0] += 1 }
                }
            }
        }
        guard let fullRow = rows.max(), let fullCol = cols.max(), fullRow > 0, fullCol > 0 else { return nil }
        guard let top = rows.firstIndex(where: { $0 * 2 >= fullRow }), let bottom = rows.lastIndex(where: { $0 * 2 >= fullRow }),
              let first = cols.firstIndex(where: { $0 * 2 >= fullCol }), let last = cols.lastIndex(where: { $0 * 2 >= fullCol })
        else { return nil }
        return CGRect(x: CGFloat(x0 + first) / k + window.minX, y: CGFloat(y0 + top) / k + window.minY,
                      width: CGFloat(last + 1 - first) / k, height: CGFloat(bottom + 1 - top) / k)
    }

    /// The stand-in Mac's picture as drawn, to the pixel: the box round
    /// its orange edge (ScreenLiveModel.debugDesktop strokes one round
    /// the whole display), in the window's points. Nil when none shows.
    static func edged(_ app: XCUIApplication, in room: CGRect) -> CGRect? {
        let window = app.windows.firstMatch.frame
        guard window.width > 0, let cg = XCUIScreen.main.screenshot().image.cgImage else { return nil }
        let w = cg.width, h = cg.height
        let turned = (window.width > window.height) != (w > h)
        let k = CGFloat(turned ? h : w) / window.width
        var px = [UInt8](repeating: 0, count: w * h * 4)
        let drew: Bool = px.withUnsafeMutableBytes { buf in
            guard let ctx = CGContext(data: buf.baseAddress, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
                                      space: CGColorSpaceCreateDeviceRGB(),
                                      bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return false }
            ctx.draw(cg, in: CGRect(x: 0, y: 0, width: w, height: h))
            return true
        }
        guard drew else { return nil }
        let left = XCUIDevice.shared.orientation != .landscapeRight
        func at(_ x: Int, _ y: Int) -> Int {
            guard turned else { return (y * w + x) * 4 }
            return left ? (x * w + (w - 1 - y)) * 4 : ((h - 1 - x) * w + y) * 4
        }
        let ww = turned ? h : w, wh = turned ? w : h
        let r = room.insetBy(dx: -4, dy: -4).offsetBy(dx: -window.minX, dy: -window.minY)
        let x0 = max(0, Int((r.minX * k).rounded())), x1 = min(ww, Int((r.maxX * k).rounded()))
        let y0 = max(0, Int((r.minY * k).rounded())), y1 = min(wh, Int((r.maxY * k).rounded()))
        guard x1 > x0, y1 > y0 else { return nil }
        var minX = Int.max, minY = Int.max, maxX = -1, maxY = -1
        px.withUnsafeBufferPointer { p in
            for y in y0..<y1 {
                for x in x0..<x1 {
                    let i = at(x, y)
                    let (rr, g, b) = (Int(p[i]), Int(p[i + 1]), Int(p[i + 2]))
                    guard rr > 200, g > 80, g < 180, b < 70 else { continue }
                    minX = min(minX, x); maxX = max(maxX, x); minY = min(minY, y); maxY = max(maxY, y)
                }
            }
        }
        guard maxX > minX, maxY > minY else { return nil }
        return CGRect(x: CGFloat(minX) / k + window.minX, y: CGFloat(minY) / k + window.minY,
                      width: CGFloat(maxX + 1 - minX) / k, height: CGFloat(maxY + 1 - minY) / k)
    }

    /// Every stage's frame (h: hittable), for a failure message.
    static func stages(_ app: XCUIApplication) -> String {
        app.otherElements.matching(identifier: "screen.stage").allElementsBoundByIndex
            .map { "\($0.frame)\($0.isHittable ? " h" : "")" }.joined(separator: ", ")
    }

    static func text(_ r: CGRect) -> String {
        String(format: "%.1f,%.1f %.1f×%.1f", r.minX, r.minY, r.width, r.height)
    }

    /// "room … picture …, fills the height, 52.0 | 52.0 beside it".
    static func describe(_ p: CGRect, in room: CGRect) -> String {
        let side = String(format: "%.1f | %.1f", p.minX - room.minX, room.maxX - p.maxX)
        let ends = String(format: "%.1f | %.1f", p.minY - room.minY, room.maxY - p.maxY)
        let wide = abs(p.width - room.width) <= 1, tall = abs(p.height - room.height) <= 1
        let how = wide && tall ? "fills both" : wide ? "fills the width, above | below \(ends)"
            : tall ? "fills the height, left | right \(side)" : "fills neither, left | right \(side), above | below \(ends)"
        return "room \(text(room)) picture \(text(p)), \(how)"
    }

    static func check(_ p: CGRect, in room: CGRect, _ tag: String, both: Bool = false,
                      file: StaticString = #filePath, line: UInt = #line) {
        let wide = abs(p.width - room.width) <= 1, tall = abs(p.height - room.height) <= 1
        XCTAssertTrue(wide || tall, "\(tag): \(describe(p, in: room))", file: file, line: line)
        if both {
            // At the room's shape (fit to phone): to a point or two, the
            // Mac's display is whole pixels.
            XCTAssertEqual(p.width, room.width, accuracy: 2, "\(tag): \(describe(p, in: room))", file: file, line: line)
            XCTAssertEqual(p.height, room.height, accuracy: 2, "\(tag): \(describe(p, in: room))", file: file, line: line)
        }
        XCTAssertEqual(p.minX - room.minX, room.maxX - p.maxX, accuracy: 1, "\(tag): uneven sides, \(describe(p, in: room))", file: file, line: line)
        XCTAssertEqual(p.minY - room.minY, room.maxY - p.maxY, accuracy: 1, "\(tag): uneven ends, \(describe(p, in: room))", file: file, line: line)
    }
}
