import XCTest

/// The Mac sidebar's workspaces on the phone: a strip under the layout
/// switch in Projects, All first; a tap keeps the list to that
/// workspace's projects (Discord: EC). Shots go to DESIGN_SHOTS_DIR.
final class ThreadsSpacesUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    func testPickingAWorkspaceKeepsTheList() throws {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_THREADS_LAYOUT": "projects", "ALMA_DEV_THREADS_MANY": "1",
                                 "ALMA_DEV_THREADS_SPACES": "1"]
        app.launch()
        XCTAssertTrue(app.staticTexts["alma"].firstMatch.waitForExistence(timeout: 30))
        sleep(1)
        let strip = app.scrollViews["threadsSpaces"].firstMatch
        XCTAssertTrue(strip.exists, "workspace strip")
        XCTAssertTrue(app.buttons["Work"].exists && app.buttons["Side projects"].exists, "workspaces listed")
        XCTAssertTrue(app.staticTexts["project-5"].exists || app.collectionViews.firstMatch.exists)
        shot("spaces-all")

        app.buttons["Side projects"].firstMatch.tap()
        sleep(1)
        shot("spaces-side")
        XCTAssertTrue(app.staticTexts["website"].exists, "website is in Side projects")
        XCTAssertTrue(app.staticTexts["project-2"].exists, "project-2 is in Side projects")
        XCTAssertFalse(app.staticTexts["alma"].exists, "alma is in Work, not here")
        XCTAssertFalse(app.staticTexts["project-0"].exists, "project-0 is in Work, not here")

        app.buttons["Work"].firstMatch.tap()
        sleep(1)
        shot("spaces-work")
        XCTAssertTrue(app.staticTexts["alma"].exists, "alma is in Work")
        XCTAssertFalse(app.staticTexts["website"].exists, "website is not in Work")

        app.buttons["Writing"].firstMatch.tap()
        sleep(1)
        shot("spaces-empty")
        XCTAssertFalse(app.staticTexts["alma"].exists, "an empty workspace shows no project")
        XCTAssertFalse(app.staticTexts["website"].exists, "an empty workspace shows no project")

        app.buttons["All"].firstMatch.tap()
        sleep(1)
        // alma (Work) back after the empty workspace: the list is no longer kept to one.
        // website sits further down the long list, not yet laid out.
        XCTAssertTrue(app.staticTexts["alma"].exists, "All shows every project")
        shot("spaces-all-again")
    }
}
