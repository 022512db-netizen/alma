import XCTest
@testable import Alma

/// The laptop layout of the computer screen (iPhone Duo half folded): when
/// it comes on, where the page is cut, and what the keys send.
final class ScreenLaptopTests: XCTestCase {
    private let portrait = CGSize(width: 669, height: 951)
    private let across = CGRect(x: 0, y: 440, width: 669, height: 30)
    private let down = CGRect(x: 320, y: 0, width: 30, height: 951)

    func testHalfOpenWithHingeAcrossIsTheLaptop() {
        XCTAssertTrue(ScreenLaptopPosture.isLaptop(hinge: .partiallyOpen, divisions: [across], size: portrait))
    }

    func testHingeRunningDownIsTheBookNotTheLaptop() {
        XCTAssertFalse(ScreenLaptopPosture.isLaptop(hinge: .partiallyOpen, divisions: [down], size: portrait))
    }

    func testFlatClosedOrNoHingeIsNotTheLaptop() {
        for hinge: ScreenLaptopPosture.Hinge? in [.fullyOpen, .closed, .unknown, nil] {
            XCTAssertFalse(ScreenLaptopPosture.isLaptop(hinge: hinge, divisions: [across], size: portrait), "\(String(describing: hinge))")
        }
    }

    func testWithoutARegionTheScreensShapeSaysWhichWayTheHingeRuns() {
        XCTAssertTrue(ScreenLaptopPosture.isLaptop(hinge: .partiallyOpen, divisions: [], size: portrait))
        XCTAssertFalse(ScreenLaptopPosture.isLaptop(hinge: .partiallyOpen, divisions: [],
                                                    size: CGSize(width: 951, height: 669)))
    }

    func testSplitLeavesTheHingeEmpty() {
        let s = ScreenLaptopSplit.make(height: 951, divisions: [across], middle: nil)
        XCTAssertEqual(s, ScreenLaptopSplit(top: 440, gap: 30, bottom: 481))
    }

    func testSplitWithoutAHingeCutsAtTheScreensMiddle() {
        let s = ScreenLaptopSplit.make(height: 900, divisions: [], middle: 430)
        XCTAssertEqual(s.top + s.gap + s.bottom, 900)
        XCTAssertEqual(s.top + s.gap / 2, 430, accuracy: 1)
        // A vertical region (not a laptop hinge) is no cut either.
        XCTAssertEqual(ScreenLaptopSplit.make(height: 900, divisions: [down], middle: 430), s)
        // A middle far off (a short page) still leaves both halves room.
        XCTAssertGreaterThanOrEqual(ScreenLaptopSplit.make(height: 900, divisions: [], middle: 50).top, 900 * 0.3 - ScreenLaptopSplit.seam)
    }

    func testEveryRowIsAsWideAsTheKeyboard() {
        for row in ScreenLaptopKeys.rows {
            XCTAssertEqual(ScreenLaptopKeys.units(row), ScreenLaptopKeys.rowUnits, "\(row.map(\.id))")
        }
    }

    func testKeyIDsAreUnique() {
        let ids = ScreenLaptopKeys.rows.flatMap { $0.map(\.id) }
            + [ScreenLaptopKeys.left, ScreenLaptopKeys.up, ScreenLaptopKeys.down, ScreenLaptopKeys.right].map(\.id)
        XCTAssertEqual(Set(ids).count, ids.count)
    }

    private func key(_ id: String) -> ScreenLaptopKey {
        let all = ScreenLaptopKeys.rows.flatMap { $0 }
            + [ScreenLaptopKeys.left, ScreenLaptopKeys.up, ScreenLaptopKeys.down, ScreenLaptopKeys.right]
        return all.first { $0.id == id }!
    }

    func testKeysSendTheHelpersNames() {
        XCTAssertEqual(key("q").name(fn: false), "q")
        XCTAssertEqual(key("1").name(fn: false), "1")
        XCTAssertEqual(key("esc").name(fn: false), "Escape")
        XCTAssertEqual(key("tab").name(fn: false), "Tab")
        XCTAssertEqual(key("return").name(fn: false), "Enter")
        XCTAssertEqual(key("backspace").name(fn: false), "Backspace")
        XCTAssertEqual(key("space").name(fn: false), "space")
        XCTAssertEqual(key("up").name(fn: false), "up")
        XCTAssertNil(key("shift").name(fn: false))
        XCTAssertNil(key("cmd.r").name(fn: false))
        XCTAssertNil(key("fn").name(fn: false))
    }

    func testFnTurnsTheNumberRowIntoFunctionKeys() {
        let fs = ["1", "2", "3", "4", "5", "6", "7", "8", "9", "0", "-", "="].map { key($0).name(fn: true) }
        XCTAssertEqual(fs, (1...12).map { "f\($0)" })
        XCTAssertEqual(key("1").caption(fn: true, shift: false), "F1")
        XCTAssertEqual(key("backspace").name(fn: true), "forwarddelete")
        XCTAssertEqual(key("left").name(fn: true), "home")
        XCTAssertEqual(key("right").name(fn: true), "end")
        XCTAssertEqual(key("up").name(fn: true), "pageup")
        XCTAssertEqual(key("down").name(fn: true), "pagedown")
        // The arrows read what they send with fn, the delete key keeps a symbol.
        XCTAssertNil(key("left").glyph(fn: true))
        XCTAssertEqual(key("left").caption(fn: true, shift: false), "home")
        XCTAssertEqual(key("left").glyph(fn: false), "arrowtriangle.left.fill")
        XCTAssertEqual(key("backspace").glyph(fn: true), "delete.right")
        // Letters do not change.
        XCTAssertEqual(key("q").name(fn: true), "q")
    }

    func testShiftShowsTheShiftedCharacterAndSendsShiftKey() {
        XCTAssertEqual(key("1").caption(fn: false, shift: false), "1")
        XCTAssertEqual(key("1").caption(fn: false, shift: true), "!")
        XCTAssertEqual(key("'").caption(fn: false, shift: true), "\"")
        XCTAssertEqual(key("q").caption(fn: false, shift: false), "Q")
        // The bar's modifiers join the key as the hardware keyboard's do.
        XCTAssertEqual(RemoteKeyMap.join(key("1").name(fn: false)!, adding: [.shift]), "shift+1")
        XCTAssertEqual(RemoteKeyMap.join(key("left").name(fn: false)!, adding: [.cmd, .shift]), "cmd+shift+left")
    }

    func testModifiersLatchLikeTheBar() {
        var m = ScreenModifiers()
        m.tap(.shift)
        XCTAssertEqual(m.hold(.shift), .once)
        m.consume()
        XCTAssertNil(m.hold(.shift))
        m.tap(.cmd); m.tap(.cmd)
        m.consume()
        XCTAssertEqual(m.hold(.cmd), .locked)
    }

    func testDuoHalfGetsKeysAndATrackpad() {
        let m = ScreenLaptopMetrics(size: CGSize(width: 669, height: 450))
        XCTAssertNotNil(m.trackpad)
        XCTAssertGreaterThanOrEqual(m.keyHeight, 30)
        XCTAssertEqual(m.width(ScreenLaptopKeys.rowUnits), m.keyboardWidth, accuracy: 0.01)
        let used = m.top + m.keyHeight * 5 + m.spacing * 4 + m.gap + (m.trackpad?.height ?? 0)
        XCTAssertLessThanOrEqual(used, 450)
    }

    /// Half folded, the page's bar goes beside the trackpad, off the lid;
    /// a half too narrow for it (a phone's, forced on) keeps it on top.
    func testDuoHalfHoldsTheBarBesideTheTrackpad() throws {
        // A Duo's half under the hinge (466 wide, its home indicator off).
        for size in [CGSize(width: 382, height: 310), CGSize(width: 466, height: 310), CGSize(width: 669, height: 450), CGSize(width: 1366, height: 500)] {
            let m = ScreenLaptopMetrics(size: size)
            let pad = try XCTUnwrap(m.trackpad, "\(size)")
            XCTAssertTrue(m.holdsBar, "\(size): side \(m.padSide)")
            XCTAssertLessThanOrEqual(2 * (m.padSide + m.gap) + pad.width, m.keyboardWidth + 0.5)
        }
        XCTAssertFalse(ScreenLaptopMetrics(size: CGSize(width: 852, height: 170)).holdsBar)
    }

    func testShortHalfKeepsOnlyTheKeys() {
        let m = ScreenLaptopMetrics(size: CGSize(width: 852, height: 170))
        XCTAssertNil(m.trackpad)
        XCTAssertLessThanOrEqual(m.top + m.keyHeight * 5 + m.spacing * 4, 170)
    }

    func testWideHalfCapsTheKeyboard() {
        let m = ScreenLaptopMetrics(size: CGSize(width: 1366, height: 500))
        XCTAssertLessThanOrEqual(m.keyboardWidth, ScreenLaptopKeys.rowUnits * 72)
    }

    func testFoldingOnTheScreenTabOpensTheFullPageAndUnfoldingLeavesItOpen() {
        typealias P = ScreenLaptopPosture
        // Folded on the tab: the full page opens, marked as the fold's.
        var st = P.fullPage(folded: true, shown: false, byFold: false)
        XCTAssertTrue(st.shown); XCTAssertTrue(st.byFold)
        // Unfolded: it stays, the whole screen (its close button goes back).
        st = P.fullPage(folded: false, shown: st.shown, byFold: st.byFold)
        XCTAssertTrue(st.shown); XCTAssertTrue(st.byFold)
        // Closed by hand, then unfolded: still closed.
        st = P.fullPage(folded: false, shown: false, byFold: true)
        XCTAssertFalse(st.shown); XCTAssertFalse(st.byFold)
        // Already full by hand, then folded and unfolded: it stays.
        st = P.fullPage(folded: true, shown: true, byFold: false)
        XCTAssertTrue(st.shown); XCTAssertFalse(st.byFold)
        st = P.fullPage(folded: false, shown: st.shown, byFold: st.byFold)
        XCTAssertTrue(st.shown)
        // Flat and closed stays closed.
        st = P.fullPage(folded: false, shown: false, byFold: false)
        XCTAssertFalse(st.shown)
    }

    func testTheHingeAngleSaysHowFarIntoTheLaptop() {
        typealias P = ScreenLaptopPosture
        XCTAssertEqual(P.progress(angle: 180), 0)
        XCTAssertEqual(P.progress(angle: P.flatAngle), 0)
        XCTAssertEqual(P.progress(angle: P.lidAngle), 1)
        XCTAssertEqual(P.progress(angle: 90), 1)
        XCTAssertEqual(P.progress(angle: (P.flatAngle + P.lidAngle) / 2), 0.5, accuracy: 1e-9)
    }

    func testWithTheAngleKnownTheLaptopHoldsAcrossAHandRestingPartWay() {
        typealias P = ScreenLaptopPosture
        let across = [CGRect(x: 0, y: 470, width: 400, height: 10)]
        let size = CGSize(width: 400, height: 950)
        // On the way in: not yet below half, yes past it.
        XCTAssertFalse(P.isLaptop(hinge: .partiallyOpen, divisions: across, size: size, progress: 0.4, was: false))
        XCTAssertTrue(P.isLaptop(hinge: .partiallyOpen, divisions: across, size: size, progress: 0.6, was: false))
        // Already the laptop: a lid eased back to 0.4 still is; most of the way down is not.
        XCTAssertTrue(P.isLaptop(hinge: .partiallyOpen, divisions: across, size: size, progress: 0.4, was: true))
        XCTAssertFalse(P.isLaptop(hinge: .partiallyOpen, divisions: across, size: size, progress: 0.2, was: true))
    }

    func testTheInverseCurveFindsWhenTheKeysLight() {
        let c = ScreenLaptopMotion.move
        for y in [0.1, 0.35, 0.5, 0.8] {
            XCTAssertEqual(c.value(at: c.time(at: y)), y, accuracy: 1e-4)
        }
    }
}
