import UIKit
import XCTest

/// The header's title capsule beside its circle buttons (one height, one
/// line), and the capsule held down, lifted for its menu, which must not
/// lose its top and bottom. PNGs and the elements' frames (`frames.txt`)
/// go to DESIGN_SHOTS_DIR, to look over; skipped without it. The frames
/// alone can't settle the heights: a toolbar button's accessibility frame
/// is its label, not the glass drawn around it.
final class HeaderCapsuleShotsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }
    override func tearDown() { XCUIDevice.shared.orientation = .portrait }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }
    private var suffix: String { ProcessInfo.processInfo.environment["DESIGN_SHOTS_SUFFIX"] ?? "" }

    private func shot(_ name: String) {
        guard let dir else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation
            .write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(suffix).png"))
    }

    private func note(_ line: String) {
        guard let dir else { return }
        let url = URL(fileURLWithPath: dir).appendingPathComponent("frames\(suffix).txt")
        let old = (try? String(contentsOf: url, encoding: .utf8)) ?? ""
        try? (old + line + "\n").write(to: url, atomically: true, encoding: .utf8)
    }

    /// The bar's widest button is the title capsule.
    private func capsule(_ app: XCUIApplication) -> XCUIElement {
        let bar = app.navigationBars.firstMatch
        XCTAssertTrue(bar.waitForExistence(timeout: 30))
        var best: XCUIElement?
        for b in bar.buttons.allElementsBoundByIndex where b.frame.width > (best?.frame.width ?? 0) { best = b }
        return best ?? bar.buttons.firstMatch
    }

    private func check(_ app: XCUIApplication, _ name: String, circle: XCUIElement) {
        let cap = capsule(app)
        XCTAssertTrue(circle.waitForExistence(timeout: 10))
        note("\(name): capsule \(cap.frame) circle \(circle.frame)")
        shot("\(name)-rest")
    }

    func testChatHeader() throws {
        try XCTSkipIf(dir == nil, "DESIGN_SHOTS_DIR not set")
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "design", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_DESIGN_IDLE": "1", "ALMA_DEV_DESIGN_LONG": "12"]
        app.launch()
        sleep(3)
        let circle = app.navigationBars.firstMatch.buttons.matching(NSPredicate(format: "label IN {'Workspace', '工作区'}")).firstMatch
        check(app, "chat", circle: circle)
        capsule(app).press(forDuration: 1.2)
        sleep(1)
        shot("chat-held")
    }

    /// A long title in a chat that has delegated, pushed over the list (a
    /// back button on the left, the capsule centred): the bar's trailing
    /// glass holds two circles (Subagents, Workspace), and the capsule must
    /// end short of it, not run under it (Been, iPhone 17 Pro Max). Runs
    /// without DESIGN_SHOTS_DIR.
    func testChatHeaderLongTitleClearsSubagents() throws {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_THREADS_OPEN": "c2",
                                 "ALMA_DEV_THREADS_SUBAGENT": "1",
                                 "ALMA_DEV_THREADS_TITLE": "魔兽永恒术士转职建议以及天赋和装备的完整搭配方案"]
        app.launch()
        sleep(4)
        let bar = app.navigationBars.firstMatch
        let subagents = bar.buttons.matching(NSPredicate(format: "label IN {'Subagents', '子 Agent'}")).firstMatch
        XCTAssertTrue(subagents.waitForExistence(timeout: 15))
        let cap = capsule(app)
        let back = bar.buttons.element(boundBy: 0)
        note("long-title: capsule \(cap.frame) back \(back.frame) subagents \(subagents.frame) window \(app.windows.firstMatch.frame)")
        shot("chat-long-title")
        // The button's frame is its symbol; the trailing glass starts ~4pt
        // left of it.
        XCTAssertLessThanOrEqual(cap.frame.maxX, subagents.frame.minX - 8, "title capsule runs under the trailing glass")
        XCTAssertGreaterThan(cap.frame.minX, back.frame.maxX, "title capsule runs under the back button")
    }

    func testHerdrHeader() throws {
        try XCTSkipIf(dir == nil, "DESIGN_SHOTS_DIR not set")
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p1"]
        app.launch()
        sleep(4)
        let bar = app.navigationBars.firstMatch
        XCTAssertTrue(bar.waitForExistence(timeout: 30))
        // Back sits left of the capsule.
        check(app, "herdr", circle: bar.buttons.element(boundBy: 0))
        capsule(app).tap()
        sleep(1)
        shot("herdr-menu")
    }

    /// The bar stood up along the right edge (iPhone Duo), stood in for by
    /// a phone turned sideways: the title is alone in the top strip, and
    /// its glass must keep its rounded top and bottom there, at the top of
    /// the conversation and at its foot.
    func testHerdrHeaderRail() throws {
        try XCTSkipIf(dir == nil, "DESIGN_SHOTS_DIR not set")
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p1",
                                 "ALMA_DEV_RAIL": "1"]
        // The Duo's title strip clips the slot (~33pt); the simulator's
        // doesn't, so DESIGN_BAR_CLIP stands it in (and _NOFIT shows the
        // glass as it was, unfitted).
        let env = ProcessInfo.processInfo.environment
        if let clip = env["DESIGN_BAR_CLIP"], !clip.isEmpty { app.launchEnvironment["ALMA_DEV_BAR_CLIP"] = clip }
        if env["DESIGN_BAR_CLIP_NOFIT"]?.isEmpty == false { app.launchEnvironment["ALMA_DEV_BAR_CLIP_NOFIT"] = "1" }
        XCUIDevice.shared.orientation = .landscapeLeft
        app.launch()
        sleep(5)
        note("rail: capsule \(capsule(app).frame) window \(app.windows.firstMatch.frame)")
        shot("herdr-rail-rest")
        let list = app.scrollViews.firstMatch.exists ? app.scrollViews.firstMatch : app.collectionViews.firstMatch
        list.swipeDown(velocity: .fast); list.swipeDown(velocity: .fast)
        sleep(2)
        shot("herdr-rail-top")
        list.swipeUp(velocity: .fast); list.swipeUp(velocity: .fast); list.swipeUp(velocity: .fast)
        sleep(2)
        shot("herdr-rail-bottom")
    }

    /// The title strip clipping the slot at 33, 31, 29 and 26pt: at every
    /// height the glass sits inside the clip with its rim, top and bottom,
    /// drawn — never cut flat by it. Read off the pixels: the row just
    /// inside each clip edge must still be what's behind the bar (nothing
    /// drawn up to the edge), and the glass, further in, must arrive over
    /// a rim brighter than the glass inside it. At rest and mid-scroll.
    /// Runs without DESIGN_SHOTS_DIR; with it, the shots are kept.
    func testHerdrHeaderRailClipsNoHardEdge() throws {
        for clip in [33, 31, 29, 26] {
            let app = XCUIApplication()
            app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-appearance", "dark"]
            app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p1",
                                     "ALMA_DEV_RAIL": "1", "ALMA_DEV_BAR_CLIP": "\(clip)"]
            XCUIDevice.shared.orientation = .landscapeLeft
            app.launch()
            sleep(5)
            assertNoHardEdge(app, clip: CGFloat(clip), "clip\(clip)-rest")
            let list = app.scrollViews.firstMatch.exists ? app.scrollViews.firstMatch : app.collectionViews.firstMatch
            if list.exists {
                // Held mid-drag, the bar's edge effect is half in.
                let from = list.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.7))
                let to = list.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.45))
                from.press(forDuration: 0.1, thenDragTo: to, withVelocity: .slow, thenHoldForDuration: 0.6)
                assertNoHardEdge(app, clip: CGFloat(clip), "clip\(clip)-scrolled")
            }
            app.terminate()
        }
    }

    private func assertNoHardEdge(_ app: XCUIApplication, clip: CGFloat, _ name: String) {
        let cap = capsule(app)
        let shot = XCUIScreen.main.screenshot()
        if let dir {
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? shot.pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(suffix).png"))
        }
        guard let px = Pixels(shot.image, points: app.windows.firstMatch.frame.size) else {
            return XCTFail("\(name): no pixels")
        }
        let s = px.scale
        // The dev clip is a band `clip` tall centred on the capsule.
        let mid = cap.frame.midY
        let top = Int(((mid - clip / 2) * s).rounded())
        let bottom = Int(((mid + clip / 2) * s).rounded()) - 1
        // Columns across the capsule's middle half, where its glass is.
        let x0 = Int((cap.frame.minX + cap.frame.width * 0.25) * s)
        let x1 = Int((cap.frame.maxX - cap.frame.width * 0.25) * s)
        let xs = Array(stride(from: x0, to: x1, by: max(1, (x1 - x0) / 40)))
        func row(_ y: Int) -> [Double] { xs.map { px.luma($0, y) } }
        func diff(_ a: [Double], _ b: [Double]) -> Double {
            zip(a, b).map { abs($0 - $1) }.reduce(0, +) / Double(max(1, a.count))
        }
        let edges: [(String, Int, Int)] = [("top", top, 1), ("bottom", bottom, -1)]
        for (side, edge, inward) in edges {
            // Behind the bar: just outside the clip, where nothing of the slot is drawn.
            let behind = row(edge - inward * 2)
            let profile = (0..<Int(clip * s / 2)).map { diff(row(edge + inward * $0), behind) }
            let line = "\(name) \(side): edge y=\(edge) profile \(profile.prefix(14).map { Int($0) })"
            note(line)
            // Nothing drawn up to the clip: the row inside it is still what's behind.
            XCTAssertLessThan(profile[0], 6, "\(line) — the glass reaches the clip edge (cut flat)")
            guard let first = profile.firstIndex(where: { $0 >= 6 }) else {
                XCTFail("\(line) — no glass found inside the clip"); continue
            }
            XCTAssertGreaterThanOrEqual(first, 1, "\(line) — glass starts at the edge")
            // The glass's first row is its rim: brighter than the glass
            // body further in (a cut edge would be body all the way out).
            let body = profile.dropFirst(first + 2).prefix(6).max() ?? 0
            XCTAssertGreaterThan(profile[first], body + 1, "\(line) — no rim highlight at the glass edge")
        }
    }
}

/// A screenshot's pixels, drawn upright (as the UI was, turned or not).
private struct Pixels {
    let data: [UInt8]
    let width: Int
    let height: Int
    let scale: CGFloat

    init?(_ image: UIImage, points: CGSize) {
        let format = UIGraphicsImageRendererFormat()
        format.scale = image.scale
        let drawn = UIGraphicsImageRenderer(size: image.size, format: format).image { _ in image.draw(at: .zero) }
        guard let cg = drawn.cgImage, points.width > 0 else { return nil }
        width = cg.width
        height = cg.height
        scale = CGFloat(cg.width) / points.width
        var bytes = [UInt8](repeating: 0, count: width * height * 4)
        guard let ctx = CGContext(data: &bytes, width: width, height: height, bitsPerComponent: 8, bytesPerRow: width * 4,
                                  space: CGColorSpaceCreateDeviceRGB(),
                                  bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return nil }
        ctx.draw(cg, in: CGRect(x: 0, y: 0, width: width, height: height))
        data = bytes
    }

    func luma(_ x: Int, _ y: Int) -> Double {
        let x = min(max(0, x), width - 1), y = min(max(0, y), height - 1)
        let i = (y * width + x) * 4
        return 0.299 * Double(data[i]) + 0.587 * Double(data[i + 1]) + 0.114 * Double(data[i + 2])
    }
}
