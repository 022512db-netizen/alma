import XCTest
@testable import Alma

/// A turn that ended while the link was down left the page on "Thinking…"
/// with a stop button, even after the reconnect, and a page opened from the
/// "reply finished" notification showed the same (X: NobodyOrc). The
/// connect-time `generating_snapshot` and the notification now end it.
@MainActor
final class StaleGeneratingTests: XCTestCase {
    private func event(_ type: String, _ data: String) throws -> ThreadEvent {
        try XCTUnwrap(ThreadEvent(XCTUnwrap(.parse(#"{"type":"\#(type)","data":\#(data)}"#))))
    }

    /// ThreadModel holds its app unowned: the test keeps it alive.
    private var app: AppModel?

    /// A page whose turn is running, its reply mid-stream.
    private func runningModel() throws -> (AppModel, ThreadModel) {
        let app = AppModel()
        self.app = app
        let model = app.threadModel(for: "t1")
        model.handle(try event("thread_generating", #"{"id":"t1","isGenerating":true}"#))
        model.handle(try event("message_added", #"{"id":"a1","threadId":"t1","message":{"role":"assistant","parts":[{"type":"reasoning","text":"hm","state":"streaming"}]}}"#))
        XCTAssertTrue(model.isGenerating)
        XCTAssertEqual(model.messages.last?.parts.first?.state, "streaming")
        return (app, model)
    }

    func testReconnectSnapshotWithoutTheThreadEndsTheTurn() throws {
        let (_, model) = try runningModel()
        model.applyGeneratingSnapshot(try XCTUnwrap(.parse(#"{"ids":["other"],"compacting":[]}"#)))
        XCTAssertFalse(model.isGenerating)
        XCTAssertEqual(model.messages.last?.parts.first?.state, "done", "the streaming row settles too")
    }

    func testReconnectSnapshotStillGeneratingKeepsTheTurn() throws {
        let (_, model) = try runningModel()
        model.applyGeneratingSnapshot(try XCTUnwrap(.parse(#"{"ids":["t1"],"compacting":[]}"#)))
        XCTAssertTrue(model.isGenerating)
        XCTAssertEqual(model.messages.last?.parts.first?.state, "streaming")
    }

    func testSnapshotStartsATurnSeenOnlyThere() throws {
        let app = AppModel()
        self.app = app
        let model = app.threadModel(for: "t1")
        model.applyGeneratingSnapshot(try XCTUnwrap(.parse(#"{"ids":["t1"]}"#)))
        XCTAssertTrue(model.isGenerating)
    }

    func testReplyFinishedNotificationEndsTheTurn() throws {
        let (app, model) = try runningModel()
        app.replyFinished(threadId: "t1", mac: nil, at: Date().addingTimeInterval(1))
        XCTAssertFalse(model.isGenerating)
        XCTAssertEqual(model.messages.last?.parts.first?.state, "done")
    }

    func testTappingTheNotificationEndsTheTurnAndOpensTheThread() throws {
        let (app, model) = try runningModel()
        app.open(threadId: "t1", replyFinishedAt: Date().addingTimeInterval(1))
        XCTAssertFalse(model.isGenerating)
        XCTAssertEqual(app.requestedThreadId, "t1")
    }

    func testAnOlderNotificationDoesNotEndANewerTurn() throws {
        let (app, model) = try runningModel()
        app.replyFinished(threadId: "t1", mac: nil, at: Date().addingTimeInterval(-60))
        XCTAssertTrue(model.isGenerating, "a turn seen starting after the push is still running")
    }

    func testAnotherComputersNotificationIsIgnored() throws {
        let (app, model) = try runningModel()
        app.replyFinished(threadId: "t1", mac: "someone-else", at: Date().addingTimeInterval(1))
        XCTAssertTrue(model.isGenerating)
    }
}
