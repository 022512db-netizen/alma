import XCTest
import UIKit
@testable import Alma

/// Where the reconnecting note sits under the page's top chrome.
@MainActor
final class TopChromeTests: XCTestCase {
    /// An iPhone 17 Pro in portrait.
    private let phone = CGRect(x: 0, y: 0, width: 402, height: 874)
    private let phoneInsets = UIEdgeInsets(top: 62, left: 0, bottom: 34, right: 0)

    func testAPageHeaderWinsOverAnyBarAndCentresTheNote() {
        // Personal home: its own header (search, Alma, Chat | Routines),
        // and a stray bar whose "title" sits off to the right.
        let header = CGRect(x: 0, y: 62, width: 402, height: 110)
        let bar = CGRect(x: 0, y: 62, width: 402, height: 54)
        let title = CGRect(x: 230, y: 70, width: 60, height: 30)
        let p = TopChrome.placement(header: header, bar: bar, title: title, window: phone, insets: phoneInsets)
        XCTAssertEqual(p, .init(gap: 110, shift: 0))
    }

    func testNoChromeIsCentredJustUnderTheSafeArea() {
        let p = TopChrome.placement(header: nil, bar: nil, title: nil, window: phone, insets: phoneInsets)
        XCTAssertEqual(p, .init(gap: 0, shift: 0))
    }

    func testABarWithoutATitleCentresTheNote() {
        let bar = CGRect(x: 0, y: 62, width: 402, height: 54)
        let p = TopChrome.placement(header: nil, bar: bar, title: nil, window: phone, insets: phoneInsets)
        XCTAssertEqual(p, .init(gap: 54, shift: 0))
    }

    func testDuoOuterDisplayCentresUnderTheTitleBesideTheVerticalStatusBar() {
        // A status bar down the left edge: the safe area starts at 44, the
        // bar's title is centred in the bar, 10pt right of its middle.
        let window = CGRect(x: 0, y: 0, width: 420, height: 900)
        let insets = UIEdgeInsets(top: 0, left: 44, bottom: 0, right: 0)
        let bar = CGRect(x: 44, y: 0, width: 376, height: 50)
        let title = CGRect(x: 202, y: 10, width: 60, height: 30)
        let p = TopChrome.placement(header: nil, bar: bar, title: title, window: window, insets: insets)
        XCTAssertEqual(p, .init(gap: 50, shift: 0))
        let off = CGRect(x: 212, y: 10, width: 60, height: 30)
        XCTAssertEqual(TopChrome.placement(header: nil, bar: bar, title: off, window: window, insets: insets).shift, 10)
    }

    func testTheShiftNeverPutsTheNoteFarFromTheMiddle() {
        let bar = CGRect(x: 0, y: 62, width: 402, height: 54)
        let title = CGRect(x: 330, y: 70, width: 60, height: 30)
        let p = TopChrome.placement(header: nil, bar: bar, title: title, window: phone, insets: phoneInsets)
        XCTAssertEqual(p.shift, (402.0 / 8))
    }

    func testAHeaderInASplitViewsDetailColumnCentresOnIt() {
        // An iPad: the list column on the left, home's header in the detail.
        let window = CGRect(x: 0, y: 0, width: 1180, height: 820)
        let insets = UIEdgeInsets(top: 24, left: 0, bottom: 20, right: 0)
        let header = CGRect(x: 820, y: 24, width: 360, height: 100)
        let p = TopChrome.placement(header: header, bar: nil, title: nil, window: window, insets: insets)
        XCTAssertEqual(p, .init(gap: 100, shift: (1180.0 / 8)))
    }
}
