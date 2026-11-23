import XCTest
@testable import Alma

/// A tailnet that keeps failing (a phone in China whose Tailscale reaches the
/// Mac only through a far DERP server) is left out longer each time, instead
/// of being switched back to at every direct check.
final class TailnetBenchTests: XCTestCase {
    private let t0 = ContinuousClock.now

    func testEachFailureInARowWaitsLonger() {
        var b = TailnetBench()
        XCTAssertFalse(b.benched(now: t0))
        b.strike(now: t0)
        XCTAssertTrue(b.benched(now: t0 + .seconds(299)))
        XCTAssertFalse(b.benched(now: t0 + .seconds(300)))
        let t1 = t0 + .seconds(400)
        b.strike(now: t1, lived: .seconds(60))
        XCTAssertTrue(b.benched(now: t1 + .seconds(899)))
        XCTAssertFalse(b.benched(now: t1 + .seconds(900)))
        let t2 = t1 + .seconds(1000)
        b.strike(now: t2)
        b.strike(now: t2)
        XCTAssertEqual(b.strikes, 4)
        XCTAssertTrue(b.benched(now: t2 + .seconds(3599)), "capped at the last step")
        XCTAssertFalse(b.benched(now: t2 + .seconds(3600)))
    }

    func testALinkThatHeldUpStartsOver() {
        var b = TailnetBench()
        b.strike(now: t0)
        b.strike(now: t0)
        b.strike(now: t0, lived: TailnetBench.healthyAfter)
        XCTAssertEqual(b.strikes, 1)
        XCTAssertFalse(b.benched(now: t0 + .seconds(300)))
    }

    func testPreferenceGatesTheRoads() {
        XCTAssertTrue(RoutePreference.automatic.allowsDirect)
        XCTAssertTrue(RoutePreference.automatic.allowsTailnet)
        XCTAssertTrue(RoutePreference.noTailnet.allowsDirect)
        XCTAssertFalse(RoutePreference.noTailnet.allowsTailnet)
        XCTAssertFalse(RoutePreference.relayOnly.allowsDirect)
        XCTAssertFalse(RoutePreference.relayOnly.allowsTailnet)
    }
}
