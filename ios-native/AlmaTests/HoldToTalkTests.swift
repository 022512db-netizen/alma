import XCTest
@testable import Alma

/// How a press on the composer's field is read (HoldToTalk.swift).
final class HoldToTalkTests: XCTestCase {
    private let still = CGSize.zero
    /// The card's two capsules, as drawn on an iPhone 17 Pro Max.
    private let cancel = CGRect(x: 300, y: 600, width: 56, height: 30)
    private let edit = CGRect(x: 362, y: 600, width: 56, height: 30)

    private func aim(_ x: CGFloat, _ y: CGFloat, up: CGFloat = 200) -> HoldToTalk.Aim {
        HoldToTalk.aim(at: CGPoint(x: x, y: y), translation: CGSize(width: 0, height: -up), cancel: cancel, edit: edit)
    }

    func testAPressLetGoBeforeTheHoldBeganIsATap() {
        XCTAssertEqual(HoldToTalk.outcome(holding: false, heldFor: 0.1, aim: .none), .tap)
        XCTAssertEqual(HoldToTalk.outcome(holding: false, heldFor: 0.1, aim: .slideCancel), .tap,
                       "a quick flick up is still a tap")
    }

    func testAHoldUnderHalfASecondIsASlip() {
        XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 0.3, aim: .none), .tooShort)
        XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 0.49, aim: .editButton), .tooShort)
    }

    func testAHoldOfHalfASecondOrMoreSends() {
        XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 0.5, aim: .none), .send)
    }

    func testCancelWhateverTheLength() {
        for a in [HoldToTalk.Aim.slideCancel, .cancelButton] {
            XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 5, aim: a), .cancel)
            XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 0.4, aim: a), .cancel)
        }
    }

    func testLetGoOnEditEdits() {
        XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 3, aim: .editButton), .edit)
    }

    func testTheCancelZoneIsAboveTheFieldOnly() {
        XCTAssertTrue(HoldToTalk.inCancelZone(CGSize(width: 0, height: -61)))
        XCTAssertFalse(HoldToTalk.inCancelZone(CGSize(width: 0, height: -59)))
        XCTAssertFalse(HoldToTalk.inCancelZone(CGSize(width: 0, height: 200)), "sliding down doesn't cancel")
    }

    func testTheButtonsWinOverTheSlideUp() {
        XCTAssertEqual(aim(cancel.midX, cancel.midY), .cancelButton)
        XCTAssertEqual(aim(edit.midX, edit.midY), .editButton)
        XCTAssertEqual(aim(100, 500), .slideCancel, "up, but off the buttons")
        XCTAssertEqual(aim(100, 800, up: 20), .none)
        XCTAssertEqual(HoldToTalk.aim(at: CGPoint(x: edit.midX, y: edit.midY), translation: still, cancel: .null, edit: .null), .none,
                       "no card, no buttons")
    }

    func testTheButtonsAreAFingerWideAndMore() {
        let area = HoldToTalk.hitArea(cancel)
        XCTAssertGreaterThanOrEqual(area.height, HoldToTalk.minimumTarget + 2 * HoldToTalk.targetSlop)
        XCTAssertGreaterThanOrEqual(area.width, HoldToTalk.minimumTarget)
        XCTAssertEqual(aim(cancel.midX, cancel.minY - 14), .cancelButton, "just above the capsule, under the finger's pad")
        XCTAssertEqual(aim(edit.maxX + 6, edit.maxY + 14), .editButton)
        // Between the two, the nearer one.
        XCTAssertEqual(aim(cancel.maxX + 2, cancel.midY), .cancelButton)
        XCTAssertEqual(aim(edit.minX - 2, edit.midY), .editButton)
    }
}
