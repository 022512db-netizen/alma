import XCTest
@testable import Alma

/// A HERDR Core note typed into a lead Claude carries a child's last lines:
/// its numbered choice and "Esc to cancel" are the child's, not a dialog on
/// this screen (X: @Orz_C). desktop-native's prompt_hc_test.go.
final class HcNoteScreenTests: XCTestCase {
    private let screen = """
    ⏺ Started t7 on the build.

    ❯ <hc>t7 build exited (exit 0). Last lines:
      Do you want to proceed?
      ❯ 1. Yes
        2. No
      Esc to cancel
      Read: hc read t7</hc>
    ────────────────────────────────────────
    ❯ 
    ────────────────────────────────────────

    """

    func testHcNoteIsNoDialog() {
        XCTAssertFalse(PendingPrompt.screenAsks(screen))
        XCTAssertNil(PendingPrompt.parse(screen))
        let bare = screen.replacingOccurrences(of: "<hc>", with: "").replacingOccurrences(of: "</hc>", with: "")
        XCTAssertTrue(PendingPrompt.screenAsks(bare), "without the marks it is a dialog")
    }

    func testHcNoteCutOff() {
        let cut = "❯ <hc from=\"t6k\">pick one:\n  1. Yes\n  2. No\n  Enter to confirm\n────────────────\n❯ \n────────────────\n"
        XCTAssertFalse(PendingPrompt.screenAsks(cut))
    }

    func testDialogUnderAnHcMessageIsRead() throws {
        let file = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("desktop-native/internal/herdr/testdata/ask-screens/cjk-56x47-core.ansi")
        let plain = ANSIText.strip(try String(contentsOf: file, encoding: .utf8))
        XCTAssertTrue(PendingPrompt.screenDialog(plain))
        let p = try XCTUnwrap(PendingPrompt.parse(plain))
        XCTAssertGreaterThanOrEqual(p.options.count, 4)
        XCTAssertTrue(p.options[0].label.hasPrefix("Android"))
    }
}
