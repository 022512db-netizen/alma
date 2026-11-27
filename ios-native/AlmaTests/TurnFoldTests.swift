import XCTest
@testable import Alma

/// One tap folds or opens every activity segment of a turn (Discord: lxcontract).
final class TurnFoldTests: XCTestCase {
    private let a = TurnFold.Segment(id: "a0", waitsOnApproval: false)
    private let b = TurnFold.Segment(id: "a4", waitsOnApproval: false)

    func testOnlyATurnOfTwoOrMoreSegmentsHasTheButton() {
        XCTAssertFalse(TurnFold.shows([]))
        XCTAssertFalse(TurnFold.shows([a]))
        XCTAssertTrue(TurnFold.shows([a, b]))
    }

    func testAFinishedTurnOpensFoldedAndTheTapOpensItAll() {
        XCTAssertFalse(TurnFold.anyOpen([a, b], choices: [:], defaultOpen: false))
        let open = TurnFold.toggled([a, b], choices: [:], defaultOpen: false)
        XCTAssertEqual(open, ["a0": true, "a4": true])
        XCTAssertTrue(TurnFold.anyOpen([a, b], choices: open, defaultOpen: false))
    }

    func testOneOpenSegmentMakesTheTapFoldThemAll() {
        let folded = TurnFold.toggled([a, b], choices: ["a4": true], defaultOpen: false)
        XCTAssertEqual(folded, ["a0": false, "a4": false])
    }

    func testWhileTheTurnStreamsTheTapFoldsItsOpenRails() {
        // Streaming segments are open by default; the tap folds them, and
        // the fold holds against that default.
        let folded = TurnFold.toggled([a, b], choices: [:], defaultOpen: true)
        XCTAssertEqual(folded, ["a0": false, "a4": false])
        XCTAssertFalse(TurnFold.anyOpen([a, b], choices: folded, defaultOpen: true))
    }

    func testASegmentWaitingOnApprovalStaysOpen() {
        let waiting = TurnFold.Segment(id: "a4", waitsOnApproval: true)
        XCTAssertTrue(TurnFold.isOpen(waiting, choices: ["a4": false], defaultOpen: false))
        // It can't fold, so the button still offers to open the rest.
        XCTAssertFalse(TurnFold.anyOpen([a, waiting], choices: [:], defaultOpen: false))
        XCTAssertEqual(TurnFold.toggled([a, waiting], choices: [:], defaultOpen: false), ["a0": true, "a4": true])
    }

    func testTheTapKeepsOtherChoices() {
        let out = TurnFold.toggled([a, b], choices: ["x": true], defaultOpen: false)
        XCTAssertEqual(out["x"], true)
    }
}
