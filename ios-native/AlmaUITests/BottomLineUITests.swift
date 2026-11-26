import XCTest

/// The sidebar's search field and the chat's composer end on one line
/// beside a sidebar (BottomLine), and the composer's lowest points still
/// take a tap. ALMA_DEV_SCREEN=threads with a chat open
/// (ALMA_DEV_THREADS_OPEN). PNGs, and each shot's frames as JSON, go to
/// DESIGN_SHOTS_DIR; skipped without it. ALIGN_LANDSCAPE=1 turns the
/// device sideways first. For the hold-to-talk card, the test writes
/// `hold.req` into the folder while it holds: the host takes that shot
/// (`simctl io screenshot`), since a press blocks the test.
final class BottomLineUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }
    override func tearDown() { XCUIDevice.shared.orientation = .portrait }

    private var env: [String: String] { ProcessInfo.processInfo.environment }
    private var dir: String? { env["DESIGN_SHOTS_DIR"] }
    private var suffix: String { env["DESIGN_SHOTS_SUFFIX"] ?? "" }

    private func file(_ name: String) -> URL { URL(fileURLWithPath: dir!).appendingPathComponent(name) }

    private func shot(_ name: String) {
        try? FileManager.default.createDirectory(atPath: dir!, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: file("\(name)\(suffix).png"))
    }

    private var report: [String: Any] = [:]
    private var reportName = "report"

    private func note(_ key: String, _ value: Any) {
        report[key] = value
        let data = try? JSONSerialization.data(withJSONObject: report, options: [.prettyPrinted, .sortedKeys])
        try? data?.write(to: file("\(reportName)\(suffix).json"))
    }

    private func rect(_ r: CGRect) -> [String: Double] {
        ["x": r.minX, "y": r.minY, "w": r.width, "h": r.height, "maxY": r.maxY]
    }

    private func launch(open: Bool) -> XCUIApplication {
        if env["ALIGN_LANDSCAPE"] == "1" { XCUIDevice.shared.orientation = .landscapeLeft }
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
        var e = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1"]
        if open { e["ALMA_DEV_THREADS_OPEN"] = "c2" }
        app.launchEnvironment = e
        app.launch()
        return app
    }

    /// The point `dy` points above `y` at `x`, in the window's coordinates.
    private func point(_ app: XCUIApplication, x: CGFloat, y: CGFloat) -> XCUICoordinate {
        app.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: x, dy: y))
    }

    private func dismissKeyboard(_ app: XCUIApplication) {
        if !app.keyboards.firstMatch.exists { return }
        // Swiping the transcript down lets the keyboard go (.interactively).
        let w = app.windows.firstMatch.frame
        let at = point(app, x: w.maxX - 120, y: w.minY + 90)
        at.press(forDuration: 0.05, thenDragTo: point(app, x: w.maxX - 120, y: w.maxY - 60))
        sleep(1)
        if app.keyboards.firstMatch.exists {
            app.typeText(XCUIKeyboardKey.escape.rawValue)
            sleep(1)
        }
    }

    func testBottomLine() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        let app = launch(open: true)
        let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 30), "no composer")
        sleep(3)
        let window = app.windows.firstMatch.frame
        note("window", rect(window))
        let search = app.textFields.matching(NSPredicate(format: "placeholderValue IN {'Search', '搜索'}")).firstMatch
        let attach = app.buttons.matching(NSPredicate(format: "label IN {'Attach', '附件', '添加附件'}")).firstMatch
        note("field", rect(field.frame))
        if attach.exists { note("attach", rect(attach.frame)) }
        if search.exists { note("search", rect(search.frame)) }
        try? app.debugDescription.write(to: file("tree\(suffix).txt"), atomically: true, encoding: .utf8)
        shot("1-rest")

        // The composer's glass ends 8pt under its tallest control: one
        // point above that edge, under the field's middle, is its lowest.
        let controlsBottom = max(field.frame.maxY, attach.exists ? attach.frame.maxY : 0)
        let barBottom = controlsBottom + 8
        note("composerBarBottom", barBottom)

        // The glass's lowest point under the field: the keyboard comes up.
        point(app, x: field.frame.midX, y: barBottom - 1).tap()
        let keyboardUp = app.keyboards.firstMatch.waitForExistence(timeout: 5)
        note("tapComposerBottomEdge", ["y": barBottom - 1, "keyboard": keyboardUp])
        XCTAssertTrue(keyboardUp, "the composer's lowest point took no tap")
        sleep(2)
        note("fieldKeyboard", rect(field.frame))
        if search.exists { note("searchKeyboard", rect(search.frame)) }
        if keyboardUp { note("keyboard", rect(app.keyboards.firstMatch.frame)) }
        shot("3-keyboard")
        dismissKeyboard(app)
        sleep(1)
        note("keyboardGone", !app.keyboards.firstMatch.exists)
        note("fieldAfterKeyboard", rect(field.frame))
        shot("4-after-keyboard")

        // The sidebar's search, at its lowest point too.
        if search.exists {
            let capsuleBottom = search.frame.midY + 22
            point(app, x: search.frame.midX, y: capsuleBottom - 1).tap()
            let up = app.keyboards.firstMatch.waitForExistence(timeout: 5)
            note("tapSearchBottomEdge", ["y": capsuleBottom - 1, "keyboard": up])
            sleep(2)
            note("searchFocused", rect(search.frame))
            shot("5-search-keyboard")
            dismissKeyboard(app)
            sleep(1)
        }

        // + at its lowest point: the menu opens.
        if attach.exists {
            point(app, x: attach.frame.midX, y: attach.frame.maxY - 1).tap()
            let item = app.buttons.matching(NSPredicate(format: "label IN {'Choose File', '选择文件'}")).firstMatch
            let opened = item.waitForExistence(timeout: 4)
            note("tapAttachBottomEdge", ["y": attach.frame.maxY - 1, "opened": opened])
            XCTAssertTrue(opened, "+ at its lowest point opened nothing")
            shot("2-attach-bottom-tap")
            // Dismiss the menu outside the composer, and wait for it to go.
            point(app, x: window.maxX - 80, y: window.minY + 160).tap()
            _ = item.waitForNonExistence(timeout: 4)
            sleep(1)
        }

        // Hold to talk: hold the resting field; the host takes the shot.
        let holdAt = point(app, x: field.frame.midX, y: field.frame.midY)
        try? Data().write(to: file("hold.req"))
        holdAt.press(forDuration: 5)
        sleep(2)
        shot("7-after-hold")
        app.terminate()
    }

    /// The list on its own (a phone held upright opens a chat over it).
    func testListAlone() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        reportName = "report-list"
        let app = launch(open: false)
        var search = app.textFields.matching(NSPredicate(format: "placeholderValue IN {'Search', '搜索'}")).firstMatch
        if !search.waitForExistence(timeout: 30) { search = app.searchFields.firstMatch }
        sleep(3)
        note("window", rect(app.windows.firstMatch.frame))
        if search.exists { note("search", rect(search.frame)) }
        shot("0-list")
        app.terminate()
    }
    /// Which rows of points along the composer's lower part take a tap:
    /// each one tapped under the field's middle, the keyboard checked.
    func testTapBoundary() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        reportName = "report-taps"
        let app = launch(open: true)
        let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 30), "no composer")
        sleep(3)
        let window = app.windows.firstMatch.frame
        let attach = app.buttons.matching(NSPredicate(format: "label IN {'Attach', '附件', '添加附件'}")).firstMatch
        let bottom = max(field.frame.maxY, attach.exists ? attach.frame.maxY : 0) + 8
        note("window", rect(window))
        note("composerBarBottom", bottom)
        var taps: [String: Bool] = [:]
        for d in stride(from: 12, through: 1, by: -1) {
            let y = bottom - CGFloat(d)
            point(app, x: field.frame.midX, y: y).tap()
            let up = app.keyboards.firstMatch.waitForExistence(timeout: 3)
            taps[String(format: "%05.1f", y)] = up
            note("taps", taps)
            if up { dismissKeyboard(app); sleep(1) }
        }
        app.terminate()
    }
    /// The first touch after launch, at points along the composer's lower
    /// part: each point gets a fresh launch, so nothing has focused first.
    func testFirstTap() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        reportName = "report-first"
        var taps: [String: Bool] = [:]
        for d in [1, 1, 3, 5, 8, 12] {
            let app = launch(open: true)
            let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
            XCTAssertTrue(field.waitForExistence(timeout: 30), "no composer")
            sleep(3)
            let attach = app.buttons.matching(NSPredicate(format: "label IN {'Attach', '附件', '添加附件'}")).firstMatch
            let bottom = max(field.frame.maxY, attach.exists ? attach.frame.maxY : 0) + 8
            note("window", rect(app.windows.firstMatch.frame))
            note("composerBarBottom", bottom)
            let y = bottom - CGFloat(d)
            point(app, x: field.frame.midX, y: y).tap()
            var up = app.keyboards.firstMatch.waitForExistence(timeout: 6)
            var key = String(format: "%05.1f", y)
            while taps[key] != nil { key += "'" }
            taps[key] = up
            // A second tap at the same point, if the first did nothing.
            if !up {
                point(app, x: field.frame.midX, y: y).tap()
                up = app.keyboards.firstMatch.waitForExistence(timeout: 6)
                taps[key + " again"] = up
            }
            note("taps", taps)
            app.terminate()
        }
    }

    /// The same first tap with the transcript scrolled away from its end
    /// (the scroll-to-end button showing), where the scroll view, not the
    /// band, could take the composer's lowest points.
    func testScrolledFirstTap() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        reportName = "report-scrolled"
        var taps: [String: Any] = [:]
        for (i, d) in [1, 1, 3, 5, 12].enumerated() {
            let app = launch(open: true)
            let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
            XCTAssertTrue(field.waitForExistence(timeout: 30), "no composer")
            sleep(3)
            let w = app.windows.firstMatch.frame
            let attach = app.buttons.matching(NSPredicate(format: "label IN {'Attach', '附件', '添加附件'}")).firstMatch
            let bottom = max(field.frame.maxY, attach.exists ? attach.frame.maxY : 0) + 8
            note("composerBarBottom", bottom)
            // Drag the transcript down: it scrolls back from its end.
            var toEnd = false
            for _ in 0..<4 where !toEnd {
                point(app, x: field.frame.midX, y: w.minY + 100).press(forDuration: 0.1, thenDragTo: point(app, x: field.frame.midX, y: field.frame.minY - 30), withVelocity: .slow, thenHoldForDuration: 0.3)
                sleep(2)
                toEnd = app.buttons.matching(NSPredicate(format: "label IN {'Scroll to bottom', '滚动到底部'}")).firstMatch.exists
            }
            if i == 0 { shot("8-scrolled") }
            XCTAssertTrue(toEnd, "the transcript never left its end: nothing scrolled was tested")
            let y = bottom - CGFloat(d)
            point(app, x: field.frame.midX, y: y).tap()
            let up = app.keyboards.firstMatch.waitForExistence(timeout: 6)
            taps["\(i) y=\(y)"] = ["keyboard": up, "toEndShown": toEnd]
            note("taps", taps)
            XCTAssertTrue(up, "scrolled: the composer at \(y) took no tap")
            app.terminate()
        }
    }

    /// A herdr chat's composer, sunk to BottomLine beside the agents list
    /// the same way (AgentPaneView): the first tap after launch at points
    /// along its lower part, the transcript at its end and scrolled back
    /// from it, and + at its lowest point.
    func testHerdrFirstTap() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        reportName = "report-herdr"
        let cases: [(d: CGFloat, scrolled: Bool)] = [(1, false), (1, false), (3, false), (5, false), (12, false), (1, true), (1, true), (3, true)]
        var taps: [String: Any] = [:]
        for (i, c) in cases.enumerated() {
            if env["ALIGN_LANDSCAPE"] == "1" { XCUIDevice.shared.orientation = .landscapeLeft }
            let app = XCUIApplication()
            app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
            app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1",
                                     "ALMA_DEV_HERDR_OPEN": "p4", "ALMA_DEV_HERDR_LONG": "1"]
            app.launch()
            let field = app.textViews.firstMatch
            XCTAssertTrue(field.waitForExistence(timeout: 30), "no herdr composer")
            sleep(3)
            note("textView", rect(field.frame))
            let w = app.windows.firstMatch.frame
            let attach = app.buttons.matching(NSPredicate(format: "label IN {'Attach', '附件'}")).firstMatch
            // The controls are the glass: the field's capsule and + end on
            // one line, the composer's lowest. (The text view inside the
            // capsule ends 11pt above it.)
            let bottom = attach.frame.maxY
            note("window", rect(w))
            note("composerBarBottom", bottom)
            if attach.exists { note("attach", rect(attach.frame)) }
            var toEnd = false
            if c.scrolled {
                for _ in 0..<4 where !toEnd {
                    point(app, x: field.frame.midX, y: w.minY + 100).press(forDuration: 0.1, thenDragTo: point(app, x: field.frame.midX, y: field.frame.minY - 30), withVelocity: .slow, thenHoldForDuration: 0.3)
                    sleep(2)
                    toEnd = app.descendants(matching: .any).matching(NSPredicate(format: "label IN {'Scroll to bottom', '滚动到底部'}")).firstMatch.exists
                }
                XCTAssertTrue(toEnd, "herdr: the transcript never left its end")
            }
            if i == 0 { shot("h1-rest") }
            if c.scrolled && !(taps.keys.contains { $0.contains("scrolled") }) { shot("h2-scrolled") }
            let y = bottom - c.d
            point(app, x: field.frame.midX, y: y).tap()
            let up = app.keyboards.firstMatch.waitForExistence(timeout: 6)
            taps["\(i) y=\(y)\(c.scrolled ? " scrolled" : "")"] = ["keyboard": up, "toEndShown": toEnd]
            note("taps", taps)
            XCTAssertTrue(up, "herdr: the composer at \(y)\(c.scrolled ? " (scrolled)" : "") took no tap")
            if i == 0, up { sleep(1); shot("h3-keyboard") }
            app.terminate()
        }
        // + at its lowest point: the menu opens.
        if env["ALIGN_LANDSCAPE"] == "1" { XCUIDevice.shared.orientation = .landscapeLeft }
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_HERDR_OPEN": "p4", "ALMA_DEV_HERDR_LONG": "1"]
        app.launch()
        let attach = app.buttons.matching(NSPredicate(format: "label IN {'Attach', '附件'}")).firstMatch
        XCTAssertTrue(attach.waitForExistence(timeout: 30), "no +")
        sleep(3)
        point(app, x: attach.frame.midX, y: attach.frame.maxY - 1).tap()
        let item = app.buttons.matching(NSPredicate(format: "label IN {'Photos & Videos', '照片和视频'}")).firstMatch
        let opened = item.waitForExistence(timeout: 4)
        note("tapAttachBottomEdge", ["y": attach.frame.maxY - 1, "opened": opened])
        XCTAssertTrue(opened, "herdr: + at its lowest point opened nothing")
        shot("h4-attach")
        app.terminate()
    }
}
