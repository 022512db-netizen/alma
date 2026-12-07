import SwiftUI
import UIKit
import XCTest
@testable import Alma

/// Long dictated words must leave the pill's cancel and done buttons on the
/// screen (X: @Neil5173): the pill sat in the composer's row as a button,
/// which is given its ideal width — the whole transcript on one line.
@MainActor
final class AgentComposerDictationRowTests: XCTestCase {
    private final class Box { var doneMaxX: CGFloat = 0 }

    private struct Row: View {
        let box: Box
        let asField: Bool
        let words = String(repeating: "帮我把这个页面的标题改成深色模式下也能看清，然后再检查一遍 ", count: 6)

        var body: some View {
            ComposerRowLayout(expanded: false) {
                Color.gray.frame(width: 44, height: 44)
                pill
                    .layoutValue(key: ComposerFieldKey.self, value: asField)
            }
            .padding(.horizontal, 16)
        }

        // The pill's shape: words that truncate, then its round buttons.
        private var pill: some View {
            HStack(spacing: 10) {
                Text(words).lineLimit(1).truncationMode(.head).frame(maxWidth: .infinity, alignment: .leading)
                Color.red.frame(width: 30, height: 30)
                Color.blue.frame(width: 30, height: 30)
                    .onGeometryChange(for: CGFloat.self) { $0.frame(in: .global).maxX } action: { box.doneMaxX = $0 }
            }
        }
    }

    private func doneMaxX(asField: Bool) throws -> (CGFloat, CGFloat) {
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.first as? UIWindowScene)
        let window = UIWindow(windowScene: scene)
        let box = Box()
        window.rootViewController = UIHostingController(rootView: Row(box: box, asField: asField))
        window.makeKeyAndVisible()
        RunLoop.main.run(until: Date().addingTimeInterval(0.4))
        defer { window.isHidden = true }
        return (box.doneMaxX, window.bounds.width)
    }

    func testLongWordsKeepTheButtonsOnScreen() throws {
        let (x, width) = try doneMaxX(asField: true)
        XCTAssertGreaterThan(x, 0)
        XCTAssertLessThanOrEqual(x, width, "done is off the screen")
    }

    /// The bug itself: laid out as a button, the pill runs off the screen.
    func testAsAButtonThePillOverflows() throws {
        let (x, width) = try doneMaxX(asField: false)
        XCTAssertGreaterThan(x, width)
    }
}
