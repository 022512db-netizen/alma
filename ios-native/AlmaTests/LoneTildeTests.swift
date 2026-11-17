import XCTest
@testable import Alma

/// Select Text shows a message's tildes as typed: a lone `~` is not
/// strikethrough syntax there (after T3Code #35859).
@MainActor
final class LoneTildeTests: XCTestCase {
    func testHomePathsKeepTheirTildes() {
        let s = "Install as ~/a/x, then read (~/a/guide.md)."
        XCTAssertEqual(SelectableText.styled(s).string, s)
    }

    func testDoubleTildesAndCodeAreLeftAlone() {
        XCTAssertEqual(SelectableText.keepLoneTildes("~~gone~~"), "~~gone~~")
        XCTAssertEqual(SelectableText.keepLoneTildes("`~/a` and ~b"), "`~/a` and \\~b")
        XCTAssertEqual(SelectableText.keepLoneTildes("already \\~ escaped"), "already \\~ escaped")
        XCTAssertEqual(SelectableText.styled("run `cd ~/a` now").string, "run cd ~/a now")
    }
}
