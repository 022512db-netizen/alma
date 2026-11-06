import XCTest
@testable import Alma

/// A path that doesn't fit gives up whole leading folders, keeping its
/// anchor and its end: never a cut through the middle of a name.
final class PathTailTests: XCTestCase {
    func testHomePathKeepsTildeAndTail() {
        XCTAssertEqual(PathTail.candidates("~/workspace/projects/alma"),
                       ["~/workspace/projects/alma", "~/…/projects/alma", "~/…/alma"])
    }

    func testAbsoluteAndRelative() {
        XCTAssertEqual(PathTail.candidates("/opt/src/app/"), ["/opt/src/app", "/…/src/app", "/…/app"])
        XCTAssertEqual(PathTail.candidates("src/components/ui"), ["src/components/ui", "…/components/ui", "…/ui"])
    }

    func testShortPathsHaveOneForm() {
        XCTAssertEqual(PathTail.candidates("~/alma"), ["~/alma"])
        XCTAssertEqual(PathTail.candidates("~"), ["~"])
        XCTAssertEqual(PathTail.candidates("/"), ["/"])
        XCTAssertEqual(PathTail.candidates("src"), ["src"])
    }
}
