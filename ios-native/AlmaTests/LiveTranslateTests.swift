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

    func testRequestCarriesTheLanguages() {
        let body = LiveTranslator.request(["Hello there."], source: "en", target: "ja")
        XCTAssertEqual(body["source"]?.string, "en")
        XCTAssertEqual(body["target"]?.string, "ja")
        XCTAssertEqual(body["segments"]?.array?.compactMap(\.string), ["Hello there."])
    }

    func testSameLanguageIsOff() {
        XCTAssertTrue(LiveLang.same("zh-Hans", "zh-Hans"))
        XCTAssertFalse(LiveLang.same("auto", "zh-Hans"))
        XCTAssertFalse(LiveLang.same("en", "zh-Hans"))
        XCTAssertEqual(LiveLang.sources.first?.code, "auto")
        XCTAssertEqual(Set(LiveLang.sources.dropFirst().map(\.code)), Set(LiveLang.targets.map(\.code)))
    }

    @MainActor
    func testSkippedBlocksGetNoTranslation() {
        let lt = LiveTranslator.shared
        let texts = ["I traced the flicker.", "我先确认了一下。", "All tests pass."]
        lt.take(texts, translations: ["我追到了闪烁。", nil, "测试都过了。"], skipped: [false, true, false])
        XCTAssertTrue(lt.isSkipped("我先确认了一下。"))
        XCTAssertNil(lt.slot("我先确认了一下。").value)
        XCTAssertEqual(lt.slot("I traced the flicker.").value, "我追到了闪烁。")
        // A bilingual line holds only the translated blocks: no blank line for the skipped one.
        let text = texts.joined(separator: "\n\n")
        let blocks = LiveChunks.blocks(text, streaming: false)
        let got = ["I traced the flicker.": "我追到了闪烁。", "All tests pass.": "测试都过了。"]
        XCTAssertEqual(LiveCompose.joined(blocks: blocks, with: got), "我追到了闪烁。\n\n测试都过了。")
        XCTAssertEqual(LiveCompose.replacing(text, blocks: blocks, with: got), "我追到了闪烁。\n\n我先确认了一下。\n\n测试都过了。")
    }

    func testModelLine() {
        let own = LiveModelInfo(model: "p1:gpt-5-nano", from: "liveTranslation", label: "OpenAI:gpt-5-nano")
        XCTAssertEqual(own.line, String(localized: "Using \("OpenAI:gpt-5-nano"), from \(String(localized: "the live translation model"))"))
        XCTAssertTrue(own.line.contains("OpenAI:gpt-5-nano"))
        let tool = LiveModelInfo(JSONValue.parse(#"{"model":"m:x","from":"toolModel","label":"magpie:x"}"#))
        XCTAssertTrue(tool.line.contains("magpie:x"))
        XCTAssertTrue(tool.line.contains(String(localized: "the tool model")))
        XCTAssertEqual(LiveModelInfo(model: nil, from: nil, label: nil).line, String(localized: "No model to translate with: set a tool model"))
    }
}
