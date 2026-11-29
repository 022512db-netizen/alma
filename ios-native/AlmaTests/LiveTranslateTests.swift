import XCTest
@testable import Alma

/// The block cutting matches src/lib/liveTranslateChunks.ts on the shared
/// golden file: the Mac caches translations by block text, so a block cut
/// differently here would be paid for twice.
final class LiveTranslateTests: XCTestCase {
    func testGoldenBlocks() throws {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("src/lib/__fixtures__/live-translate-chunks.json")
        let cases = try XCTUnwrap(JSONValue.parse(String(contentsOf: url, encoding: .utf8))?.array)
        XCTAssertGreaterThan(cases.count, 10)
        for c in cases {
            let name = c["name"]?.string ?? "?"
            let got = LiveChunks.blocks(c["source"]?.string ?? "", streaming: c["streaming"]?.bool ?? false)
            let want = c["blocks"]?.array ?? []
            XCTAssertEqual(got.count, want.count, "\(name): \(got.map(\.text))")
            for (g, w) in zip(got, want) {
                XCTAssertEqual(g.text, w["text"]?.string, name)
                XCTAssertEqual(g.done, w["done"]?.bool, name)
                XCTAssertEqual(g.translate, w["translate"]?.bool, name)
            }
        }
    }

    func testTranslationTakesEachBlocksPlace() {
        let text = "First line.\n\n- item one\n- item two"
        let blocks = LiveChunks.blocks(text, streaming: false)
        let got = ["First line.": "第一行。", "- item two": "- 第二项"]
        XCTAssertEqual(LiveCompose.replacing(text, blocks: blocks, with: got), "第一行。\n\n- item one\n- 第二项")
    }
}
