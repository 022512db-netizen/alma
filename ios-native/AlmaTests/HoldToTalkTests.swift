import XCTest
@testable import Alma

/// How a press on the composer's field is read (HoldToTalk.swift).
final class HoldToTalkTests: XCTestCase {
    private let still = CGSize.zero

    func testAPressLetGoBeforeTheHoldBeganIsATap() {
        XCTAssertEqual(HoldToTalk.outcome(holding: false, heldFor: 0.1, translation: still), .tap)
        XCTAssertEqual(HoldToTalk.outcome(holding: false, heldFor: 0.1, translation: CGSize(width: 0, height: -200)), .tap,
                       "a quick flick up is still a tap")
    }

    func testAHoldUnderHalfASecondIsASlip() {
        XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 0.3, translation: still), .tooShort)
        XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 0.49, translation: still), .tooShort)
    }

    func testAHoldOfHalfASecondOrMoreSends() {
        XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 0.5, translation: still), .send)
        XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 12, translation: CGSize(width: 80, height: -20)), .send,
                       "drifting sideways or a little up still sends")
    }

    func testSlidingUpCancelsWhateverTheLength() {
        let up = CGSize(width: 0, height: -HoldToTalk.cancelDistance)
        XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 5, translation: up), .cancel)
        XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 0.4, translation: up), .cancel)
    }

    func testTheCancelZoneIsAboveTheFieldOnly() {
        XCTAssertTrue(HoldToTalk.inCancelZone(CGSize(width: 0, height: -61)))
        XCTAssertFalse(HoldToTalk.inCancelZone(CGSize(width: 0, height: -59)))
        XCTAssertFalse(HoldToTalk.inCancelZone(CGSize(width: 0, height: 200)), "sliding down doesn't cancel")
    }
}
