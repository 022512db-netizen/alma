import XCTest
@testable import Alma

/// The remote screen's picture as the keyboard comes up: it keeps its
/// size, and rises into the band above it before the keyboard covers it.
final class ScreenStageLayoutTests: XCTestCase {
    /// An iPad sheet (Discord: Crispin): a 16:10 desktop in a 540×620 room
    /// is 337.5 tall in the middle, 141 below the top. The keyboard leaves
    /// 300 of the room: the picture used to stay at 141, under the
    /// keyboard, and the sheet showed the black band above it.
    func testPictureRisesAboveTheKeyboardInsteadOfHidingUnderIt() {
        let steady = CGSize(width: 540, height: 620)
        let l = ScreenStage.layout(16 / 10, room: CGSize(width: 540, height: 300), steady: steady, scale: 1)
        XCTAssertEqual(l.fit.width, 540, accuracy: 0.01)
        XCTAssertEqual(l.fit.height, 337.5, accuracy: 0.01)
        XCTAssertEqual(l.room, steady)
        // Up by what the keyboard would hide, never past the top.
        XCTAssertGreaterThanOrEqual(l.top, 0)
        XCTAssertEqual(l.covered, max(0, l.top + l.viewport.height - 300), accuracy: 0.01)
        XCTAssertLessThan(l.covered, l.viewport.height, "some of the picture stays above the keyboard")
        XCTAssertEqual(l.top, 0, accuracy: 0.01)
        XCTAssertEqual(l.covered, 37.5, accuracy: 0.01)
    }

    func testPictureMovesOnlyAsFarAsTheKeyboardReaches() {
        // A tall phone room: the picture in the middle, 260 above it. A
        // keyboard over the bottom third rises it 60, not to the top.
        let steady = CGSize(width: 390, height: 763)
        let fit = ScreenStage.fit(16 / 10, in: steady)
        let middle = (763 - fit.height) / 2
        let room = CGSize(width: 390, height: middle + fit.height - 60)
        let l = ScreenStage.layout(16 / 10, room: room, steady: steady, scale: 1)
        XCTAssertEqual(l.lift, 60, accuracy: 0.01)
        XCTAssertEqual(l.covered, 0, accuracy: 0.01)
    }

    func testNoKeyboardNoLift() {
        let room = CGSize(width: 540, height: 620)
        let l = ScreenStage.layout(16 / 10, room: room, steady: room, scale: 1)
        XCTAssertEqual(l.lift, 0)
        XCTAssertEqual(l.covered, 0)
        XCTAssertEqual(l.top, (620 - l.viewport.height) / 2, accuracy: 0.01)
    }

    func testZoomedToTheRoomHasNoBandToRiseInto() {
        let steady = CGSize(width: 390, height: 763)
        let l = ScreenStage.layout(16 / 10, room: CGSize(width: 390, height: 450), steady: steady, scale: 4)
        XCTAssertEqual(l.lift, 0)
        XCTAssertEqual(l.covered, 763 - 450, accuracy: 0.01)
    }
}
