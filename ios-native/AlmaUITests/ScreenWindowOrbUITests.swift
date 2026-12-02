import XCTest

/// The window orb over the full-screen picture (after InfyniDock's remote-touch
/// ball): its lower half goes back and forth between two apps, its upper half
/// opens the wall of windows, and a window picked there comes forward with the
/// whole desktop still shown. Shots go to DESIGN_SHOTS_DIR.
@MainActor
final class ScreenWindowOrbUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    func testBackAndForthAndTheWall() {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN_MOUSE": "touch", "ALMA_DEV_NO_SAFE_MODE": "1",
            "ALMA_DEV_SCREEN_FULL": "1", "ALMA_DEV_SCREEN_WINDOWS": "desktop",
            "ALMA_DEV_SCREEN_VIDEO": "live",
        ]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US",
                                "-screen.touchHintSeen", "YES", "-screen.mouseHintSeen", "YES"]
        app.launch()
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")

        let back = app.buttons["screen.windowOrb.previous"].firstMatch
        XCTAssertTrue(back.waitForExistence(timeout: 10), "no window orb")
        let wantXcode = expectation(for: NSPredicate(format: "value == 'Xcode'"), evaluatedWith: back)
        wait(for: [wantXcode], timeout: 5)
        shot("orb-awake")

        back.tap()
        let wantSafari = expectation(for: NSPredicate(format: "value == 'Safari'"), evaluatedWith: back)
        wait(for: [wantSafari], timeout: 3)
        back.tap()
        let wantXcodeAgain = expectation(for: NSPredicate(format: "value == 'Xcode'"), evaluatedWith: back)
        wait(for: [wantXcodeAgain], timeout: 3)

        sleep(4)
        shot("orb-idle")

        app.buttons["screen.windowOrb.wall"].firstMatch.tap()
        let wall = app.descendants(matching: .any)["screen.windowWall"].firstMatch
        XCTAssertTrue(wall.waitForExistence(timeout: 5), "the wall did not open")
        let notes = wall.buttons["Notes, Release checklist"].firstMatch
        XCTAssertTrue(notes.waitForExistence(timeout: 5), "no Notes on the wall")
        sleep(1)
        shot("orb-wall")
        notes.tap()
        XCTAssertTrue(wall.waitForNonExistence(timeout: 3), "picking a window did not close the wall")
        // Notes in front now: back goes to the app before it, Safari.
        let afterNotes = expectation(for: NSPredicate(format: "value == 'Safari'"), evaluatedWith: back)
        wait(for: [afterNotes], timeout: 3)
        // Still the whole desktop: the orb stays.
        XCTAssertTrue(back.exists)
        XCTAssertEqual(app.state, .runningForeground)
    }
}
