import XCTest
@testable import Alma

/// How a press on the composer's microphone is read (HoldToTalk.swift).
final class HoldToTalkTests: XCTestCase {
    private let still = CGSize.zero

    func testAPressLetGoBeforeTheHoldBeganIsATap() {
        XCTAssertEqual(HoldToTalk.outcome(holding: false, heldFor: 0.1, translation: still), .tap)
        XCTAssertEqual(HoldToTalk.outcome(holding: false, heldFor: 0.1, translation: CGSize(width: 0, height: -200)), .tap,
                       "a quick flick up is still a tap")
    }

    func testAHoldUnderASecondIsASlip() {
        XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 0.3, translation: still), .tooShort)
        XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 0.99, translation: still), .tooShort)
    }

    func testAHoldOfASecondOrMoreSends() {
        XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 1, translation: still), .send)
        XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 12, translation: CGSize(width: 80, height: -20)), .send,
                       "drifting sideways or a little up still sends")
    }

    func testSlidingUpCancelsWhateverTheLength() {
        let up = CGSize(width: 0, height: -HoldToTalk.cancelDistance)
        XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 5, translation: up), .cancel)
        XCTAssertEqual(HoldToTalk.outcome(holding: true, heldFor: 0.4, translation: up), .cancel)
    }

    func testTheCancelZoneIsAboveTheButtonOnly() {
        XCTAssertTrue(HoldToTalk.inCancelZone(CGSize(width: 0, height: -61)))
        XCTAssertFalse(HoldToTalk.inCancelZone(CGSize(width: 0, height: -59)))
        XCTAssertFalse(HoldToTalk.inCancelZone(CGSize(width: 0, height: 200)), "sliding down doesn't cancel")
    }
}
