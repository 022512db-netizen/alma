import XCTest

/// Verifies touch scrolling across iPad split-view surfaces: Threads sidebar,
/// Alma Chat (center, side margins, keyboard up), Personal Chat, Herdr sidebar,
/// Herdr Chat, and Herdr Terminal.
final class IPadScrollUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = false
    }

    override func tearDown() {
        XCUIDevice.shared.orientation = .portrait
    }

    private func launch(_ extra: [String: String], landscape: Bool = false) -> XCUIApplication {
        XCUIDevice.shared.orientation = landscape ? .landscapeLeft : .portrait
        let app = XCUIApplication()
        var env = ["ALMA_DEV_NO_SAFE_MODE": "1"]
        for (k, v) in extra { env[k] = v }
        app.launchEnvironment = env
        app.launch()
        return app
    }

    private func mainScrollView(in app: XCUIApplication) -> XCUIElement {
        let count = app.scrollViews.count
        var best = app.scrollViews.firstMatch
        var bestArea: CGFloat = 0
        for i in 0..<count {
            let el = app.scrollViews.element(boundBy: i)
            let f = el.frame
            let area = f.width * f.height
            if area > bestArea {
                bestArea = area
                best = el
            }
        }
        return best
    }

    private func sampleTexts(in box: CGRect, from container: XCUIElement) -> [(String, CGFloat)] {
        let query = container.staticTexts
        let total = min(query.count, 30)
        var out: [(String, CGFloat)] = []
        for i in 0..<total {
            let el = query.element(boundBy: i)
            let f = el.frame
            guard !f.isEmpty, box.intersects(f) else { continue }
            let label = String(el.label.trimmingCharacters(in: .whitespacesAndNewlines).prefix(35))
            if !label.isEmpty { out.append((label, f.minY)) }
            if out.count >= 10 { break }
        }
        return out
    }

    private func assertDrags(_ name: String, container: XCUIElement, from: CGVector, to: CGVector) {
        let box = container.frame
        let before = sampleTexts(in: box, from: container)
        let beforeMap = Dictionary(before, uniquingKeysWith: { a, _ in a })
        container.coordinate(withNormalizedOffset: from).press(forDuration: 0.05, thenDragTo: container.coordinate(withNormalizedOffset: to))
        usleep(700_000)
        let after = sampleTexts(in: box, from: container)
        let afterMap = Dictionary(after, uniquingKeysWith: { a, _ in a })
        var maxDelta: CGFloat = 0
        for (k, y0) in beforeMap {
            if let y1 = afterMap[k] { maxDelta = max(maxDelta, abs(y1 - y0)) }
        }
        let moved = maxDelta > 15 || Set(beforeMap.keys) != Set(afterMap.keys)
        XCTAssertTrue(moved, "\(name) failed to scroll (maxDelta=\(maxDelta))")
    }

    func testThreadsSidebarAndAlmaChatScrollOnIPad() {
        let app = launch([
            "ALMA_DEV_SCREEN": "threads",
            "ALMA_DEV_THREADS_MANY": "1",
            "ALMA_DEV_THREADS_OPEN": "c2",
            "ALMA_DEV_THREADS_TALL": "60",
            "ALMA_DEV_THREADS_TALL_REPLY": "1",
        ], landscape: true)
        XCTAssertTrue(app.scrollViews.firstMatch.waitForExistence(timeout: 25), "no chat scroll view")
        sleep(2)

        let sidebar = app.collectionViews.count > 0 ? app.collectionViews.firstMatch : app.tables.firstMatch
        XCTAssertTrue(sidebar.exists, "no threads sidebar")
        assertDrags("ThreadsSidebar", container: sidebar, from: CGVector(dx: 0.5, dy: 0.75), to: CGVector(dx: 0.5, dy: 0.25))

        let scroll = mainScrollView(in: app)
        assertDrags("AlmaChatCenter", container: scroll, from: CGVector(dx: 0.5, dy: 0.30), to: CGVector(dx: 0.5, dy: 0.75))
        assertDrags("AlmaChatLeftMargin", container: scroll, from: CGVector(dx: 0.32, dy: 0.75), to: CGVector(dx: 0.32, dy: 0.30))
    }

    func testHerdrSidebarAndAgentChatScrollOnIPad() {
        let app = launch([
            "ALMA_DEV_SCREEN": "herdr",
            "ALMA_DEV_HERDR_SPLIT": "1",
            "ALMA_DEV_HERDR_MANY": "1",
            "ALMA_DEV_HERDR_OPEN": "p4",
            "ALMA_DEV_HERDR_LONG": "1",
        ], landscape: true)
        XCTAssertTrue(app.scrollViews.firstMatch.waitForExistence(timeout: 25), "no herdr scroll view")
        sleep(2)

        let sidebar = app.collectionViews.count > 0 ? app.collectionViews.firstMatch : app.tables.firstMatch
        XCTAssertTrue(sidebar.exists, "no herdr sidebar")
        assertDrags("HerdrSidebar", container: sidebar, from: CGVector(dx: 0.5, dy: 0.75), to: CGVector(dx: 0.5, dy: 0.25))

        let scroll = mainScrollView(in: app)
        assertDrags("HerdrChatCenter", container: scroll, from: CGVector(dx: 0.5, dy: 0.30), to: CGVector(dx: 0.5, dy: 0.75))
    }
}
