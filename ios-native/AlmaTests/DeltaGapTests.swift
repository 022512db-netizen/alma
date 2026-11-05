import XCTest
@testable import Alma

/// A delta lost while the socket was down left every later one waiting
/// behind the gap: the Thought stopped at its first token and the tool rows
/// spun for the rest of the turn. A fetched snapshot now steps over it.
final class DeltaGapTests: XCTestCase {
    private func delta(_ seq: Int, _ text: String) -> MessageDelta {
        MessageDelta(.parse(#"{"type":"text_append","seq":\#(seq),"partIndex":0,"text":"\#(text)"}"#)!)!
    }

    private func message(_ reasoning: String) -> ChatMessage {
        ChatMessage(.parse(#"{"id":"m1","threadId":"t1","message":{"role":"assistant","parts":[{"type":"reasoning","text":"\#(reasoning)","state":"streaming"}]}}"#)!)!
    }

    func testFetchedSnapshotStepsOverALostDelta() {
        var acc = DeltaAccumulator(message: message("Let"))
        XCTAssertTrue(acc.apply([delta(1, " me")]))
        // seq 2 never arrives.
        for s in 3...22 { _ = acc.apply([delta(s, " x")]) }
        XCTAssertEqual(acc.message.parts[0].text, "Let me")
        XCTAssertTrue(acc.isStalled)

        acc.reconcile(snapshot: message("Let me think x x"), authoritative: true)
        XCTAssertFalse(acc.isStalled)
        XCTAssertTrue(acc.apply([delta(23, " more")]))
        XCTAssertEqual(acc.message.parts[0].text, "Let me think x x more")
    }

    func testShortReorderingIsNotAStall() {
        var acc = DeltaAccumulator(message: message(""))
        _ = acc.apply([delta(1, "a")])
        _ = acc.apply([delta(3, "c")])
        XCTAssertFalse(acc.isStalled)
        _ = acc.apply([delta(2, "b")])
        XCTAssertEqual(acc.message.parts[0].text, "abc")
    }
}
