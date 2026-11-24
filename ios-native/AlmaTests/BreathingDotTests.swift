import XCTest
import SwiftUI
@testable import Alma

/// The status dots breathe on the render server, not by re-rendering
/// SwiftUI every frame (that kept phones warm for as long as a run went on).
@MainActor
final class BreathingDotTests: XCTestCase {
    func testBreathesOnlyInAWindowAndWhileAsked() {
        let dot = BreathingDot.DotView()
        dot.set(breathing: true, low: 0.35)
        XCTAssertFalse(dot.isBreathing, "no animation while off screen")
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 100, height: 100))
        window.addSubview(dot)
        XCTAssertTrue(dot.isBreathing)
        dot.set(breathing: false, low: 0.35)
        XCTAssertFalse(dot.isBreathing)
        dot.set(breathing: true, low: 0.35)
        dot.removeFromSuperview()
        XCTAssertFalse(dot.isBreathing)
    }

    /// The waiting dot's ring runs on Core Animation too, so a hosting view
    /// torn down under it (a navigation bar's title as the phone turns)
    /// has no SwiftUI animation left to trip over on iOS 17.
    func testRingPulsesOnlyInAWindow() {
        let ring = PulseRing.RingView()
        XCTAssertFalse(ring.isPulsing, "no animation while off screen")
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 100, height: 100))
        window.addSubview(ring)
        XCTAssertTrue(ring.isPulsing)
        ring.set(scale: 3, opacity: 0.5, duration: 1)
        XCTAssertTrue(ring.isPulsing)
        ring.removeFromSuperview()
        XCTAssertFalse(ring.isPulsing)
    }

    /// A waiting dot in a hosting view that goes while the ring is out.
    func testWaitingDotSurvivesItsHostGoing() {
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 200, height: 100))
        var host: UIHostingController<AgentStatusDot>? = UIHostingController(rootView: AgentStatusDot(status: .blocked))
        window.rootViewController = host
        window.isHidden = false
        host?.view.layoutIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.3))
        XCTAssertTrue(Self.rings(in: host!.view).contains { $0.isPulsing }, "the ring is out")
        window.rootViewController = nil
        host = nil
        RunLoop.main.run(until: Date().addingTimeInterval(0.1))
        XCTAssertNil(host)
    }

    private static func rings(in view: UIView) -> [PulseRing.RingView] {
        (view as? PulseRing.RingView).map { [$0] } ?? view.subviews.flatMap { rings(in: $0) }
    }
}
