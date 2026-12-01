import XCTest

/// An agent pane's dock (AgentDockSheet) against the stand-in Mac, each tab
/// written as a PNG to DESIGN_SHOTS_DIR (pass it as
/// TEST_RUNNER_DESIGN_SHOTS_DIR). Skipped without it.
final class AgentDockShotsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }
    private var suffix: String { ProcessInfo.processInfo.environment["DESIGN_SHOTS_SUFFIX"] ?? "" }
    private var language: [String] {
        guard let lang = ProcessInfo.processInfo.environment["DESIGN_SHOTS_LANG"] else { return [] }
        return ["-AppleLanguages", "(\(lang))"]
    }

    private func shot(_ name: String) {
        guard let dir else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(suffix).png"))
    }

    private func dock(_ tab: String, pane: String = "p1", _ env: [String: String] = [:], wait: String) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = language
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_HERDR_OPEN": pane, "ALMA_DEV_DOCK": tab].merging(env) { $1 }
        app.launch()
        XCTAssertTrue(app.staticTexts[wait].firstMatch.waitForExistence(timeout: 30), "\(tab): no \(wait)")
        sleep(2)
        return app
    }

    func testFilesAndChanges() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        var app = dock("files", wait: "NOTES.md")
        shot("1-files")
        app.terminate()

        app = dock("changes", wait: "ChatView.swift")
        shot("2-changes")
        app.staticTexts["ChatView.swift"].firstMatch.tap()
        sleep(2)
        XCTAssertEqual(app.state, .runningForeground, "the file's changes crashed the app")
        shot("2b-changes-file")
    }

    func testGit() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        let app = dock("git", wait: "project.yml")
        shot("3-git")
        app.staticTexts["project.yml"].firstMatch.tap()
        sleep(2)
        shot("3b-git-diff")
        app.navigationBars.buttons.element(boundBy: 0).tap()
        sleep(1)
        app.buttons["Generate commit message with AI"].firstMatch.tap()
        sleep(2)
        shot("3c-git-message")
        app.buttons["Commit"].firstMatch.tap()
        sleep(3)
        shot("3d-git-committed")
    }

    func testTerminal() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        _ = dock("terminal", wait: "Terminal 1")
        sleep(2)
        shot("4-terminal")
    }

    func testOutputs() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        var app = dock("outputs", pane: "p3", ["ALMA_DEV_HERDR_SENT": "1"], wait: "Release notes 0.4.670.pdf")
        shot("5-outputs")
        app.terminate()

        app = dock("outputs", pane: "p4", ["ALMA_DEV_HERDR_SUBAGENT_CARD": "1", "ALMA_DEV_HERDR_CODEX": "1"], wait: "MenuUITests.swift")
        shot("5b-outputs-subagents")
        // The transcript is still growing; a re-render can close a menu
        // that is opening, so try again until its item shows.
        let item = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Find every menu test")).firstMatch
        for _ in 0..<3 where !item.exists {
            app.buttons["dock.outputs.picker"].firstMatch.tap()
            _ = item.waitForExistence(timeout: 3)
        }
        if !item.exists, let dir {
            try? app.debugDescription.write(toFile: dir + "/5c-tree.txt", atomically: true, encoding: .utf8)
        }
        XCTAssertTrue(item.exists, "the picker lists no subagent")
        shot("5c-outputs-picker")
        item.tap()
        sleep(3)
        shot("5d-outputs-subagent")
    }
}
