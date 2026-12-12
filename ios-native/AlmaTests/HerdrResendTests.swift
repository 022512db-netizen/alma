import XCTest
@testable import Alma

/// Retry and Edit (AgentResend.swift): a rewind refused while the stopped
/// agent settles, and a prompt the reopened one isn't ready for, are asked
/// again; anything else fails at once. Port of desktop-native's herdr
/// resend.go.
@MainActor
final class HerdrResendTests: XCTestCase {
    func testRewindFailureKeepsItsCode() {
        XCTAssertThrowsError(try HerdrRewind.done(status: 200, json: JSONValue.parse(#"{"error": {"code": "agent_busy", "message": "claude is working"}}"#))) {
            XCTAssertTrue(HerdrResend.busy($0))
            XCTAssertEqual(($0 as? HerdrRewind.Failure)?.message, HerdrRewind.message(code: "agent_busy", detail: nil))
        }
        XCTAssertThrowsError(try HerdrRewind.done(status: 200, json: JSONValue.parse(#"{"error": {"code": "no_checkpoint", "message": "x"}}"#))) {
            XCTAssertFalse(HerdrResend.busy($0))
        }
        XCTAssertTrue(HerdrResend.notReady(AgentError(message: "agent is starting", code: "agent_not_ready")))
        XCTAssertFalse(HerdrResend.notReady(AgentError(message: "t13 is blocked (permission)", code: "agent_blocked")))
        XCTAssertFalse(HerdrResend.notReady(HerdrRewind.Failure(message: "x", code: "agent_not_ready")))
    }

    func testRetriesWhileTransient() async throws {
        var calls = 0
        let busy = HerdrRewind.Failure(message: "busy", code: "agent_busy")
        let text = try await HerdrResend.retrying(for: .seconds(5), every: .milliseconds(5), while: HerdrResend.busy) {
            calls += 1
            if calls < 3 { throw busy }
            return "Raise the target"
        }
        XCTAssertEqual(text, "Raise the target")
        XCTAssertEqual(calls, 3)
    }

    func testOtherFailuresAreNotRetried() async {
        var calls = 0
        do {
            _ = try await HerdrResend.retrying(for: .seconds(5), every: .milliseconds(5), while: HerdrResend.busy) { () async throws -> String in
                calls += 1
                throw HerdrRewind.Failure(message: "gone", code: "message_not_found")
            }
            XCTFail("expected a failure")
        } catch {
            XCTAssertEqual((error as? HerdrRewind.Failure)?.code, "message_not_found")
        }
        XCTAssertEqual(calls, 1)
    }

    func testGivesUpAfterTheWait() async {
        var calls = 0
        do {
            _ = try await HerdrResend.retrying(for: .milliseconds(60), every: .milliseconds(10), while: HerdrResend.notReady) { () async throws -> String in
                calls += 1
                throw AgentError(message: "not ready", code: "agent_not_ready")
            }
            XCTFail("expected a failure")
        } catch {
            XCTAssertTrue(HerdrResend.notReady(error))
        }
        XCTAssertGreaterThan(calls, 1)
        XCTAssertLessThan(calls, 20)
    }
}
