import XCTest
@testable import Alma

/// A full-screen agent keeps nothing above its screen; the phone's swipe
/// turns its wheel then, and only for an agent known to take the wheel.
final class AgentScreenWheelTests: XCTestCase {
    func testOnlyAFullScreenClaudeScrollsItself() {
        let none: JSONValue = ["max_offset_from_bottom": 0, "offset_from_bottom": 0, "viewport_rows": 37]
        let some: JSONValue = ["max_offset_from_bottom": 272, "offset_from_bottom": 0, "viewport_rows": 37]
        XCTAssertTrue(AgentScreenFeed.scrollsItself(agent: "claude", scroll: none))
        XCTAssertFalse(AgentScreenFeed.scrollsItself(agent: "claude", scroll: some), "lines above the screen read back as history")
        XCTAssertFalse(AgentScreenFeed.scrollsItself(agent: "pi", scroll: none), "pi doesn't ask for the mouse: the turns would be typed")
        XCTAssertFalse(AgentScreenFeed.scrollsItself(agent: nil, scroll: none), "a shell")
        XCTAssertFalse(AgentScreenFeed.scrollsItself(agent: "claude", scroll: nil), "a terminal herdr has no scroll for")
    }

    func testWheelReportsAreSGR() {
        XCTAssertEqual(AgentScreenFeed.wheelReport(up: true, turns: 2, col: 40, row: 12), "\u{1B}[<64;40;12M\u{1B}[<64;40;12M")
        XCTAssertEqual(AgentScreenFeed.wheelReport(up: false, turns: 1, col: 0, row: 0), "\u{1B}[<65;1;1M")
        XCTAssertEqual(AgentScreenFeed.wheelReport(up: true, turns: 0, col: 1, row: 1), "")
    }
}
