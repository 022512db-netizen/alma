import XCTest

/// Pinning a chat against a stand-in Mac that keeps the pins
/// (ALMA_DEV_SCREEN=herdr; FakeHerdrBackend answers /api/herdr/pins): Pin
/// puts it under Pinned, Unpin takes it back out. Shots go to
/// DESIGN_SHOTS_DIR when it is set.
final class HerdrPinsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    private func pinnedHeader(_ app: XCUIApplication) -> XCUIElement {
        app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH 'Pinned'")).firstMatch
    }

    func testPinAndUnpin() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1"]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        let row = app.staticTexts["Fix the iOS archive"].firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 30))
        sleep(2)
        XCTAssertFalse(pinnedHeader(app).exists, "pinned before any pin")

        row.press(forDuration: 1.2)
        let pin = app.buttons["Pin"].firstMatch
        let shown = pin.waitForExistence(timeout: 5)
        shot("pins-menu")
        if !shown { print(app.debugDescription) }
        XCTAssertTrue(shown, "the menu doesn't offer Pin")
        pin.tap()
        XCTAssertTrue(pinnedHeader(app).waitForExistence(timeout: 5), "no Pinned section after Pin")
        sleep(1)
        shot("pins-pinned")

        app.staticTexts["Fix the iOS archive"].firstMatch.press(forDuration: 1.2)
        let unpin = app.buttons["Unpin"].firstMatch
        XCTAssertTrue(unpin.waitForExistence(timeout: 5), "the menu doesn't offer Unpin")
        unpin.tap()
        let gone = expectation(for: NSPredicate(format: "exists == false"), evaluatedWith: pinnedHeader(app))
        wait(for: [gone], timeout: 5)
        shot("pins-unpinned")
    }
}
