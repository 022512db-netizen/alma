import XCTest

/// With the keyboard up beside a sidebar, the sidebar's search field and
/// the composer next to it end on one line (BottomLine: 8pt above the
/// keyboard), a herdr chat's and a chat's. ALIGN_LANDSCAPE=1 turns the
/// device sideways; ALMA_DEV_APPEARANCE (light/dark) passes through.
/// PNGs and frames as JSON go to DESIGN_SHOTS_DIR.
final class KeyboardLineUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }
    override func tearDown() { XCUIDevice.shared.orientation = .portrait }

    private var env: [String: String] { ProcessInfo.processInfo.environment }
    private var dir: String? { env["DESIGN_SHOTS_DIR"] }
    private var suffix: String { env["DESIGN_SHOTS_SUFFIX"] ?? "" }
    private func file(_ name: String) -> URL { URL(fileURLWithPath: dir!).appendingPathComponent(name) }
    private var report: [String: Any] = [:]

    private func shot(_ name: String) {
        guard dir != nil else { return }
        try? FileManager.default.createDirectory(atPath: dir!, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: file("\(name)\(suffix).png"))
    }

    private func note(_ name: String, _ key: String, _ value: Any) {
        report[key] = value
        guard dir != nil else { return }
        try? FileManager.default.createDirectory(atPath: dir!, withIntermediateDirectories: true)
        let data = try? JSONSerialization.data(withJSONObject: report, options: [.prettyPrinted, .sortedKeys])
        try? data?.write(to: file("\(name)\(suffix).json"))
    }

    private func rect(_ r: CGRect) -> [String: Double] {
        ["x": r.minX, "y": r.minY, "w": r.width, "h": r.height, "maxY": r.maxY]
    }

    private func launch(_ extra: [String: String]) -> XCUIApplication {
        if env["ALIGN_LANDSCAPE"] == "1" { XCUIDevice.shared.orientation = .landscapeLeft }
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
        var e = ["ALMA_DEV_NO_SAFE_MODE": "1"].merging(extra) { $1 }
        for (k, v) in env where k.hasPrefix("ALMA_DEV_KB_") { e[k] = v }
        if let look = env["ALMA_DEV_APPEARANCE"] { e["ALMA_DEV_APPEARANCE"] = look }
        app.launchEnvironment = e
        app.launch()
        return app
    }

    /// The sidebar's search capsule: 44pt, centred on its text field.
    private func searchField(_ app: XCUIApplication) -> XCUIElement {
        app.textFields.matching(NSPredicate(format: "placeholderValue IN {'Search', '搜索'}")).firstMatch
    }

    /// Focuses the composer, then compares the two lower edges.
    private func check(_ name: String, app: XCUIApplication, focus: XCUIElement, composerBottom: () -> CGFloat) {
        XCTAssertTrue(focus.waitForExistence(timeout: 30), "\(name): no composer")
        sleep(3)
        let search = searchField(app)
        shot("\(name)-launch")
        try? app.debugDescription.write(to: file("\(name)-tree0\(suffix).txt"), atomically: true, encoding: .utf8)
        guard search.exists else { return XCTFail("\(name): no sidebar search (no sidebar at this size?)") }
        note(name, "window", rect(app.windows.firstMatch.frame))
        note(name, "restSearchBottom", search.frame.midY + 22)
        note(name, "restComposerBottom", composerBottom())
        shot("\(name)-rest")
        let rest = composerBottom()
        focus.tap()
        // A third-party keyboard runs in its own process, out of the app's
        // tree: then the composer rising says the keyboard is up.
        let up = Date().addingTimeInterval(8)
        while !app.keyboards.firstMatch.exists && composerBottom() > rest - 100 && Date() < up { usleep(200_000) }
        XCTAssertTrue(app.keyboards.firstMatch.exists || composerBottom() <= rest - 100, "\(name): no keyboard")
        sleep(2)
        let kb = app.keyboards.firstMatch.exists ? app.keyboards.firstMatch.frame : .zero
        let s = search.frame.midY + 22
        let c = composerBottom()
        note(name, "keyboard", rect(kb))
        note(name, "searchBottom", s)
        note(name, "composerBottom", c)
        try? app.debugDescription.write(to: file("\(name)-tree\(suffix).txt"), atomically: true, encoding: .utf8)
        shot("\(name)-keyboard")
        XCTAssertLessThan(abs(s - c), 1, "\(name): with the keyboard up the search ends at \(s), the composer at \(c)")

        // The keyboard from the search field: still one line.
        search.tap()
        sleep(2)
        let s2 = search.frame.midY + 22
        let c2 = composerBottom()
        note(name, "searchFocusedSearchBottom", s2)
        note(name, "searchFocusedComposerBottom", c2)
        shot("\(name)-search-keyboard")
        XCTAssertLessThan(abs(s2 - c2), 1, "\(name): search focused, the search ends at \(s2), the composer at \(c2)")
        app.terminate()
    }

    func testHerdrKeyboardLine() {
        let app = launch(["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_HERDR_SPLIT": "1", "ALMA_DEV_HERDR_OPEN": "p4", "ALMA_DEV_HERDR_LONG": "1"])
        let attach = app.buttons.matching(NSPredicate(format: "label IN {'Attach', '附件'}")).firstMatch
        // The field's capsule and + end on one line, the composer's lowest.
        check("herdr", app: app, focus: app.textViews.firstMatch) { attach.frame.maxY }
    }

    /// The sidebar hidden and shown again while the keyboard is up.
    func testHerdrSidebarRebuiltOverKeyboard() {
        let app = launch(["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_HERDR_SPLIT": "1", "ALMA_DEV_HERDR_OPEN": "p4", "ALMA_DEV_HERDR_LONG": "1"])
        let attach = app.buttons.matching(NSPredicate(format: "label IN {'Attach', '附件'}")).firstMatch
        let focus = app.textViews.firstMatch
        XCTAssertTrue(focus.waitForExistence(timeout: 30), "no composer")
        sleep(3)
        let rest = attach.frame.maxY
        focus.tap()
        let up = Date().addingTimeInterval(8)
        while attach.frame.maxY > rest - 100 && Date() < up { usleep(200_000) }
        XCTAssertLessThan(attach.frame.maxY, rest - 100, "no keyboard")
        sleep(1)
        func measure(_ step: String) {
            let search = searchField(app)
            guard search.waitForExistence(timeout: 5) else { shot("rebuilt-\(step)"); return XCTFail("\(step): no sidebar search") }
            sleep(2)
            let s = search.frame.midY + 22, c = attach.frame.maxY
            note("rebuilt", "\(step)SearchBottom", s)
            note("rebuilt", "\(step)ComposerBottom", c)
            shot("rebuilt-\(step)")
            XCTAssertLessThan(abs(s - c), 1, "\(step): the search ends at \(s), the composer at \(c)")
        }
        measure("before")
        let hide = app.buttons.matching(NSPredicate(format: "label IN {'隐藏边栏', 'Hide Sidebar'}")).firstMatch
        if hide.exists {
            hide.tap()
            sleep(2)
            let show = app.buttons.matching(NSPredicate(format: "label IN {'显示边栏', 'Show Sidebar'}")).firstMatch
            if show.waitForExistence(timeout: 5) { show.tap() } else { XCTFail("no Show Sidebar") }
            sleep(2)
            measure("reshown")
        }
        app.terminate()
    }

    func testChatKeyboardLine() {
        let app = launch(["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_THREADS_OPEN": "c2"])
        let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
        let attach = app.buttons.matching(NSPredicate(format: "label IN {'Attach', '附件', '添加附件'}")).firstMatch
        // The composer's glass ends 8pt under its tallest control.
        check("chat", app: app, focus: field) { max(field.frame.maxY, attach.exists ? attach.frame.maxY : 0) + 8 }
    }
}

