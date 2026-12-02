import XCTest

/// A Duo half folded like a laptop, its lid tilted back and forth: the
/// laptop layout holds still, as a laptop's does when its lid moves. It
/// followed the angle, drawing the picture back toward the flat page and
/// the keys dark each time the lid went past where it landed, and back
/// again when the hand let go (screen recording, 2026-12-03 02:40).
@MainActor
final class ScreenLidStaysUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func save(_ name: String) {
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation
            .write(to: URL(fileURLWithPath: dir).appendingPathComponent("lid-\(name).png"))
    }

    func testTiltingTheLidKeepsTheLayout() {
        XCUIDevice.shared.orientation = .portrait
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN_PAGED": "1",
                                 "ALMA_DEV_SCREEN_MOUSE": "cursor", "ALMA_DEV_SCREEN_FOLD_CYCLE": "lid"]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US",
                                "-screen.mouseHintSeen", "YES", "-screen.touchHintSeen", "YES"]
        app.launch()
        // Folded 4s after the tab watches the hinge; landed a moment later.
        // The deck is there (to accessibility) only while laid out as the
        // laptop; the page has a `screen.room` of its own flat too.
        let deck = app.buttons["laptop.modeSwitch"].firstMatch
        XCTAssertTrue(deck.waitForExistence(timeout: 30), "the fold never laid the page out as the laptop")
        sleep(2)
        let bar = app.otherElements["screen.topBar"].firstMatch
        XCTAssertTrue(bar.exists, "no bar on the lid")
        let deckAt = deck.frame, barAt = bar.frame
        save("landed")
        // The lid tilts 112°–152° for 10s from 3s after the fold.
        var worst = 0.0
        for i in 0..<56 {
            usleep(250_000)
            let t = Double(i + 1) * 0.25
            if !deck.exists || !bar.exists { save("left-\(t)") }
            XCTAssertTrue(deck.exists, "the laptop's keys went after \(t)s of tilting")
            XCTAssertTrue(bar.exists, "the lid's bar went after \(t)s of tilting")
            let d = deck.frame, b = bar.frame
            let moved = max(abs(d.minY - deckAt.minY), abs(b.minY - barAt.minY), abs(b.height - barAt.height))
            worst = max(worst, moved)
            XCTAssertLessThanOrEqual(moved, 1, "the layout moved \(moved)pt after \(t)s (keys \(deckAt) → \(d), bar \(barAt) → \(b))")
        }
        save("held")
        print("lid: worst move \(worst)pt")
        app.terminate()
    }
}
