import XCTest

/// Mouse mode shows one pointer on the Mac's picture, never two: the
/// phone's, in the Mac's cursor shape and at the Mac's size in the
/// picture's scale (the Mac leaves its own out of the video). On the
/// full page and in the laptop layout alike. Shots go to DESIGN_SHOTS_DIR
/// when it is set.
@MainActor
final class ScreenOneCursorUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    /// The stand-in Mac is 1512 points wide; its I-beam is 9×18 points.
    private let macWidth: CGFloat = 1512

    private func launch(_ env: [String: String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = env.merging([
            "ALMA_DEV_SCREEN_MOUSE": "cursor", "ALMA_DEV_SCREEN_CURSOR_SHAPE": "1", "ALMA_DEV_NO_SAFE_MODE": "1",
        ]) { a, _ in a }
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        return app
    }

    private func save(_ name: String) {
        let env = ProcessInfo.processInfo.environment
        guard let dir = env["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation
            .write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    /// The picture in front: the page under a cover has a stage too, out of
    /// sight; the front one takes a touch at its middle.
    private func frontStage(_ app: XCUIApplication, file: StaticString = #filePath, line: UInt = #line) -> XCUIElement? {
        let stages = app.otherElements.matching(identifier: "screen.stage")
        XCTAssertTrue(stages.firstMatch.waitForExistence(timeout: 30), "no stage", file: file, line: line)
        sleep(2)
        let all = stages.allElementsBoundByIndex
        return all.last { $0.isHittable } ?? all.last
    }

    /// The pointers drawn over `stage`'s picture. The page under a cover
    /// keeps its own stage and pointer in the accessibility tree, out of
    /// sight: a pointer belongs to the stage nearest it (each starts at its
    /// stage's middle).
    private func pointers(_ app: XCUIApplication, on stage: XCUIElement) -> [XCUIElement] {
        let s = stage.frame
        let others = app.otherElements.matching(identifier: "screen.stage").allElementsBoundByIndex
            .map(\.frame).filter { $0 != s }
        func dist(_ r: CGRect, _ p: CGPoint) -> CGFloat { hypot(r.midX - p.x, r.midY - p.y) }
        return (app.images.matching(identifier: "screen.cursorShape").allElementsBoundByIndex
            + app.otherElements.matching(identifier: "screen.cursorArrow").allElementsBoundByIndex)
            .filter { el in
                guard el.exists else { return false }
                let p = CGPoint(x: el.frame.midX, y: el.frame.midY)
                return s.contains(p) && !others.contains { dist($0, p) < dist(s, p) }
            }
    }

    /// The one pointer on `stage`, sized as the Mac draws its cursor.
    @discardableResult
    private func onePointer(_ app: XCUIApplication, on stage: XCUIElement, file: StaticString = #filePath, line: UInt = #line) -> CGRect {
        XCTAssertTrue(app.images.matching(identifier: "screen.cursorShape").firstMatch.waitForExistence(timeout: 10),
                      "the pointer is not the Mac's shape", file: file, line: line)
        sleep(1)
        let s = stage.frame
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        let on = pointers(app, on: stage)
        XCTAssertEqual(on.count, 1, "pointers on the picture \(s): \(on.map(\.frame))", file: file, line: line)
        guard let shape = on.first, shape.elementType == .image else {
            XCTFail("the pointer is not the Mac's shape", file: file, line: line)
            return .zero
        }
        // The Mac's 9×18 pt I-beam in the picture's scale.
        let k = s.width / macWidth
        let f = shape.frame
        XCTAssertEqual(f.height, max(18 * k, 18), accuracy: 1, "pointer \(f) on stage \(s)", file: file, line: line)
        XCTAssertEqual(f.width, max(18 * k, 18) / 2, accuracy: 1, "pointer \(f) on stage \(s)", file: file, line: line)
        // It starts in the middle of the picture: the hotspot is there.
        XCTAssertEqual(f.midX, s.midX, accuracy: 3, "pointer \(f) on stage \(s)", file: file, line: line)
        XCTAssertEqual(f.midY, s.midY, accuracy: 3, "pointer \(f) on stage \(s)", file: file, line: line)
        return f
    }

    /// The black beside or below the picture is trackpad too: a finger
    /// sliding there moves the pointer (it was dead outside the picture).
    func testTrackpadBesideThePicture() {
        let app = launch(["ALMA_DEV_SCREEN_FULL": "1"])
        guard let stage = frontStage(app) else { return }
        let before = onePointer(app, on: stage)
        let s = stage.frame, w = app.windows.firstMatch.frame
        // The widest black margin beside the picture, at its middle.
        let right = w.maxX - s.maxX, left = s.minX - w.minX
        let at: CGPoint
        if max(right, left) >= 60 {
            at = CGPoint(x: right >= left ? s.maxX + right / 2 : s.minX - left / 2, y: s.midY)
        } else {
            at = CGPoint(x: s.midX, y: s.maxY + 30)
        }
        XCTAssertFalse(s.contains(at), "no margin beside the picture \(s) in \(w)")
        let origin = app.windows.firstMatch.coordinate(withNormalizedOffset: .zero)
        let start = origin.withOffset(CGVector(dx: at.x - w.minX, dy: at.y - w.minY))
        start.press(forDuration: 0.05, thenDragTo: start.withOffset(CGVector(dx: -60, dy: -40)))
        sleep(1)
        save("trackpad-beside")
        let after = pointers(app, on: stage).first?.frame ?? before
        XCTAssertGreaterThan(hypot(after.midX - before.midX, after.midY - before.midY), 10,
                             "the pointer stayed at \(before) after a slide at \(at) beside \(s)")
    }

    /// The Computer page held sideways on a screen that keeps something
    /// down its sides (an opened-out iPhone Duo keeps its status bar on the
    /// right — stood in for on an iPad by ALMA_DEV_SCREEN_SIDE_BAR — and a
    /// phone its camera): the picture sits in the middle of the screen,
    /// clear of them, and every margin beside it, under them too, is
    /// trackpad — a slide moves the pointer, a tap clicks. The strip under
    /// the Duo's bar was dead (yetone, 2026-11-25).
    func testTrackpadUnderTheSideBars() {
        XCUIDevice.shared.orientation = .landscapeLeft
        defer { XCUIDevice.shared.orientation = .portrait }
        let pad = UIDevice.current.userInterfaceIdiom == .pad
        let app = launch(pad ? ["ALMA_DEV_SCREEN_SIDE_BAR": "70"] : [:])
        guard let stage = frontStage(app) else { return }
        save("side-bars-page")
        XCTAssertTrue(app.images.matching(identifier: "screen.cursorShape").firstMatch.waitForExistence(timeout: 10), "no pointer")
        sleep(1)
        let s = stage.frame, w = app.windows.firstMatch.frame
        var before = pointers(app, on: stage).first?.frame ?? .zero
        XCTAssertNotEqual(before, .zero, "no pointer on the picture \(s) in \(w)")
        XCTAssertEqual(s.midX, w.midX, accuracy: 2, "the picture \(s) is not in the middle of \(w)")
        if pad {
            XCTAssertGreaterThanOrEqual(w.maxX - s.maxX, 69, "the picture \(s) runs under the bar in \(w)")
        }
        let origin = app.windows.firstMatch.coordinate(withNormalizedOffset: .zero)
        func at(_ x: CGFloat, _ y: CGFloat) -> XCUICoordinate { origin.withOffset(CGVector(dx: x - w.minX, dy: y - w.minY)) }
        let clicks = app.staticTexts["screen.debugClicks"]
        XCTAssertTrue(clicks.waitForExistence(timeout: 5), "no click count")
        var clicked = 0
        // Each side's strip by the screen's edge (under the bar, the
        // camera), then the picture itself, as before.
        for (name, x) in [("right-edge", w.maxX - 30), ("left-edge", w.minX + 30), ("picture", s.midX - s.width / 4)] {
            XCTAssertEqual(s.contains(CGPoint(x: x, y: s.midY)), name == "picture", "\(name) at \(x) vs the picture \(s)")
            let start = at(x, s.midY)
            start.press(forDuration: 0.05, thenDragTo: start.withOffset(CGVector(dx: name == "left-edge" ? 60 : -60, dy: -40)))
            sleep(1)
            save("side-bars-slide-\(name)")
            let after = pointers(app, on: stage).first?.frame ?? before
            XCTAssertGreaterThan(hypot(after.midX - before.midX, after.midY - before.midY), 10,
                                 "\(name): the pointer stayed at \(before) after a slide at x \(x) (picture \(s), window \(w))")
            before = after
            at(x, s.midY).tap()
            clicked += 1
            sleep(1)
            XCTAssertEqual(clicks.label, "clicks \(clicked)", "\(name): a tap at x \(x) did not click")
            let still = pointers(app, on: stage).first?.frame ?? .zero
            XCTAssertEqual(still.midX, before.midX, accuracy: 1, "\(name): a trackpad tap moved the pointer")
        }
    }

    func testMouseModeShowsOnePointer() {
        let app = launch(["ALMA_DEV_SCREEN_FULL": "1"])
        guard let stage = frontStage(app) else { return }
        save("one-cursor-mouse")
        onePointer(app, on: stage)
    }

    /// Zoomed in, the pointer grows with the picture (the Computer page).
    func testPointerGrowsWithZoom() {
        let app = launch([:])
        guard let stage = frontStage(app) else { return }
        let before = onePointer(app, on: stage)
        stage.pinch(withScale: 2.5, velocity: 2)
        XCTAssertTrue(app.buttons.matching(identifier: "screen.zoomReset").firstMatch.waitForExistence(timeout: 3), "the pinch did not zoom")
        sleep(1)
        let on = pointers(app, on: stage)
        XCTAssertEqual(on.count, 1, "pointers on the zoomed picture: \(on.map(\.frame))")
        let after = on.first?.frame ?? .zero
        XCTAssertGreaterThan(after.height, before.height * 1.5, "the pointer did not grow with the zoom (\(before) → \(after))")
        save("one-cursor-mouse-zoomed")
    }

    func testLaptopLayoutShowsOnePointer() throws {
        let app = launch(["ALMA_DEV_SCREEN_FULL": "1", "ALMA_DEV_SCREEN_LAPTOP": "1"])
        XCTAssertTrue(app.buttons["laptop.key.1"].waitForExistence(timeout: 30), "no laptop keyboard")
        sleep(2)
        // The page under the cover has a stage too: the laptop's is the top one.
        let stages = app.otherElements.matching(identifier: "screen.stage").allElementsBoundByIndex
        let stage = try XCTUnwrap(stages.min { $0.frame.minY < $1.frame.minY }, "no stage")
        save("one-cursor-laptop")
        onePointer(app, on: stage)
    }
}
