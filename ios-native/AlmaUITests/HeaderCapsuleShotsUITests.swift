import UIKit
import XCTest

/// The header's title capsule beside its circle buttons (one height, one
/// line), and the capsule held down, lifted for its menu and put back,
/// which must not lose its top and bottom. PNGs and the elements' frames (`frames.txt`)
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

    /// A chat with a project and a long title, the back swipe started and
    /// let go halfway so the page springs back: the bar must come back as
    /// it was — one capsule, between the back button and the trailing
    /// glass (Been, iPhone 17 Pro Max: "右滑一半回弹，项目名字出来，产生重叠").
    /// Runs without DESIGN_SHOTS_DIR; with it, shots before, mid-swipe and
    /// after.
    func testChatHeaderAfterCancelledBackSwipe() throws {
        try cancelledBackSwipe(under: nil, name: "list")
    }

    /// The same, over another chat (a thread link followed): the page
    /// under it has a capsule of its own, which the half swipe brings in.
    func testChatHeaderAfterCancelledBackSwipeOverChat() throws {
        try cancelledBackSwipe(under: "c3", name: "chat")
    }

    private func cancelledBackSwipe(under: String?, name: String) throws {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_THREADS_OPEN": "c2",
                                 "ALMA_DEV_THREADS_SUBAGENT": "1",
                                 "ALMA_DEV_THREADS_TITLE": "魔兽永恒术士转职建议以及天赋和装备的完整搭配方案"]
        app.launchEnvironment["ALMA_DEV_THREADS_LONG_META"] = "1"
        if let under { app.launchEnvironment["ALMA_DEV_THREADS_UNDER"] = under }
        app.launch()
        if under != nil { sleep(2) }
        sleep(4)
        let bar = app.navigationBars.firstMatch
        let subagents = bar.buttons.matching(NSPredicate(format: "label IN {'Subagents', '子 Agent'}")).firstMatch
        XCTAssertTrue(subagents.waitForExistence(timeout: 15))
        let before = capsule(app).frame
        let titles = titleCount(app)
        note("swipe \(name) before: capsule \(before) bars \(app.navigationBars.count) titles \(titleCount(app))")
        shot("chat-swipe-\(name)-before")

        note("swipe \(name) before texts: \(barTexts(app)) glass \(glassHeight(app))")
        // (how far, how long held): a short hold and a long one, the
        // second longer than the capsule's probe follows an animation.
        let swipes: [(CGFloat, TimeInterval)] = [(0.36, 0.3), (0.36, 2), (0.4, 3)]
        for (round, (reach, hold)) in zip(1..., swipes) {
            // From the left edge to under half the width, held there, then
            // let go with no speed: the pop is cancelled.
            let window = app.windows.firstMatch
            let start = window.coordinate(withNormalizedOffset: CGVector(dx: 0.005, dy: 0.5))
            let mid = window.coordinate(withNormalizedOffset: CGVector(dx: reach, dy: 0.5))
            // DESIGN_SHOTS_DIR/swiping is there while the finger is down:
            // a host-side loop (simctl io screenshot) can catch the bar
            // mid-swipe, which XCUIScreen can't while the press runs.
            let marker = dir.map { URL(fileURLWithPath: $0).appendingPathComponent("swiping") }
            if let marker { FileManager.default.createFile(atPath: marker.path, contents: Data("\(name)-\(round)".utf8)) }
            start.press(forDuration: 0.05, thenDragTo: mid, withVelocity: .slow, thenHoldForDuration: hold)
            if let marker { try? FileManager.default.removeItem(at: marker) }
            shot("chat-swipe-\(name)-released-\(round)")
            sleep(3)
            let bar = app.navigationBars.firstMatch
            XCTAssertTrue(subagents.waitForExistence(timeout: 5), "the chat is gone: the swipe went through")
            let cap = capsule(app)
            let back = bar.buttons.element(boundBy: 0)
            note("swipe \(name) after \(round): capsule \(cap.frame) back \(back.frame) subagents \(subagents.frame) bars \(app.navigationBars.count) titles \(titleCount(app))")
            note("swipe \(name) after \(round) texts: \(barTexts(app))")
            shot("chat-swipe-\(name)-after-\(round)")
            XCTAssertEqual(titleCount(app), titles, "the title is drawn more than once")
            XCTAssertEqual(capsuleCount(app), 1, "more than one title capsule in the bar")
            XCTAssertLessThanOrEqual(cap.frame.maxX, subagents.frame.minX - 8, "title capsule runs under the trailing glass")
            XCTAssertGreaterThan(cap.frame.minX, back.frame.maxX, "title capsule runs under the back button")
            XCTAssertEqual(cap.frame.width, before.width, accuracy: 1, "the capsule came back another size")
            XCTAssertEqual(cap.frame.midX, before.midX, accuracy: 1, "the capsule came back somewhere else")
            // Nothing clips this phone's bar: the glass is as tall as the
            // circles either side. Shorter, it kept a clip it met mid-swipe
            // and fell back to the smaller, tighter lines a clip calls for.
            XCTAssertEqual(glassHeight(app), 44, accuracy: 0.5, "the capsule kept a clip from the swipe")
        }
    }

    /// The bars' texts on screen, with where they are.
    private func barTexts(_ app: XCUIApplication) -> String {
        let screen = app.windows.firstMatch.frame
        return app.navigationBars.staticTexts.allElementsBoundByIndex
            .filter { $0.exists && screen.intersects($0.frame) }
            .map { "\($0.label)@\(Int($0.frame.minX)),\(Int($0.frame.minY)),\(Int($0.frame.width))x\(Int($0.frame.height))" }
            .joined(separator: " | ")
    }

    /// The title capsule's glass: the tallest of the bars' elements that
    /// read as the chat's title (the capsule's own text is its glass).
    private func glassHeight(_ app: XCUIApplication) -> CGFloat {
        let texts = app.navigationBars.staticTexts.matching(NSPredicate(format: "label BEGINSWITH '魔兽永恒术士'"))
        return texts.allElementsBoundByIndex.filter { $0.exists }.map { $0.frame.height }.max() ?? 0
    }

    /// How many capsule-wide buttons the bars show on screen.
    private func capsuleCount(_ app: XCUIApplication) -> Int {
        let screen = app.windows.firstMatch.frame
        return app.navigationBars.buttons.allElementsBoundByIndex
            .filter { $0.exists && $0.frame.width > 90 && screen.intersects($0.frame) && $0.isHittable }.count
    }

    /// How many of the bars' texts on screen read as the chat's title.
    private func titleCount(_ app: XCUIApplication) -> Int {
        let screen = app.windows.firstMatch.frame
        let texts = app.navigationBars.staticTexts.matching(NSPredicate(format: "label BEGINSWITH '魔兽永恒术士'"))
        return texts.allElementsBoundByIndex.filter { $0.exists && $0.isHittable && screen.intersects($0.frame) }.count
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

    /// The capsule's menu, opened and put away three times: the capsule is
    /// 44pt, as tall as the circle buttons either side, and its glass keeps
    /// its rim, top and bottom, the whole way — pressed, while the menu
    /// comes up, stands open, goes and after.
    ///
    /// It was the label of a SwiftUI Menu, whose button the bar holds at
    /// 36pt: around every open and close the system showed the 44pt glass
    /// through that button, cut flat, and fitting the glass into it made a
    /// squat 32pt bar. Now it is a button with a glass menu of our own.
    ///
    /// Here: the heights, and the rim at rest, open and after, from
    /// screenshots. A screenshot takes about a second and every tap waits
    /// for the app to go idle, so the test also prints RIMMARK lines (the
    /// capsule's frame, when it rested, opened and closed the menu) and
    /// `scripts/capsule-rim-check.sh` records the simulator meanwhile and
    /// judges every frame of the recording. Runs without DESIGN_SHOTS_DIR.
    func testHerdrHeaderMenuKeepsRim() throws { try menuKeepsRim(rail: false) }
    func testHerdrHeaderRailMenuKeepsRim() throws { try menuKeepsRim(rail: true) }

    private func menuKeepsRim(rail: Bool) throws {
        let name = rail ? "menu-rail" : "menu"
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-appearance", "dark"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p1"]
        if rail { app.launchEnvironment["ALMA_DEV_RAIL"] = "1" }
        XCUIDevice.shared.orientation = rail ? .landscapeLeft : .portrait
        app.launch()
        defer { app.terminate() }
        sleep(5)
        let cap = capsule(app)
        let frame = cap.frame
        let screen = app.windows.firstMatch.frame.size
        note("\(name): capsule \(frame)")
        // The capsule's frame is its glass: 44pt, never the 32pt bar.
        XCTAssertEqual(frame.height, 44, accuracy: 0.5, "\(name): the capsule is \(frame.height)pt, not 44")
        assertHeights(app, capsule: frame, circle: rail ? nil : app.navigationBars.firstMatch.buttons.element(boundBy: 0).frame, name)

        mark("screen \(screen.width) \(screen.height)")
        mark("cap \(frame.minX) \(frame.minY) \(frame.maxX) \(frame.maxY)")
        mark("rest")
        sleep(2)
        assertRim(app, button: frame, "\(name)-rest")

        let restart = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Restart'")).firstMatch
        for i in 0..<3 {
            mark("open")
            cap.tap()
            XCTAssertTrue(restart.waitForExistence(timeout: 3), "\(name): the menu didn't open")
            // Under the capsule, never over it.
            XCTAssertGreaterThanOrEqual(restart.frame.minY, frame.maxY, "\(name): the menu covers the capsule")
            if i == 0 {
                sleep(1)
                assertRim(app, button: frame, "\(name)-open")
            }
            mark("close")
            // Away from the menu (it hangs under the capsule): only closes it.
            app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.92)).tap()
            XCTAssertTrue(restart.waitForNonExistence(timeout: 3), "\(name): the menu didn't close")
            sleep(2)
        }
        mark("end")
        assertRim(app, button: frame, "\(name)-after")
        XCTAssertEqual(capsule(app).frame.height, 44, accuracy: 0.5, "\(name): the capsule came back another height")
    }

    /// The glass's height read off the pixels, rim to rim (the brightest
    /// row 13–30pt above the middle and below it, where the type and the
    /// marks are not), for the capsule and, beside it, the back button's
    /// circle: the capsule's must be 44pt and the circle's.
    private func assertHeights(_ app: XCUIApplication, capsule: CGRect, circle: CGRect?, _ name: String) {
        let shot = XCUIScreen.main.screenshot()
        guard let px = Pixels(shot.image, points: app.windows.firstMatch.frame.size) else {
            return XCTFail("\(name): no pixels")
        }
        let glass = glassSpan(px, midX: capsule.midX, half: capsule.width / 4, midY: capsule.midY)
        note("\(name): capsule glass \(glass)pt")
        XCTAssertEqual(glass, 44, accuracy: 1.5, "\(name): the capsule's glass is \(glass)pt, not 44")
        if let circle {
            let round = glassSpan(px, midX: circle.midX, half: 3, midY: circle.midY)
            note("\(name): circle glass \(round)pt")
            XCTAssertEqual(glass, round, accuracy: 1, "\(name): the capsule (\(glass)pt) isn't as tall as the circle beside it (\(round)pt)")
        }
    }

    private func glassSpan(_ px: Pixels, midX: CGFloat, half: CGFloat, midY: CGFloat) -> CGFloat {
        let s = px.scale
        let xs = Array(Int(((midX - half) * s).rounded())...Int(((midX + half) * s).rounded()))
        func row(_ y: Int) -> Double { xs.map { px.luma($0, y) }.reduce(0, +) / Double(max(1, xs.count)) }
        func brightest(_ from: CGFloat, _ to: CGFloat) -> Int {
            let ys = Array(Int((from * s).rounded())..<Int((to * s).rounded()))
            return ys.max { row($0) < row($1) } ?? 0
        }
        let top = brightest(midY - 30, midY - 13), bottom = brightest(midY + 13, midY + 30)
        return CGFloat(bottom - top + 1) / s
    }

    /// A line for capsule-rim-video.swift: `RIMMARK <what> <args> <epoch>`
    /// (the simulator's clock is the Mac's).
    private func mark(_ what: String) {
        let line = "RIMMARK \(what) \(String(format: "%.3f", Date().timeIntervalSince1970))"
        print(line)
        if let path = ProcessInfo.processInfo.environment["RIM_MARKS"],
           let h = FileHandle(forWritingAtPath: path) ?? (FileManager.default.createFile(atPath: path, contents: nil) ? FileHandle(forWritingAtPath: path) : nil) {
            h.seekToEndOfFile(); h.write((line + "\n").data(using: .utf8)!); try? h.close()
        }
    }

    /// The glass's rim at the top and bottom of the capsule (window
    /// points): each edge read across the capsule's middle half, from 6pt
    /// outside the button to 7pt inside. The rim is the brightest row in
    /// the first 9pt and must stand 10 above the glass 4–8px further in and
    /// 6 above the row 2px further out. Glass cut flat at a clip has no
    /// such line (its body runs up to the cut); a shadow or hairline
    /// outside the glass is darker than the rim. capsule-rim-video.swift
    /// applies the same rule to the recording.
    private func assertRim(_ app: XCUIApplication, button: CGRect, _ name: String) {
        let shot = XCUIScreen.main.screenshot()
        if let dir {
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? shot.pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(suffix).png"))
        }
        guard let px = Pixels(shot.image, points: app.windows.firstMatch.frame.size) else {
            return XCTFail("\(name): no pixels")
        }
        let s = px.scale, S = Int(s.rounded())
        let top = Int((button.minY * s).rounded()), bottom = Int((button.maxY * s).rounded())
        let x0 = Int(((button.minX + button.width / 4) * s).rounded())
        let x1 = Int(((button.maxX - button.width / 4) * s).rounded())
        let xs = Array(stride(from: x0, to: x1, by: 3))
        func row(_ y: Int) -> Double { xs.map { px.luma($0, y) }.reduce(0, +) / Double(max(1, xs.count)) }
        let sides: [(String, [Int])] = [
            ("top", Array((top - 6 * S)..<(top + 7 * S))),
            ("bottom", Array(stride(from: bottom + 6 * S - 1, to: bottom - 7 * S - 1, by: -1))),
        ]
        for (side, ys) in sides {
            let p = ys.map(row)
            let k = (0..<(9 * S)).max { p[$0] < p[$1] }!
            let inner = p[(k + 4)..<(k + 9)]
            let rim = p[k] - inner.reduce(0, +) / Double(inner.count)
            let lift = p[k] - p[max(0, k - 2)]
            let line = "\(name) \(side): rim at y=\(ys[k]) (\(String(format: "%.1f", Double(ys[k]) / s))pt) \(Int(rim)) over the glass, \(Int(lift)) over outside; profile \(p.map { Int($0) })"
            note(line)
            XCTAssertGreaterThanOrEqual(rim, 10, "\(line) — no rim at the glass's edge (cut flat)")
            XCTAssertGreaterThanOrEqual(lift, 6, "\(line) — no rim at the glass's edge (cut flat)")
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
