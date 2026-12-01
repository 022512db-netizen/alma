import XCTest
@testable import Alma

/// Batch 3: a reply that ends while its chat is closed waits under New
/// Replies until read; ⌘1–9 count the list as it reads; the composer turns
/// into a card once the words wrap.
@MainActor
final class NewRepliesTests: XCTestCase {
    private var key: String { MacScope.active("threads.unseen") }
    private var laterKey: String { MacScope.active("threads.later") }
    private var readKey: String { MacScope.active("threads.readAt") }
    private var notesSinceKey: String { MacScope.active("threads.unseenNotesSince") }

    /// ThreadModel holds its app unowned: the test keeps every app alive.
    private var apps: [AppModel] = []

    private func makeApp(_ ids: [String]) -> AppModel {
        let app = AppModel()
        apps.append(app)
        app.devSeedThreads(ids.map { thread($0) }, workspaces: [])
        return app
    }

    override func setUp() {
        UserDefaults.standard.removeObject(forKey: key)
        UserDefaults.standard.removeObject(forKey: readKey)
        UserDefaults.standard.removeObject(forKey: notesSinceKey)
        UserDefaults.standard.removeObject(forKey: laterKey)
    }

    override func tearDown() {
        UserDefaults.standard.removeObject(forKey: key)
        UserDefaults.standard.removeObject(forKey: readKey)
        UserDefaults.standard.removeObject(forKey: notesSinceKey)
        UserDefaults.standard.removeObject(forKey: laterKey)
    }

    private func thread(_ id: String, metadata: [String: JSONValue] = [:]) -> ChatThread {
        let at = Date(timeIntervalSince1970: 1_800_000_000).ISO8601Format()
        return ChatThread(.object([
            "id": .string(id), "title": .string("Chat \(id)"),
            "createdAt": .string(at), "updatedAt": .string(at), "metadata": .object(metadata),
        ]))!
    }

    /// The count beside a chat's back button names only chats New Replies
    /// can show; one deleted since is dropped from what's kept too
    /// (Discord: Been, "这标记 ·3 … 怎么找都找不回去").
    func testOnlyChatsTheListCanShowCount() {
        let app = makeApp(["a", "b", "gone"])
        app.noteReplyEnded("a")
        app.noteReplyEnded("b")
        app.noteReplyEnded("gone")
        XCTAssertEqual(app.shownUnseenReplies.count, 3)

        // "gone" was deleted on the Mac; "b" runs again.
        app.devSeedThreads([thread("a"), ChatThread(.object([
            "id": .string("b"), "title": .string("Chat b"), "isGenerating": .bool(true),
            "createdAt": .string("2027-01-15T08:00:00Z"), "updatedAt": .string("2027-01-15T08:00:00Z"),
        ]))!], workspaces: [])
        XCTAssertEqual(app.shownUnseenReplies.map(\.id), ["a"])

        app.loadUnseenReplies()
        XCTAssertNil(app.unseenReplies["gone"])
        let again = makeApp([])
        again.loadUnseenReplies()
        XCTAssertNil(again.unseenReplies["gone"], "a deleted chat is dropped from what's kept")
        XCTAssertNotNil(again.unseenReplies["b"], "one running again still waits")
    }

    func testAReplyEndedWhileClosedWaitsUntilRead() {
        let app = makeApp(["a", "b"])
        app.noteReplyEnded("a")
        XCTAssertNotNil(app.unseenReplies["a"])
        XCTAssertNil(app.unseenReplies["b"])

        // Another launch still has it: it's kept per Mac.
        let again = makeApp(["a", "b"])
        again.loadUnseenReplies()
        XCTAssertNotNil(again.unseenReplies["a"])

        app.markReplySeen("a")
        XCTAssertTrue(app.unseenReplies.isEmpty)
        let third = makeApp(["a"])
        third.loadUnseenReplies()
        XCTAssertTrue(third.unseenReplies.isEmpty, "reading it clears what's kept too")
    }

    /// A reply that ended while the app was closed left only its
    /// notification: coming back, it waits under New Replies unless the chat
    /// was read after it, and the first look leaves older ones alone.
    func testANotificationLeftWhileClosedWaitsUnderNewReplies() {
        let app = makeApp(["a", "b", "c"])
        let now = Date.now
        app.noteDeliveredReplies([DeliveredReply(threadId: "a", at: now.addingTimeInterval(-60))])
        XCTAssertTrue(app.unseenReplies.isEmpty, "the first look leaves what was there before")
        XCTAssertNotNil(UserDefaults.standard.object(forKey: notesSinceKey))

        UserDefaults.standard.set(now.addingTimeInterval(-3600), forKey: notesSinceKey)
        app.markReplySeen("b")
        let c = now.addingTimeInterval(-900)
        app.noteDeliveredReplies([
            DeliveredReply(threadId: "a", at: now.addingTimeInterval(-7200)),
            DeliveredReply(threadId: "b", at: now.addingTimeInterval(-1800)),
            DeliveredReply(threadId: "c", at: c),
        ])
        XCTAssertNil(app.unseenReplies["a"], "older than the first look")
        XCTAssertNil(app.unseenReplies["b"], "read after it was delivered")
        XCTAssertEqual(app.unseenReplies["c"], c)

        app.markReplySeen("c")
        app.noteDeliveredReplies([DeliveredReply(threadId: "c", at: c)])
        XCTAssertNil(app.unseenReplies["c"], "a notification still there doesn't bring a read chat back")
    }

    func testAReplyOnScreenIsNotNew() {
        let app = makeApp(["a"])
        let model = app.threadModel(for: "a")
        app.visibleThread = model
        app.noteReplyEnded("a")
        XCTAssertTrue(app.unseenReplies.isEmpty)
    }

    func testOpeningAChatReadsIt() {
        let app = makeApp(["a"])
        app.noteReplyEnded("a")
        let model = app.threadModel(for: "a")
        app.visibleThread = model
        XCTAssertTrue(app.unseenReplies.isEmpty)
    }

    func testADeletedChatIsDroppedOnLoad() {
        let app = makeApp(["a", "gone"])
        app.noteReplyEnded("gone")
        let again = makeApp(["a"])
        again.loadUnseenReplies()
        XCTAssertTrue(again.unseenReplies.isEmpty)
    }

    func testRecentChatsLeaveOutLater() {
        let app = makeApp(["a", "b", "c"])
        UserDefaults.standard.set(ThreadLater.encode(["b": .now.addingTimeInterval(3600)]), forKey: laterKey)
        XCTAssertEqual(app.recentChats.map(\.id), ["a", "c"])
        // Once its time has come it's back.
        UserDefaults.standard.set(ThreadLater.encode(["b": .now.addingTimeInterval(-60)]), forKey: laterKey)
        XCTAssertEqual(app.recentChats.map(\.id), ["a", "b", "c"])
    }

    func testTheSameKeyTwiceIsHeardTwice() {
        XCTAssertNotEqual(KeyRequest(command: .palette), KeyRequest(command: .palette))
    }

    // MARK: The composer as a card

    func testShortWordsStayAPill() {
        XCTAssertFalse(ComposerBarLayout.wraps("", barWidth: 370))
        XCTAssertFalse(ComposerBarLayout.wraps("Also check the widget", barWidth: 370))
    }

    func testWordsThatWrapMakeACard() {
        let long = "Also check the widget extension too. It fails to archive on CI since Friday; bump the build number"
        XCTAssertTrue(ComposerBarLayout.wraps(long, barWidth: 370))
        XCTAssertTrue(ComposerBarLayout.wraps("one\ntwo", barWidth: 370), "a line break is a second line")
    }

    func testMeasuredAtThePillsWidthOnly() {
        // The same words in a wider bar fit one line: the card's own
        // width never feeds back into the choice.
        let words = "Also check the widget extension too"
        XCTAssertTrue(ComposerBarLayout.wraps(words, barWidth: 300))
        XCTAssertFalse(ComposerBarLayout.wraps(words, barWidth: 900))
        XCTAssertFalse(ComposerBarLayout.wraps(words, barWidth: 0), "before the bar is laid out")
    }
}
