import XCTest
@testable import Alma

/// A quote in an agent's chat goes as a markdown blockquote on top of the
/// message (the desktop sends the same), and is read back from that text.
@MainActor
final class HerdrQuoteTests: XCTestCase {
    private func item(_ id: String, _ kind: HerdrChatItem.Kind, _ text: String) -> HerdrChatItem {
        HerdrChatItem(["id": .string(id), "kind": .string(kind.rawValue), "text": .string(text)])!
    }

    func testComposeWritesABlockquoteThenTheMessage() {
        XCTAssertEqual(HerdrQuote.compose("only an iOS 15 slice", message: "Why?"), "> only an iOS 15 slice\n\nWhy?")
        // Each line quoted, an empty one as a bare ">", the edges trimmed.
        XCTAssertEqual(HerdrQuote.compose("\n first\n\nsecond  \n", message: "  ok \n"), "> first\n>\n> second\n\nok")
        XCTAssertEqual(HerdrQuote.compose("just this", message: ""), "> just this")
    }

    func testSplitReadsItBack() {
        let sent = HerdrQuote.compose("first\n\nsecond", message: "Why?\n> not a quote")
        let s = HerdrQuote.split(sent)
        XCTAssertEqual(s?.quote, "first\n\nsecond")
        XCTAssertEqual(s?.rest, "Why?\n> not a quote")
        // ">" with no space, CRLF, a quote alone.
        XCTAssertEqual(HerdrQuote.split(">a\r\n>b\r\n\r\nc")?.quote, "a\nb")
        XCTAssertEqual(HerdrQuote.split("> alone")?.rest, "")
        // Not a quote: text first, or an empty one.
        XCTAssertNil(HerdrQuote.split("Hi\n> later"))
        XCTAssertNil(HerdrQuote.split(">\n>\n\nHi"))
    }

    func testQuoteFindsItsSourceFromTheTextAlone() {
        let items = [
            item("a1", .assistant, "The vendored **SQLite** framework only has an iOS 15 slice, so the linker skips it."),
            item("u1", .user, "Thanks."),
            item("a2", .assistant, "Rebuilt, and `project.yml` points at it."),
            item("u2", .user, "> only has an iOS 15 slice, so the linker\n\nWhy?"),
            item("u3", .user, "> project.yml points at it\n\nGood."),
            item("u4", .user, "> something nobody wrote\n\nHm?"),
            item("u5", .user, "No quote here."),
            // Quoting a message that comes later is no source.
            item("u6", .user, "> later words\n\nx"),
            item("a3", .assistant, "later words"),
        ]
        let cites = HerdrQuote.cites(in: items, paneID: "p1")
        XCTAssertEqual(Set(cites.keys), ["u2", "u3", "u4", "u6"])
        // Markdown read as shown: the bold is plain text, the context its paragraph.
        XCTAssertEqual(cites["u2"]?.messageId, "a1")
        XCTAssertEqual(cites["u2"]?.prefix, "The vendored SQLite framework ")
        XCTAssertEqual(cites["u2"]?.suffix, " skips it.")
        XCTAssertEqual(cites["u2"]?.threadId, "p1")
        XCTAssertEqual(cites["u3"]?.messageId, "a2")
        XCTAssertEqual(cites["u4"]?.messageId, "", "no source: a plain card, no jump")
        XCTAssertEqual(cites["u4"]?.text, "something nobody wrote")
        XCTAssertEqual(cites["u6"]?.messageId, "")
        // The latest earlier answer holding it wins.
        let twice = [item("a1", .assistant, "We run it again."), item("a2", .assistant, "Then run it again."), item("u1", .user, "> run it again\n\nok")]
        XCTAssertEqual(HerdrQuote.cites(in: twice, paneID: "p1")["u1"]?.messageId, "a2")
    }

    /// What the composer sends reads back as the cite it showed.
    func testRoundTrip() {
        let answer = item("a1", .assistant, "Ship it. Then test, and ship it again.")
        let shown = HerdrQuote.shown(answer.text!)
        let picked = Cite(quoting: "ship it", in: shown, selected: (shown as NSString).range(of: "ship it", options: .backwards), messageId: "a1", threadId: "p1")!
        let sent = item("u1", .user, HerdrQuote.compose(picked.text, message: "Both?"))
        let back = HerdrQuote.cites(in: [answer, sent], paneID: "p1")["u1"]
        XCTAssertEqual(back?.messageId, "a1")
        XCTAssertEqual(back?.text, "ship it")
        XCTAssertTrue(back.map { CiteMark.marks($0, inMarkdown: answer.text!) || ProcessInfo.processInfo.operatingSystemVersion.majorVersion < 18 } ?? false)
    }
}
