import XCTest
@testable import Alma

/// The agent chat's message rail: one mark per message the reader sent in
/// the whole session, not only in the pages read so far.
@MainActor
final class AgentRailMarksTests: XCTestCase {
    private func item(_ id: String, _ kind: String = "user", queued: Bool = false) -> HerdrChatItem {
        HerdrChatItem(.object(["id": .string(id), "kind": .string(kind), "text": .string("m \(id)"), "queued": .bool(queued)]))!
    }

    private func mark(_ id: String) -> TurnRailMark { TurnRailMark(id: id, text: "m \(id)") }

    private func ids(_ marks: [TurnRailMark]) -> [String] { marks.map(\.id) }

    func testTheWholeSessionIsListedThoughOnlyTheLastPageIsLoaded() {
        let loaded = [item("u4"), item("a4", "assistant"), item("u5"), item("a5", "assistant")]
        let all = ["u1", "u2", "u3", "u4", "u5"].map(mark)
        XCTAssertEqual(ids(AgentRail.marks(loaded, sending: [], all: all)), ["u1", "u2", "u3", "u4", "u5"])
    }

    func testAMessageTakenInMidTurnIsAMarkToo() {
        let loaded = [item("u1"), item("q1", queued: true), item("a1", "assistant")]
        XCTAssertEqual(ids(AgentRail.marks(loaded, sending: [])), ["u1", "q1"])
    }

    func testWhatTheListHasNotCaughtUpWithGoesWhereItIs() {
        let loaded = [item("u2"), item("u3"), item("a3", "assistant")]
        let sending = [HerdrChatItem(sending: "next", id: "sending-1")]
        let all = ["u1", "u2"].map(mark)
        XCTAssertEqual(ids(AgentRail.marks(loaded, sending: sending, all: all)), ["u1", "u2", "u3", "sending-1"])
    }

    func testOneMissingBetweenListedOnesStaysBetweenThem() {
        let loaded = [item("u2"), item("x"), item("u3")]
        let all = ["u1", "u2", "u3"].map(mark)
        XCTAssertEqual(ids(AgentRail.marks(loaded, sending: [], all: all)), ["u1", "u2", "x", "u3"])
    }

    func testAListThatSharesNothingWithTheChatIsLeftOut() {
        let loaded = [item("n1"), item("n2")]
        let all = ["o1", "o2", "o3"].map(mark)
        XCTAssertEqual(ids(AgentRail.marks(loaded, sending: [], all: all)), ["n1", "n2"])
    }

    func testWithoutTheListTheLoadedMessagesAreTheMarks() {
        let loaded = [item("u1"), item("a1", "assistant"), item("u2")]
        XCTAssertEqual(ids(AgentRail.marks(loaded, sending: [], all: nil)), ["u1", "u2"])
    }

    func testAboveTheFirstLoadedMessageTheOneBeforeItIsBeingRead() {
        let tracker = TurnRailTracker()
        let marks = ["u1", "u2", "u3", "u4"].map(mark)
        // Only u3 and u4 are laid out, both below the reading line.
        _ = tracker.report("u3", top: 500, marks: marks, viewport: 1000, atEnd: false)
        XCTAssertEqual(tracker.report("u4", top: 900, marks: marks, viewport: 1000, atEnd: false), 1)
        XCTAssertEqual(tracker.report("u3", top: 100, marks: marks, viewport: 1000, atEnd: false), 2)
    }

    /// A jump down the rail: the rows read before it leave the lazy stack
    /// and are forgotten, so the lit tick follows to the message jumped to
    /// (Discord: Been: it stayed on the one read before).
    func testRowsThatLeftTheStackDoNotHoldTheLitTick() {
        let tracker = TurnRailTracker()
        let marks = (1...8).map { mark("u\($0)") }
        _ = tracker.report("u2", top: -300, marks: marks, viewport: 1000, atEnd: false)
        XCTAssertEqual(tracker.report("u3", top: 200, marks: marks, viewport: 1000, atEnd: false), 2)
        _ = tracker.report("u4", top: 900, marks: marks, viewport: 1000, atEnd: false)
        // The jump to u7.
        _ = tracker.report("u6", top: -200, marks: marks, viewport: 1000, atEnd: false)
        _ = tracker.report("u7", top: 100, marks: marks, viewport: 1000, atEnd: false)
        for id in ["u2", "u3"] { _ = tracker.report(id, top: .nan, marks: marks, viewport: 1000, atEnd: false) }
        XCTAssertEqual(tracker.report("u4", top: .nan, marks: marks, viewport: 1000, atEnd: false), 6)
    }

    /// A weeks-long agy loop (X: @Orz_C): thousands of messages on the rail,
    /// the last few laid out. The lit tick is found from those rows, and a
    /// message sent since moves it on.
    func testALongRailFindsTheMessageFromTheRowsLaidOut() {
        let tracker = TurnRailTracker()
        var marks = (0..<6000).map { mark("u\($0)") }
        _ = tracker.report("u5997", top: -400, marks: marks, viewport: 1000, atEnd: false)
        _ = tracker.report("u5998", top: 150, marks: marks, viewport: 1000, atEnd: false)
        XCTAssertEqual(tracker.report("u5999", top: 700, marks: marks, viewport: 1000, atEnd: false), 5998)
        marks.append(mark("u6000"))
        _ = tracker.report("u5998", top: -300, marks: marks, viewport: 1000, atEnd: false)
        _ = tracker.report("u5999", top: 100, marks: marks, viewport: 1000, atEnd: false)
        XCTAssertEqual(tracker.report("u6000", top: 300, marks: marks, viewport: 1000, atEnd: false), 6000)
    }
}
