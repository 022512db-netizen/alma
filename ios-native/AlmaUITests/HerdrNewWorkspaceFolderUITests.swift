import XCTest

/// New Workspace picks its folder by walking the Mac's folders, never by
/// typing a path (ALMA_DEV_SCREEN=herdr, FakeHerdrBackend's /api/fs/browse):
/// Folder → workspace → projects → alma → Use This Folder lands back in the
/// form with that folder chosen and the name taken from it. Shots go to
/// DESIGN_SHOTS_DIR when it is set.
final class HerdrNewWorkspaceFolderUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    func testPickFolderByWalking() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_NEWWS": "1"]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()

        let folderRow = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Folder'")).firstMatch
        XCTAssertTrue(folderRow.waitForExistence(timeout: 30), "New Workspace didn't open")
        XCTAssertTrue(folderRow.label.contains("Home"), "an empty folder should read Home: \(folderRow.label)")
        shot("newws-form")
        folderRow.tap()

        for name in ["workspace", "projects", "alma"] {
            let row = app.buttons.matching(NSPredicate(format: "label == %@", name)).firstMatch
            XCTAssertTrue(row.waitForExistence(timeout: 10), "no \(name) folder to step into")
            row.tap()
        }
        let use = app.buttons["Use This Folder"]
        XCTAssertTrue(use.waitForExistence(timeout: 10))
        shot("newws-walk")
        use.tap()

        XCTAssertTrue(folderRow.waitForExistence(timeout: 10), "didn't come back to the form")
        let deadline = Date.now.addingTimeInterval(5)
        while !folderRow.label.contains("~/workspace/projects/alma"), Date.now < deadline { usleep(200_000) }
        XCTAssertTrue(folderRow.label.contains("~/workspace/projects/alma"), "folder row: \(folderRow.label)")
        // The name defaults to the folder's own.
        let name = app.textFields.matching(NSPredicate(format: "placeholderValue == 'alma'")).firstMatch
        XCTAssertTrue(name.waitForExistence(timeout: 5), "no name field defaulting to alma")
        shot("newws-picked")
    }
}
