import XCTest

/// An agent's chat with a finished turn's footer (Worked for, time, Copy,
/// +N −M) and the changes sheet it opens, a file's diff unfolded,
/// against the stand-in Mac, written to DESIGN_SHOTS_DIR.
final class HerdrFooterShotsUITests: XCTestCase {
    func testFooter() throws {
        let env = ProcessInfo.processInfo.environment
        let dir = try XCTUnwrap(env["DESIGN_SHOTS_DIR"])
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p1"]
        app.launch()
        XCTAssertTrue(app.staticTexts["Raise the deployment target to iOS 17."].firstMatch.waitForExistence(timeout: 30))
        sleep(3)
        let save = { (name: String) in
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(env["DESIGN_SHOTS_SUFFIX"] ?? "").png"))
        }
        save("footer-1")
        let copy = app.buttons.matching(NSPredicate(format: "label IN {'Copy', '复制'}")).firstMatch
        XCTAssertTrue(copy.exists)
        copy.tap()
        usleep(400_000)
        save("footer-2-copied")
        let changes = app.buttons.matching(NSPredicate(format: "label IN {'Changes', '改动'}")).firstMatch
        XCTAssertTrue(changes.exists)
        changes.tap()
        XCTAssertTrue(app.staticTexts["ChatView.swift"].waitForExistence(timeout: 5))
        sleep(1)
        save("footer-3-changes")
        // The file's diff, highlighted as Swift (X: diffs had no colours).
        app.staticTexts["ChatView.swift"].tap()
        sleep(2)
        save("footer-4-diff")
    }
}

/// A turn's changes sheet keeps an open file's name pinned at the top while
/// its long diff scrolls under it.
final class HerdrChangesStickyUITests: XCTestCase {
    func testOpenFileNameStaysPinned() throws {
        let env = ProcessInfo.processInfo.environment
        let app = XCUIApplication()
        let save = { (step: String) in
            guard let dir = env["DESIGN_SHOTS_DIR"] else { return }
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("changes-sticky-\(step)\(env["DESIGN_SHOTS_SUFFIX"] ?? "").png"))
        }
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p1", "ALMA_DEV_HERDR_LONGDIFF": "1"]
        app.launch()
        XCTAssertTrue(app.staticTexts["Raise the deployment target to iOS 17."].firstMatch.waitForExistence(timeout: 30))
        let changes = app.buttons.matching(NSPredicate(format: "label IN {'Changes', '改动'}")).firstMatch
        XCTAssertTrue(changes.waitForExistence(timeout: 5))
        changes.tap()
        let name = app.staticTexts["DEPLOY.md"]
        XCTAssertTrue(name.waitForExistence(timeout: 5))
        name.tap()
        XCTAssertTrue(app.staticTexts["// line 1 of the deployment notes"].waitForExistence(timeout: 5))
        // To the large detent (a swipe up from the top of the list), then
        // into the diff.
        save("1-open")
        let drag = { (from: CGFloat, to: CGFloat) in
            app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: from))
                .press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: to)))
        }
        drag(0.9, 0.3)
        sleep(1)
        save("2-large")
        let top = name.frame.minY
        drag(0.85, 0.45)
        sleep(1)
        save("3-scrolled")
        XCTAssertFalse(app.staticTexts["// line 1 of the deployment notes"].isHittable, "the diff never scrolled")
        XCTAssertTrue(name.exists && name.isHittable, "the file name scrolled away with its diff")
        let bar = app.navigationBars.firstMatch.frame
        XCTAssertLessThanOrEqual(name.frame.minY, top, "the name did not move up to the top")
        XCTAssertLessThan(name.frame.minY - bar.maxY, 40, "the name is not pinned under the bar")
    }
}

/// Opening a file in a turn's changes sheet hung the app and killed it a
/// few seconds later when the diff's lines were of many widths, some far
/// past the screen (Discord: tuantuantrader). The sheet must still scroll
/// and close.
final class HerdrChangesWideDiffUITests: XCTestCase {
    func testWideDiffOpensAndTheSheetStillCloses() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p1", "ALMA_DEV_HERDR_LONGDIFF": "wide"]
        app.launch()
        XCTAssertTrue(app.staticTexts["Raise the deployment target to iOS 17."].firstMatch.waitForExistence(timeout: 30))
        let changes = app.buttons.matching(NSPredicate(format: "label IN {'Changes', '改动'}")).firstMatch
        XCTAssertTrue(changes.waitForExistence(timeout: 5))
        changes.tap()
        let name = app.staticTexts["Wide.swift"]
        XCTAssertTrue(name.waitForExistence(timeout: 5))
        name.tap()
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label CONTAINS 'let value9 = compute(9'")).firstMatch.waitForExistence(timeout: 10), "the diff never showed")
        let drag = { (from: CGFloat, to: CGFloat) in
            app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: from))
                .press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: to)))
        }
        drag(0.9, 0.3)
        drag(0.85, 0.3)
        drag(0.85, 0.3)
        sleep(5)
        XCTAssertEqual(app.state, .runningForeground, "the app died with the diff open")
        let done = app.buttons["Done"].firstMatch
        XCTAssertTrue(done.waitForExistence(timeout: 5))
        done.tap()
        XCTAssertTrue(name.waitForNonExistence(timeout: 10), "the sheet did not close")
        XCTAssertEqual(app.state, .runningForeground)
    }
}
