import XCTest
@testable import Alma

/// A cite (Quote on a selection) rides beside a reply as `metadata.cite`,
/// field for field the desktop's (desktop-native/internal/app/ct_cite.go).
@MainActor
final class CiteTests: XCTestCase {
    private func message(_ id: String, role: MessageRole = .user, metadata: JSONValue = .object([:])) -> ChatMessage {
        ChatMessage(.object([
            "id": .string(id),
            "threadId": "t1",
            "message": .object(["role": .string(role.rawValue), "parts": .array([])]),
            "metadata": metadata,
        ]))!
    }

    func testStoredCiteIsReadAndJoinsItsReply() {
        let m = message("u2", metadata: [
            "replyTo": ["messageId": "a0", "threadId": "t1", "role": "assistant", "excerpt": "target to 17.0"],
            "cite": ["messageId": "a0", "threadId": "t1", "text": "target to 17.0", "prefix": "…raised the iOS deployment ", "suffix": " and moved…"],
        ])
        let c = Cite(messageId: "a0", threadId: "t1", text: "target to 17.0", prefix: "…raised the iOS deployment ", suffix: " and moved…")
        XCTAssertEqual(m.metadata.cite, c)
        XCTAssertEqual(m.metadata.userCite, c)
        XCTAssertEqual(m.metadata.replyTo?.cite, c, "editing the message keeps its cite")
        XCTAssertEqual(Cite(c.json), c)
    }

    func testMissingOrMalformedCiteIsNil() {
        XCTAssertNil(message("u1").metadata.cite)
        XCTAssertNil(message("u1", metadata: ["cite": "nope"]).metadata.cite)
        XCTAssertNil(message("u1", metadata: ["cite": ["text": "no id"]]).metadata.cite)
        XCTAssertNil(message("u1", metadata: ["cite": ["messageId": "a0", "text": "  \n "]]).metadata.cite)
        XCTAssertNil(message("u1", metadata: ["cite": ["messageId": .string(String(repeating: "x", count: 201)), "text": "t"]]).metadata.cite)
        // Prefix and suffix are optional.
        XCTAssertEqual(message("u1", metadata: ["cite": ["messageId": "a0", "text": "t"]]).metadata.cite?.prefix, "")
    }

    func testCiteOfAnotherMessageThanTheReplyIsNotShown() {
        let m = message("u2", metadata: [
            "replyTo": ["messageId": "a1", "role": "assistant", "excerpt": "x"],
            "cite": ["messageId": "a0", "text": "x"],
        ])
        XCTAssertNil(m.metadata.userCite)
        XCTAssertNil(m.metadata.replyTo?.cite)
    }

    func testSentCiteRidesBesideTheReply() {
        var r = ReplyTo(messageId: "a0", threadId: "t1", role: .assistant, excerpt: "B")
        r.cite = Cite(messageId: "a0", threadId: "t1", text: "B", prefix: "Pick ", suffix: ".")
        XCTAssertNil(r.json["cite"], "older clients read a plain reply")
        let bubble = ChatMessage(optimisticId: "optimistic-1", threadId: "t1", text: "ok", files: [], replyTo: r)
        XCTAssertEqual(bubble.metadata.raw["cite"]?["text"]?.string, "B")
        XCTAssertEqual(bubble.metadata.userCite, r.cite)
    }

    /// The desktop's TestCtContextTrim cases.
    func testContextTrim() {
        let cases: [(String, String, String, String, String)] = [
            ("short", "Run ", " now.", "Run", "now."),
            ("none", "", "", "", ""),
            ("words", "The quick brown fox jumps over the lazy dog and keeps running ",
             " because the farmer opened the gate wide this morning",
             "…over the lazy dog and keeps running ", " because the farmer opened the gate wide…"),
            ("space", "one\n\ntwo   ", "\tthree", "one two", "three"),
            ("cjk", String(repeating: "险", count: 10) + String(repeating: "令", count: 40), "", "…" + String(repeating: "令", count: 40), ""),
        ]
        for (name, before, after, pre, suf) in cases {
            var p = Cite.prefix(before), s = Cite.suffix(after)
            if name == "short" || name == "space" {
                p = p.trimmingCharacters(in: .whitespaces)
                s = s.trimmingCharacters(in: .whitespaces)
            }
            XCTAssertEqual(p, pre, name)
            XCTAssertEqual(s, suf, name)
        }
        let long = String(repeating: "a", count: 200) + " "
        let p = Cite.prefix(long)
        XCTAssertLessThanOrEqual(p.count, Cite.contextChars + 1)
        XCTAssertTrue(p.hasPrefix("…a"))
        XCTAssertTrue(Cite.suffix(" " + long).hasSuffix("a…"))
    }

    func testQuotingFindsTheContextInItsParagraph() {
        let shown = "Heading\nThree commits touched it. The one that matters raised the iOS deployment target to 17.0 and moved archiving to the macOS 15 runner. The other two only renamed jobs.\nNext"
        let c = Cite(quoting: " deployment target to 17.0\n", in: shown, messageId: "a0", threadId: "t1")!
        XCTAssertEqual(c.text, "deployment target to 17.0")
        XCTAssertEqual(c.prefix, "…it. The one that matters raised the iOS ")
        XCTAssertEqual(c.suffix, " and moved archiving to the macOS 15…")

        // Not found again: no context, still a cite.
        let lost = Cite(quoting: "elsewhere", in: shown, messageId: "a0", threadId: "t1")!
        XCTAssertEqual(lost.prefix + lost.suffix, "")
        XCTAssertNil(Cite(quoting: "  ", in: shown, messageId: "a0", threadId: "t1"))
        // A whole short paragraph: no context, no ellipses.
        let whole = Cite(quoting: "Next", in: shown, messageId: "a0", threadId: "t1")!
        XCTAssertEqual(whole.prefix + whole.suffix, "")
    }

    /// ThreadModel holds its app unowned: the test keeps it alive.
    private var app: AppModel?

    /// The thread's Quote makes a reply with the cite on it.
    func testBeginQuoteMakesACite() {
        let a0 = message("a0", role: .assistant)
        let shown = "Pick option B. It is cheaper."
        let app = AppModel()
        self.app = app
        let model = ThreadModel(threadId: "t1", app: app)
        model.beginQuote(a0, text: "option B", shown: shown)
        XCTAssertEqual(model.replying?.excerpt, "option B")
        XCTAssertEqual(model.replying?.cite?.prefix, "Pick ")
        XCTAssertEqual(model.replying?.cite?.suffix, ". It is cheaper.")
    }
}
