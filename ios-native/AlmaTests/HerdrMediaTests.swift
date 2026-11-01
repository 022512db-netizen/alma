import XCTest
@testable import Alma

/// Image paths in agent text, shown as the pictures they name.
final class HerdrMediaTests: XCTestCase {
    func testFindsAPathAfterCJKPunctuationAndStopsAtIt() {
        XCTAssertEqual(HerdrMedia.imagePaths(in: "- 全开：/private/tmp/a-b/wide-top.png\n- 半开：/tmp/book.png。"), ["/private/tmp/a-b/wide-top.png", "/tmp/book.png"])
        XCTAssertEqual(HerdrMedia.imagePaths(in: "截图在 `/tmp/a.png`，和 ~/Desktop/b.JPG"), ["/tmp/a.png", "~/Desktop/b.JPG"])
        XCTAssertEqual(HerdrMedia.imagePaths(in: "(/tmp/x.webp)"), ["/tmp/x.webp"])
    }

    func testLeavesURLsWordsAndOtherFilesAlone() {
        XCTAssertEqual(HerdrMedia.imagePaths(in: "https://example.com/a.png and src/b.png and /tmp/a.png.bak and /tmp/notes.txt"), [])
    }
}
