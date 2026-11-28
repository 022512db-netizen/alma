import XCTest
@testable import Alma

/// "Fit to phone screen": what the phone tells the Mac, and when.
final class ScreenPhoneFitTests: XCTestCase {
    private let phone = CGSize(width: 393, height: 852)

    func testTurnedOnAsksOnceForTheStageShape() {
        var f = ScreenPhoneFit()
        // The stage isn't laid out yet: nothing to ask for.
        XCTAssertNil(f.ask(on: true, offered: true))
        f.canvas = phone
        XCTAssertEqual(f.ask(on: true, offered: true), .some(phone))
        // Every status after it: asked already.
        XCTAssertNil(f.ask(on: true, offered: true))
        XCTAssertNil(f.ask(on: true, offered: true))
    }

    func testTurnedOffSaysSoOnceAndNeverIfItWasNeverOn() {
        var f = ScreenPhoneFit(canvas: phone)
        // The Mac starts off: a phone with it off says nothing.
        XCTAssertNil(f.ask(on: false, offered: true))
        XCTAssertEqual(f.ask(on: true, offered: true), .some(phone))
        XCTAssertEqual(f.ask(on: false, offered: true), .some(nil))
        XCTAssertNil(f.ask(on: false, offered: true))
    }

    func testTurningTheStageReshapes() {
        var f = ScreenPhoneFit(canvas: phone)
        _ = f.ask(on: true, offered: true)
        f.canvas = CGSize(width: 852, height: 393)
        XCTAssertEqual(f.ask(on: true, offered: true), .some(CGSize(width: 852, height: 393)))
    }

    func testANewSocketAsksAgain() {
        var f = ScreenPhoneFit(canvas: phone)
        _ = f.ask(on: true, offered: true)
        f.sent = nil // reconnected: the Mac took the display away when the old socket went
        XCTAssertEqual(f.ask(on: true, offered: true), .some(phone))
    }

    func testAMacThatCantIsNeverAsked() {
        var f = ScreenPhoneFit(canvas: phone)
        XCTAssertNil(f.ask(on: true, offered: false))
        XCTAssertNil(f.sent)
    }

    func testFallbackReasonsInThePhonesWords() {
        XCTAssertNotEqual(ScreenLiveModel.phoneDisplayReason("Another phone is showing its own display"), "Another phone is showing its own display")
        // (In the simulator's language: compare with the table, not English.)
        XCTAssertEqual(ScreenLiveModel.phoneDisplayReason("unsupported: this Mac can't make a virtual display"),
                       String(localized: "This computer can't make a display at the phone's shape. It needs a Mac with the latest Alma."))
        XCTAssertTrue(ScreenLiveModel.phoneDisplayReason("display 7: CGVirtualDisplay failed").contains("CGVirtualDisplay failed"))
        // The helper gave up: something keeps making the display the main one.
        // (And an older Mac's refusal beside another app's virtual display.)
        XCTAssertEqual(ScreenLiveModel.phoneDisplayReason("this Mac keeps making the phone's display its main one: put back beside the main display 3 times, undone each time (another app, such as a remote-desktop tool, rearranges the displays); the Mac's own display is shown"),
                       String(localized: "Something on the Mac kept making the phone's display its main one (a remote-desktop app, perhaps). Alma put it back 3 times, then stopped, so the Mac's own display is shown."))
        XCTAssertEqual(ScreenLiveModel.phoneDisplayReason("this Mac's screen is another app's virtual display (a remote-desktop tool's, perhaps); a display of Alma's beside it can make that app drop it"),
                       String(localized: "The Mac's Alma is too old to put the display beside another app's virtual display (a remote-desktop app's). Update Alma on the Mac."))
    }

    func testTheOldShapeHoldsUntilAFrameOfTheNewOne() {
        let mac = CGSize(width: 1512, height: 982), vd = CGSize(width: 786, height: 1704)
        XCTAssertTrue(ScreenPhoneFit.reshapes(from: mac, to: vd))
        XCTAssertFalse(ScreenPhoneFit.reshapes(from: mac, to: mac))
        XCTAssertFalse(ScreenPhoneFit.reshapes(from: .zero, to: vd))
        // The old display's frames still arriving don't end it; the new one's do (even pixels).
        XCTAssertFalse(ScreenPhoneFit.drawn(CGSize(width: 3024, height: 1964), fits: vd))
        XCTAssertTrue(ScreenPhoneFit.drawn(CGSize(width: 1572, height: 3408), fits: vd))
        XCTAssertTrue(ScreenPhoneFit.drawn(CGSize(width: 786, height: 1702), fits: vd))
    }
}
