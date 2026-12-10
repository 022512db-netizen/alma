import XCTest

/// An agent's terminal screen a little taller than the phone: a short
/// scroll up reaches its top, which reads the lines above it from the Mac.
/// They arrive while the finger is still on the glass (or the scroll still
/// settling), and the reader must stay on the lines they scrolled to — not
/// be thrown to the top of the history (X: @Orz_C).
/// Screenshots go to DESIGN_SHOTS_DIR (TEST_RUNNER_DESIGN_SHOTS_DIR).
final class TerminalHistoryScrollUITests: XCTestCase {
    override func setUp() { continueAfterFailure = ProcessInfo.processInfo.environment["TERMSCROLL_BEFORE"] == "1" }

    private var env: [String: String] { ProcessInfo.processInfo.environment }

    private func shot(_ name: String) {
        guard let dir = env["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        let suffix = env["DESIGN_SHOTS_SUFFIX"] ?? ""
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(suffix).png"))
    }

    /// 60 rows: a page and a bit at the standard size.
    static var screen: String {
        (0..<60).map { String(format: "scr %02d ", $0) + String(repeating: "·", count: $0 % 20) }.joined(separator: "\n")
    }

    private func open(tick: Bool) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1",
            "ALMA_DEV_HERDR_OPEN": "p1", "ALMA_DEV_HERDR_MODE": "screen",
            "ALMA_DEV_HERDR_SCREEN": Self.screen, "ALMA_DEV_SCREEN_TEXT": "reset",
            "ALMA_DEV_HERDR_HISTORY": "1500", "ALMA_DEV_HERDR_READ_MS": "700",
            "ALMA_DEV_HERDR_TICK": tick ? "1" : "0",
        ]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        XCTAssertTrue(line(app, "scr 59").waitForExistence(timeout: 30), "the screen shows the pane")
        sleep(2)
        // The screen opened to type brings the keyboard up: put it away,
        // as a tap on the screen does.
        if app.keyboards.firstMatch.exists {
            app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3)).tap()
            sleep(2)
        }
        return app
    }

    private func line(_ app: XCUIApplication, _ prefix: String) -> XCUIElement {
        app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", prefix)).firstMatch
    }

    private func screenView(_ app: XCUIApplication) -> XCUIElement {
        app.descendants(matching: .any)["agentScreen"].firstMatch
    }

    /// The first `scr`/`hist` line on screen, from one snapshot (asking
    /// each of hundreds of lines in turn takes minutes).
    private func topLine(_ app: XCUIApplication) -> String {
        let s = screenView(app).frame
        // UI tests run on the main thread; the snapshot stays on it.
        return MainActor.assumeIsolated {
            guard let root = try? app.snapshot() else { return "none" }
            var best: (y: CGFloat, label: String)?
            func walk(_ e: any XCUIElementSnapshot) {
                let l = e.label
                if e.elementType == .staticText, l.hasPrefix("scr ") || l.hasPrefix("hist "),
                   e.frame.midY > s.minY, e.frame.midY < s.maxY, best == nil || e.frame.minY < best!.y {
                    best = (e.frame.minY, String(l.prefix(9)))
                }
                for c in e.children { walk(c) }
            }
            walk(root)
            return best?.label ?? "none"
        }
    }

    private func check(_ app: XCUIApplication, _ name: String) {
        // The read takes 700 ms; give it time, the scroll time to settle.
        for i in 0..<6 {
            sleep(1)
            print("TERMSCROLL \(name) t+\(i + 1)s top=\(topLine(app))")
        }
        shot(name)
        let top = topLine(app)
        // The screen's own lines, or the last few read above them under the
        // top bar's glass (half a dozen lines): not the top of a read (hist
        // 1060 for 500 lines, hist 0000 for all of them), nor a bar's
        // height lower than the reader left the screen (hist 148x).
        XCTAssertTrue(top.hasPrefix("scr ") || top.hasPrefix("hist 149"), "\(name): the reader was thrown up into the history (top line \(top)), off the lines they scrolled to")
    }

    /// The finger stays down at the top while the lines above arrive.
    func testHistoryArrivingUnderAHeldFingerKeepsThePlace() throws {
        let app = open(tick: false)
        shot("1-bottom")
        let s = screenView(app)
        s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.25))
            .press(forDuration: 0.05, thenDragTo: s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.75)),
                   withVelocity: .slow, thenHoldForDuration: 2.5)
        check(app, "2-held")
    }

    /// A flick up: the scroll bounces at the top as the lines arrive.
    func testHistoryArrivingInAFlickKeepsThePlace() throws {
        let app = open(tick: false)
        let s = screenView(app)
        s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3))
            .press(forDuration: 0.02, thenDragTo: s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.6)),
                   withVelocity: .fast, thenHoldForDuration: 0)
        check(app, "3-flick")
    }

    /// The same with the agent at work: its screen changes every read.
    func testHistoryWhileTheAgentWorksKeepsThePlace() throws {
        let app = open(tick: true)
        let s = screenView(app)
        s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3))
            .press(forDuration: 0.02, thenDragTo: s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.6)),
                   withVelocity: .fast, thenHoldForDuration: 0)
        check(app, "4-working")
        // Scrolled up a little more, as a reader does, then left alone.
        s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.4))
            .press(forDuration: 0.05, thenDragTo: s.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.55)),
                   withVelocity: .slow, thenHoldForDuration: 0)
        for i in 0..<5 {
            sleep(1)
            print("TERMSCROLL 5-more t+\(i + 1)s top=\(topLine(app))")
        }
        shot("5-working-more")
        let top = topLine(app)
        XCTAssertFalse(top.hasPrefix("hist 00") || top.hasPrefix("hist 10"), "thrown to the top of the history after a second scroll (top line \(top))")
    }
}
