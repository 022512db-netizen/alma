import XCTest

/// The ↓ that brings an agent's chat back to its end, read back up the chat
/// with Ship over the composer: it sits on Ship's line, at its end, not in
/// the air above the band (iPad, 2026-12-05). Written to DESIGN_SHOTS_DIR.
final class HerdrEndArrowShotsUITests: XCTestCase {
    func testEndArrowSitsOnTheChipsLine() throws {
        let env = ProcessInfo.processInfo.environment
        let dir = try XCTUnwrap(env["DESIGN_SHOTS_DIR"])
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p3", "ALMA_DEV_HERDR_RAIL": "1"]
        app.launch()
        let ship = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Ship'")).firstMatch
        XCTAssertTrue(ship.waitForExistence(timeout: 30))
        sleep(2)
        let save = { (name: String) in
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(env["DESIGN_SHOTS_SUFFIX"] ?? "").png"))
        }
        save("arrow-0-end")
        app.windows.firstMatch.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3))
            .press(forDuration: 0.05, thenDragTo: app.windows.firstMatch.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.75)))
        sleep(2)
        save("arrow-1-read-back")
        let arrow = app.buttons["agent-end-arrow"].firstMatch
        XCTAssertTrue(arrow.waitForExistence(timeout: 5))
        // On Ship's line: their middles within a few points.
        XCTAssertLessThan(abs(arrow.frame.midY - ship.frame.midY), 4, "arrow \(arrow.frame) ship \(ship.frame)")
        arrow.tap()
        sleep(2)
        save("arrow-2-back-at-end")
        XCTAssertFalse(arrow.exists)
    }

    /// At the end, the ↓ goes, whatever the page believed before its scroll
    /// view was made (the geometry hook reports changes only), and on a page
    /// that fits the screen: the end was measured against the frame less
    /// its insets, so a page resting at its end read as above it and kept
    /// the ↓ on (2026-12-18).
    func testEndArrowGoesAtTheEndWithAStaleStart() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p3", "ALMA_DEV_HERDR_STALE_END": "1"]
        app.launch()
        let ship = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Ship'")).firstMatch
        XCTAssertTrue(ship.waitForExistence(timeout: 30))
        sleep(3)
        let arrow = app.buttons["agent-end-arrow"].firstMatch
        XCTAssertFalse(arrow.exists, "↓ still on at the end")
        // Pulled back (this page may fit the screen, so it only bounces),
        // then flung back down to the end: no ↓ there.
        let win = app.windows.firstMatch
        win.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3))
            .press(forDuration: 0.05, thenDragTo: win.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.75)))
        sleep(1)
        let shot = { (name: String) in
            guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("stale-\(name).png"))
        }
        shot("1-read-back")
        // Flung, the finger lifts well short of the end; the page coasts there.
        for _ in 0..<4 { win.swipeUp(velocity: .fast) }
        sleep(3)
        shot("2-flung-to-end")
        XCTAssertFalse(arrow.exists, "↓ still on after a fling to the end")
    }
}
