import XCTest

/// A table comes in without its selection and is given it once the page has
/// been still (PageRest): a long press on a cell does what it did before.
@MainActor
final class TableSelectUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private func launch(_ env: [String: String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launchEnvironment = env.merging(["ALMA_DEV_NO_SAFE_MODE": "1"]) { a, _ in a }
        app.launch()
        return app
    }

    private func press(_ app: XCUIApplication, _ words: String, _ name: String) {
        let cell = app.staticTexts[words].firstMatch
        XCTAssertTrue(cell.waitForExistence(timeout: 20), "no table in the \(name)")
        for _ in 0..<6 where !cell.isHittable { app.swipeUp(); sleep(1) }
        sleep(2)
        cell.press(forDuration: 1.2)
        sleep(1)
        let shown = (app.menuItems.allElementsBoundByIndex + app.buttons.allElementsBoundByIndex.filter { $0.isHittable }).map { $0.label }
        print("TABLESELECT \(name): \(shown)")
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.name = "table-\(name)-pressed"
        a.lifetime = .keepAlways
        add(a)
        XCTAssertTrue(app.buttons["Copy"].firstMatch.exists || app.menuItems["Copy"].firstMatch.exists, "a long press on a cell of the \(name) offers no Copy")
    }

    func testAlmaChat() {
        press(launch(["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_THREADS_OPEN": "c2", "ALMA_DEV_THREADS_CODE": "crlf"]), "finished", "chat")
    }

    func testAgentChat() throws {
        let file = "/tmp/alma-table-chat.json"
        let text = "Three runs:\n\n| Step | Host | Result |\n| --- | --- | --- |\n| build | mac2 | passed |\n| upload | HQ | waiting |\n\nThe upload is next."
        let chat: [String: Any] = ["page": ["path": "/dev/table.jsonl", "start": 0, "end": 20, "items": [
            ["id": "u1", "kind": "user", "time": "2026-12-24T08:00:00Z", "text": "How did the runs go?"],
            ["id": "a1", "kind": "assistant", "time": "2026-12-24T08:01:00Z", "text": text],
        ]], "session_id": "s-table"]
        try JSONSerialization.data(withJSONObject: chat).write(to: URL(fileURLWithPath: file))
        press(launch(["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_HERDR_OPEN": "p1", "ALMA_DEV_HERDR_CHAT_FILE": file]), "waiting", "agent chat")
    }
}
