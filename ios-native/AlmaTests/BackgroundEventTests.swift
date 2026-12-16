import XCTest
@testable import Alma

final class BackgroundEventTests: XCTestCase {
    func testParsesOmpAsyncResultEvents() {
        let agent = BackgroundEvent(#"Agent "Wave1Systemd" finished"#)
        XCTAssertEqual(agent?.source, .agent)
        XCTAssertEqual(agent?.title, "Wave1Systemd")
        XCTAssertEqual(agent?.outcome, .done)
        XCTAssertNil(agent?.exitCode)

        let taskFailed = BackgroundEvent(#"Background task "Send real-time Discord ack replies" failed"#)
        XCTAssertEqual(taskFailed?.source, .task)
        XCTAssertEqual(taskFailed?.title, "Send real-time Discord ack replies")
        XCTAssertEqual(taskFailed?.outcome, .failed)

        let cmdFailed = BackgroundEvent(#"Background command "xcodebuild" failed (exit code 2)"#)
        XCTAssertEqual(cmdFailed?.source, .command)
        XCTAssertEqual(cmdFailed?.outcome, .failed)
        XCTAssertEqual(cmdFailed?.exitCode, 2)

        let stopped = BackgroundEvent(#"Background command "gh run watch" stopped"#)
        XCTAssertEqual(stopped?.source, .command)
        XCTAssertEqual(stopped?.outcome, .stopped)

        let matched = BackgroundEvent(#"Monitor "srv /ERROR/" matched 5 lines"#)
        XCTAssertEqual(matched?.source, .monitor)
        XCTAssertEqual(matched?.title, "srv /ERROR/")
        XCTAssertEqual(matched?.outcome, .ended)
        XCTAssertEqual(matched?.detail, "matched 5 lines")
    }
}
