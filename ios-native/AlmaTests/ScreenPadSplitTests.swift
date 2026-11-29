import XCTest
@testable import Alma

/// Mouse mode upright: the picture at the top, a trackpad below it down to
/// the keys (Discord: 羡鱼).
final class ScreenPadSplitTests: XCTestCase {
    func testUprightPhoneGetsThePictureOnTopAndAPadBelow() throws {
        // iPhone 17 Pro upright, a 16:10 Mac, the bar ending at 104, keys at 760.
        let s = try XCTUnwrap(ScreenPadSplit.make(width: 402, aspect: 1.6, top: 104, bottom: 760))
        XCTAssertEqual(s.picture, CGRect(x: 0, y: 104, width: 402, height: 251))
        XCTAssertEqual(s.pad?.minY, 104 + 251 + 12)
        XCTAssertEqual(s.pad?.maxY, 760 - 12)
        XCTAssertEqual(s.pad?.minX, 12)
        XCTAssertEqual(s.pad?.width, 402 - 24)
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

    func testFittingThePhoneThePictureTakesThePageDownToTheLeastPad() throws {
        // Its height is the Mac's display to come, not the Mac's shape now.
        let s = try XCTUnwrap(ScreenPadSplit.fitted(width: 402, top: 104, bottom: 760, steadyBottom: 760))
        XCTAssertEqual(s.picture, CGRect(x: 0, y: 104, width: 402, height: 760 - 12 - 140 - 12 - 104))
        XCTAssertEqual(s.pad?.height, ScreenPadSplit.minPad)
        XCTAssertEqual(s.pad?.minY, s.picture.maxY + ScreenPadSplit.gap)
    }

    func testFittingTheKeyboardCoversThePadNotThePicture() throws {
        let flat = try XCTUnwrap(ScreenPadSplit.fitted(width: 402, top: 104, bottom: 760, steadyBottom: 760))
        let typing = try XCTUnwrap(ScreenPadSplit.fitted(width: 402, top: 104, bottom: 420, steadyBottom: 760))
        XCTAssertEqual(typing.picture, flat.picture)
        XCTAssertNil(typing.pad)
    }

    /// The Duo's keys bar over a pad laid out to the bar-less bottom left a
    /// strip 6 points tall (photo, 2026-11-29): a pad is its least height
    /// or not there, whatever the keyboard leaves of it.
    func testFittingNeverASliverOfAPad() throws {
        for bottom in stride(from: CGFloat(300), through: 760, by: 1) {
            let s = try XCTUnwrap(ScreenPadSplit.fitted(width: 466, top: 104, bottom: bottom, steadyBottom: 760))
            XCTAssertEqual(s.picture.height, 760 - 12 - 140 - 12 - 104)
            if let pad = s.pad { XCTAssertGreaterThanOrEqual(pad.height, ScreenPadSplit.minPad) }
        }
    }

    func testFittingNoSplitWithoutRoom() {
        XCTAssertNil(ScreenPadSplit.fitted(width: 402, top: 104, bottom: 300, steadyBottom: 300))
        XCTAssertNil(ScreenPadSplit.fitted(width: 20, top: 104, bottom: 760, steadyBottom: 760))
    }
}
