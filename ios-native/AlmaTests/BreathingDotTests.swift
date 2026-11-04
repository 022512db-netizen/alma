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
}
