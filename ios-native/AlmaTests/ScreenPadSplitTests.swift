import XCTest
@testable import Alma

/// Mouse mode upright: the picture at the top, a trackpad below it down to
/// the keys (Discord: 羡鱼).
final class ScreenPadSplitTests: XCTestCase {
    func testUprightPhoneGetsThePictureOnTopAndAPadBelow() throws {
        // iPhone 17 Pro upright, a 16:10 Mac, the bar ending at 104, keys at 760.
        let s = try XCTUnwrap(ScreenPadSplit.make(width: 402, aspect: 1.6, top: 104, bottom: 760))
        XCTAssertEqual(s.picture, CGRect(x: 0, y: 104, width: 402, height: 251))
        XCTAssertEqual(s.pad.minY, 104 + 251 + 12)
        XCTAssertEqual(s.pad.maxY, 760 - 12)
        XCTAssertEqual(s.pad.minX, 12)
        XCTAssertEqual(s.pad.width, 402 - 24)
    }

    func testNoPadWhenTheRoomBelowIsTooShort() {
        // Sideways, or the keys taking most of the room: the picture stays the trackpad.
        XCTAssertNil(ScreenPadSplit.make(width: 874, aspect: 1.6, top: 50, bottom: 400))
        XCTAssertNil(ScreenPadSplit.make(width: 402, aspect: 1.6, top: 104, bottom: 104 + 251 + 12 + 139 + 12))
        XCTAssertNotNil(ScreenPadSplit.make(width: 402, aspect: 1.6, top: 104, bottom: 104 + 251 + 12 + 140 + 12))
    }

    func testNoPadWithoutAShape() {
        XCTAssertNil(ScreenPadSplit.make(width: 402, aspect: 0, top: 104, bottom: 760))
        XCTAssertNil(ScreenPadSplit.make(width: 0, aspect: 1.6, top: 104, bottom: 760))
    }
}
