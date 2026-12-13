import XCTest

/// An agent printing four lines a second (ALMA_DEV_HERDR_TICK=scroll), its
/// screen pushed as a Mac's is and resized while the phone's keyboard is up.
/// A reader scrolled up stays on the lines they read; the screen keeps
/// moving after the keyboard goes down (X: @Orz_C).
/// Screenshots go to DESIGN_SHOTS_DIR (TEST_RUNNER_DESIGN_SHOTS_DIR).
final class TerminalFollowUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var env: [String: String] { ProcessInfo.processInfo.environment }

    private func shot(_ name: String) {
        guard let dir = env["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        let suffix = env["DESIGN_SHOTS_SUFFIX"] ?? ""
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("follow-\(name)\(suffix).png"))
    }

    private func open() -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1",
            "ALMA_DEV_HERDR_OPEN": "p1", "ALMA_DEV_HERDR_MODE": "screen",
            "ALMA_DEV_SCREEN_TEXT": "reset", "ALMA_DEV_HERDR_TICK": "scroll",
        ]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH 'out '")).firstMatch.waitForExistence(timeout: 30), "the screen shows the pane")
        sleep(2)
        if app.keyboards.firstMatch.exists {
            screenView(app).coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3)).tap()
            sleep(2)
        }
        return app
    }

    /// Where the gestures go: the window, not `agentScreen`, whose
    /// identifier reaches every line (one line's frame is 17 points tall).
    private func screenView(_ app: XCUIApplication) -> XCUIElement {
        app.windows.firstMatch
    }

    /// The first and last `out` lines on screen, from one snapshot. The
    /// window's frame, not the screen's: its identifier reaches every line,
    /// so `agentScreen` may be one of them.
    private func lines(_ app: XCUIApplication) -> (top: Int, bottom: Int) {
        let s = app.windows.firstMatch.frame
        return MainActor.assumeIsolated {
            guard let root = try? app.snapshot() else { return (-1, -1) }
            var top: (y: CGFloat, n: Int)?
            var bottom: (y: CGFloat, n: Int)?
            func walk(_ e: any XCUIElementSnapshot) {
                let l = e.label
                if e.elementType == .staticText, l.hasPrefix("out "), let n = Int(l.dropFirst(4).prefix(4)),
                   e.frame.midY > s.minY, e.frame.midY < s.maxY {
                    if top == nil || e.frame.minY < top!.y { top = (e.frame.minY, n) }
                    if bottom == nil || e.frame.minY > bottom!.y { bottom = (e.frame.minY, n) }
                }
                for c in e.children { walk(c) }
            }
            walk(root)
            return (top?.n ?? -1, bottom?.n ?? -1)
        }
    }

    /// Bug 2: scrolled up a little, the page holds still while lines come;
    /// back at the end it follows them again.
    func testAReaderScrolledUpStaysPut() throws {
        let app = open()
        let s = screenView(app)
        let start = lines(app)
        print("FOLLOW start \(start)")
        // A finger going down a little reads back up, short of the top.
        s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.4))
            .press(forDuration: 0.05, thenDragTo: s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.55)),
                   withVelocity: .slow, thenHoldForDuration: 0)
        sleep(1)
        let read = lines(app)
        print("FOLLOW read \(read)")
        shot("1-read")
        var drift = 0
        for i in 0..<4 {
            sleep(1)
            let now = lines(app)
            print("FOLLOW reading t+\(i + 1)s \(now)")
            drift = max(drift, abs(now.top - read.top))
        }
        shot("2-read-later")
        XCTAssertEqual(drift, 0, "the page moved under the reader as lines came (top line went from \(read.top))")
        // Back down to the end: live again.
        s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.8))
            .press(forDuration: 0.02, thenDragTo: s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.1)),
                   withVelocity: .fast, thenHoldForDuration: 0)
        sleep(2)
        let a = lines(app)
        sleep(2)
        let b = lines(app)
        print("FOLLOW back \(a) -> \(b)")
        shot("3-back")
        XCTAssertGreaterThan(b.bottom, a.bottom, "back at the end, the page follows the new lines")
    }

    /// Bug 1: after a scroll, the keyboard up (the pane asked for fewer
    /// rows) and down again (its rows given back), the screen still moves.
    func testTheScreenKeepsMovingAfterTheKeyboardGoesDown() throws {
        let app = open()
        let s = screenView(app)
        // A read up and back down, as a reader does before typing.
        s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.4))
            .press(forDuration: 0.05, thenDragTo: s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)),
                   withVelocity: .slow, thenHoldForDuration: 0)
        sleep(1)
        s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.8))
            .press(forDuration: 0.02, thenDragTo: s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.1)),
                   withVelocity: .fast, thenHoldForDuration: 0)
        sleep(2)
        for round in 0..<3 {
            s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3)).tap()
            XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5), "round \(round): the keyboard came up")
            sleep(2)
            shot("kb-up-\(round)")
            s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3)).tap()
            sleep(3)
            let a = lines(app)
            sleep(2)
            let b = lines(app)
            print("FOLLOW round \(round) keyboard down \(a) -> \(b)")
            shot("kb-down-\(round)")
            XCTAssertGreaterThan(b.bottom, a.bottom, "round \(round): the screen stood still after the keyboard went down")
        }
    }
}
