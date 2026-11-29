import XCTest

/// Settings and the pages it pushes (Terminal Font, Color Scheme, Voice
/// Input, Connection log) keep one grid (Settings/SettingsGrid.swift):
/// every row card on every page starts on one line and ends on one line.
/// Section headers and footers come through as cells too (40pt, 28pt), so
/// heights are only recorded in grid.json, not asserted. With
/// DESIGN_SHOTS_DIR it saves a shot of each screen and grid.json with the
/// cards' edges; SG_MODE=dark draws them dark.
final class SettingsGridUITests: XCTestCase {
    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }
    private var mode: String { ProcessInfo.processInfo.environment["SG_MODE"] ?? "light" }
    private var report: [[String: Any]] = []
    private var left: CGFloat?
    private var right: CGFloat?

    private func save(_ name: String) {
        guard let dir else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("sg-\(mode)-\(name).png"))
    }

    /// The rows on screen: each must span the same card edges as every
    /// other row on every page.
    private func measure(_ app: XCUIApplication, _ name: String) {
        sleep(1)
        save(name)
        let screen = app.windows.firstMatch.frame
        var rows: [[String: CGFloat]] = []
        for cell in app.cells.allElementsBoundByIndex {
            let f = cell.frame
            // Rows under the bars or past the bottom are only partly drawn.
            guard f.width > 0, f.height > 0, f.minY >= screen.minY + 100, f.maxY <= screen.maxY - 40 else { continue }
            rows.append(["x": f.minX, "right": f.maxX, "y": f.minY, "h": f.height])
            if left == nil { left = f.minX; right = f.maxX }
            XCTAssertEqual(f.minX, left!, accuracy: 0.5, "\(name): a row starts at x=\(f.minX), not \(left!) as on the first page")
            XCTAssertEqual(f.maxX, right!, accuracy: 0.5, "\(name): a row ends at x=\(f.maxX), not \(right!) as on the first page")
        }
        report.append(["screen": name, "rows": rows])
    }

    private func open(_ app: XCUIApplication, _ prefix: String) {
        let row = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", prefix)).firstMatch
        for _ in 0..<8 where !(row.exists && row.isHittable) { app.swipeUp() }
        XCTAssertTrue(row.exists, "no \(prefix) row")
        row.tap()
        XCTAssertTrue(app.navigationBars.buttons.firstMatch.waitForExistence(timeout: 5))
    }

    private func back(_ app: XCUIApplication) {
        app.navigationBars.buttons.element(boundBy: 0).tap()
        sleep(1)
    }

    func testSettingsShareOneGrid() throws {
        continueAfterFailure = true
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN": "settings", "ALMA_DEV_NO_SAFE_MODE": "1",
            "ALMA_DEV_PAIR": "alma://connect?u=http://127.0.0.1:9",
        ]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-appearance", mode]
        app.launch()
        XCTAssertTrue(app.navigationBars.firstMatch.waitForExistence(timeout: 20))
        sleep(2)
        // The root page, a screen at a time.
        var last = ""
        for i in 0..<8 {
            measure(app, "root-\(i)")
            let now = app.cells.allElementsBoundByIndex.map { $0.label }.joined(separator: "|")
            if now == last { break }
            last = now
            app.swipeUp()
        }
        app.swipeDown(); app.swipeDown(); app.swipeDown(); app.swipeDown()
        open(app, "Font")
        measure(app, "font")
        back(app)
        open(app, "Color scheme")
        measure(app, "scheme-0")
        app.swipeUp()
        measure(app, "scheme-1")
        back(app)
        open(app, "Engine")
        measure(app, "voice")
        back(app)
        // The log is a plain list, edge to edge: shot only.
        open(app, "Connection log")
        sleep(1)
        save("log")
        if let dir {
            let js = try JSONSerialization.data(withJSONObject: ["left": left ?? -1, "right": right ?? -1, "screens": report], options: [.prettyPrinted, .sortedKeys])
            try js.write(to: URL(fileURLWithPath: dir).appendingPathComponent("sg-\(mode)-grid.json"))
        }
        XCTAssertNotNil(left, "no rows measured")
    }
}
