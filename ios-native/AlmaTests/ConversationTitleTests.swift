import XCTest
@testable import Alma

/// A tab nobody named carries a number for a label; on Windows a pi run from
/// PowerShell leaves the shell's title up. Neither names the conversation:
/// the terminal title's topic does, else the latest turn, else "Tab N", as on
/// the Mac (X: funnymudpee_1).
@MainActor
final class ConversationTitleTests: XCTestCase {
    func testANumberLabelAndTheShellsTitleGiveWayToTheTurn() {
        let snap = HerdrSnapshot(.object([
            "tabs": .array([
                .object(["tab_id": "t1", "workspace_id": "w1", "number": 3, "label": "3"]),
                .object(["tab_id": "t2", "workspace_id": "w1", "number": 4, "label": "Release notes"]),
            ]),
            "panes": .array([
                .object(["pane_id": "p1", "workspace_id": "w1", "tab_id": "t1", "agent": "pi",
                         "terminal_title_stripped": #"C:\WINDOWS\System32\WindowsPowerShell\v1.0\powershell.exe"#, "turn_title": "修复登录页样式"]),
                .object(["pane_id": "p2", "workspace_id": "w1", "tab_id": "t1", "agent": "pi", "terminal_title_stripped": "π - alma"]),
                .object(["pane_id": "p3", "workspace_id": "w1", "tab_id": "t1", "agent": "claude",
                         "terminal_title_stripped": "✳ Fix the toast", "turn_title": "Later turn"]),
                .object(["pane_id": "p4", "workspace_id": "w1", "tab_id": "t2", "agent": "pi", "turn_title": "Something else"]),
            ]),
        ]))
        let p = Dictionary(uniqueKeysWithValues: snap.panes.map { ($0.id, $0) })
        XCTAssertEqual(snap.name(of: p["p1"]!), "修复登录页样式")
        XCTAssertEqual(snap.name(of: p["p2"]!), String(localized: "Tab \(3)"))
        XCTAssertEqual(snap.name(of: p["p3"]!), "Fix the toast")
        XCTAssertEqual(snap.name(of: p["p4"]!), "Release notes")
    }
}
