import SwiftUI
import UIKit
import XCTest
@testable import Alma

/// The composer's buttons stay where they are whatever the draft's length
/// (X: @Alex540545947): + and the brain on the left, send on the right,
/// on the field's last line. Only the field grows taller. A draft past
/// one line used to move them to a row under the field, and back again.
@MainActor
final class ComposerStaysPutTests: XCTestCase {
    private final class Frames {
        var plus: CGRect = .zero
        var brain: CGRect = .zero
        var send: CGRect = .zero
        var field: CGRect = .zero
        var model: CGRect = .zero
    }

    private static let oneLine = "Run the tests"
    private static let pastOneLine = "Run the unit tests again, then archive the app for TestFlight"
    private static let fourLines = "one\ntwo\nthree\nfour"

    private struct Probe: ViewModifier {
        let set: (CGRect) -> Void
        func body(content: Content) -> some View {
            content.onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { set($0) }
        }
    }

    private static func button(_ set: @escaping (CGRect) -> Void) -> some View {
        Color.gray.frame(width: 44, height: 44).modifier(Probe(set: set))
    }

    private static func field(_ text: String, _ set: @escaping (CGRect) -> Void) -> some View {
        Text(text.isEmpty ? " " : text)
            .font(.body)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 14)
            .padding(.vertical, 11)
            .frame(minHeight: 44)
            .modifier(Probe(set: set))
    }

    /// The herdr agent's row: +, the brain, the field, send.
    private struct AgentRow: View {
        let text: String
        let frames: Frames
        var body: some View {
            VStack {
                Spacer()
                ComposerRowLayout {
                    ComposerStaysPutTests.button { frames.plus = $0 }
                    ComposerStaysPutTests.button { frames.brain = $0 }
                    ComposerStaysPutTests.field(text) { frames.field = $0 }
                        .layoutValue(key: ComposerFieldKey.self, value: true)
                    ComposerStaysPutTests.button { frames.send = $0 }
                }
                .padding(.horizontal, 16)
            }
        }
    }

    /// Alma's own chat: the pill, + on the left, send on the right.
    private struct PillRow: View {
        let text: String
        let frames: Frames
        var body: some View {
            VStack {
                Spacer()
                ComposerBarLayout(card: false, spacing: 6) {
                    ComposerStaysPutTests.field(text) { frames.field = $0 }
                    ComposerStaysPutTests.button { frames.plus = $0 }
                        .layoutValue(key: ComposerBarLayout.Leading.self, value: true)
                    ComposerStaysPutTests.button { frames.send = $0 }
                }
                .padding(.horizontal, 16)
            }
        }
    }

    private func layout<V: View>(_ view: V) throws {
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.first as? UIWindowScene)
        let window = UIWindow(windowScene: scene)
        window.rootViewController = UIHostingController(rootView: view)
        window.makeKeyAndVisible()
        RunLoop.main.run(until: Date().addingTimeInterval(0.4))
        window.isHidden = true
    }

    private func frames<V: View>(_ make: (String, Frames) -> V) throws -> [(String, Frames)] {
        try ["", Self.oneLine, Self.pastOneLine, Self.fourLines].map { text in
            let f = Frames()
            try layout(make(text, f))
            return (text, f)
        }
    }

    private func assertStaysPut(_ all: [(String, Frames)], brain: Bool, file: StaticString = #filePath, line: UInt = #line) {
        let rest = all[0].1
        XCTAssertGreaterThan(rest.field.width, 0, "not laid out", file: file, line: line)
        for (text, f) in all {
            let name = text.isEmpty ? "empty" : "\(text.split(separator: "\n").count) line(s) \"\(text.prefix(12))…\""
            XCTAssertEqual(f.plus.minX, rest.plus.minX, accuracy: 0.5, "\(name): + moved sideways", file: file, line: line)
            XCTAssertEqual(f.send.minX, rest.send.minX, accuracy: 0.5, "\(name): send moved sideways", file: file, line: line)
            XCTAssertEqual(f.plus.maxY, rest.plus.maxY, accuracy: 0.5, "\(name): + moved up or down", file: file, line: line)
            XCTAssertEqual(f.send.maxY, rest.send.maxY, accuracy: 0.5, "\(name): send moved up or down", file: file, line: line)
            XCTAssertEqual(f.field.maxY, f.send.maxY, accuracy: 0.5, "\(name): the buttons are not on the field's last line", file: file, line: line)
            XCTAssertLessThanOrEqual(f.plus.maxX, f.field.minX, "\(name): + is not beside the field", file: file, line: line)
            XCTAssertGreaterThanOrEqual(f.send.minX, f.field.maxX, "\(name): send is not beside the field", file: file, line: line)
            if brain {
                XCTAssertEqual(f.brain.minX, rest.brain.minX, accuracy: 0.5, "\(name): the brain moved sideways", file: file, line: line)
                XCTAssertEqual(f.brain.maxY, rest.brain.maxY, accuracy: 0.5, "\(name): the brain moved up or down", file: file, line: line)
            }
        }
        XCTAssertGreaterThan(all[3].1.field.height, all[1].1.field.height + 40, "four lines did not make the field taller", file: file, line: line)
    }

    /// A conversation's card: the field, and under it +, More and the
    /// brain, the model, then send.
    private struct CardRow: View {
        let model: String
        let frames: Frames
        var body: some View {
            VStack {
                Spacer()
                ComposerBarLayout(card: true) {
                    ComposerStaysPutTests.field("") { frames.field = $0 }
                    ComposerStaysPutTests.button { frames.plus = $0 }
                        .layoutValue(key: ComposerBarLayout.Leading.self, value: true)
                    ComposerStaysPutTests.button { _ in }
                        .layoutValue(key: ComposerBarLayout.Leading.self, value: true)
                    ComposerStaysPutTests.button { frames.brain = $0 }
                        .layoutValue(key: ComposerBarLayout.Leading.self, value: true)
                    Text(model).font(.footnote).lineLimit(1).modifier(Probe { frames.model = $0 })
                        .layoutValue(key: ComposerBarLayout.Leading.self, value: true)
                        .layoutValue(key: ComposerBarLayout.OwnLine.self, value: true)
                    ComposerStaysPutTests.button { frames.send = $0 }
                }
                .padding(.horizontal, 16)
            }
        }
    }

    /// X (@iamforu_): a router's long model name was cut short in the
    /// card's row. One that fits stays in the row; one that doesn't takes a
    /// line of its own above it, whole, and the row keeps its buttons.
    func testLongModelNameTakesItsOwnLineWhole() throws {
        let short = Frames()
        try layout(CardRow(model: "Claude Opus 5.5", frames: short))
        XCTAssertGreaterThan(short.model.width, 0, "not laid out")
        XCTAssertEqual(short.model.midY, short.send.midY, accuracy: 0.5, "a short name left the row")
        XCTAssertGreaterThanOrEqual(short.model.minX, short.brain.maxX)

        let long = Frames()
        let name = "deepseek-ai/DeepSeek-V3.2-Exp · SiliconFlow"
        try layout(CardRow(model: name, frames: long))
        let whole = (name as NSString).size(withAttributes: [.font: UIFont.preferredFont(forTextStyle: .footnote)]).width
        XCTAssertLessThan(long.send.minX - long.brain.maxX, whole, "the row had room for it after all")
        XCTAssertGreaterThanOrEqual(long.model.width + 0.5, whole, "the name was cut short")
        XCTAssertLessThanOrEqual(long.model.maxY, long.plus.minY + 0.5, "the name is not above the row")
        XCTAssertGreaterThanOrEqual(long.model.minY, long.field.maxY - 0.5, "the name runs into the field")
        XCTAssertEqual(long.plus.maxY, long.send.maxY, accuracy: 0.5, "the row lost its line")
        XCTAssertEqual(long.plus.minX, short.plus.minX, accuracy: 0.5)
        XCTAssertEqual(long.send.minX, short.send.minX, accuracy: 0.5)
    }

    func testAgentRowKeepsItsButtonsAtEveryLength() throws {
        assertStaysPut(try frames { AgentRow(text: $0, frames: $1) }, brain: true)
    }

    func testPillKeepsItsButtonsAtEveryLength() throws {
        assertStaysPut(try frames { PillRow(text: $0, frames: $1) }, brain: false)
    }
}
