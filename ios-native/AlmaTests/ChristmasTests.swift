import SwiftUI
import UIKit
import XCTest
@testable import Alma

/// The Christmas egg: the marker a computer asks the model for is a stocking
/// and snow on the phone, never words.
@MainActor
final class ChristmasTests: XCTestCase {
    func testTheMarkerIsNeverWords() {
        for m in ["<span christmas>", "<span christmas></span>", "<SPAN Christmas/>", "<--Christmas-->", "<!-- christmas -->"] {
            XCTAssertEqual(Christmas.words("\(m)\n\n你好呀！"), "你好呀！", m)
            XCTAssertEqual(Christmas.place("\n\(m)\n\n你好呀！"), .above, m)
            XCTAssertEqual(Christmas.words("你好呀！\n\n\(m)"), "你好呀！", m)
            XCTAssertEqual(Christmas.place("你好呀！\n\n\(m)"), .below, m)
            XCTAssertEqual(Christmas.words(m), "", m)
        }
        for s in ["Merry Christmas!", "a < b", "<span>x</span>", "christmas -->", "", "你好"] {
            XCTAssertEqual(Christmas.words(s), s)
            XCTAssertNil(Christmas.place(s), s)
        }
    }

    /// Written a letter at a time, no piece of it shows.
    func testAMarkerStillBeingWrittenShowsNothing() {
        for m in ["<span christmas>", "<--Christmas-->"] {
            for n in 1...m.count { XCTAssertEqual(Christmas.words(String(m.prefix(n)), near: true), "", String(m.prefix(n))) }
        }
        XCTAssertEqual(Christmas.words("<span class", near: true), "<span class")
        XCTAssertEqual(Christmas.words("<", near: false), "<", "any other day it is an answer")
    }

    func testChristmasIsFromHalfPastSixOnTheEve() {
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = TimeZone(identifier: "Asia/Shanghai")!
        func on(_ day: Int, _ h: Int, _ m: Int, month: Int = 12) -> Bool {
            Christmas.isOn(cal.date(from: DateComponents(year: 2026, month: month, day: day, hour: h, minute: m))!, calendar: cal)
        }
        XCTAssertFalse(on(24, 18, 29))
        XCTAssertTrue(on(24, 18, 30))
        XCTAssertTrue(on(25, 0, 0))
        XCTAssertTrue(on(25, 23, 59))
        XCTAssertFalse(on(26, 0, 0))
        XCTAssertFalse(on(25, 12, 0, month: 11))
    }

    private func event(_ id: String, _ role: String, _ text: String) throws -> ThreadEvent {
        try XCTUnwrap(ThreadEvent(.object(["type": .string("message_added"), "data": .object([
            "id": .string(id),
            "message": .object(["role": .string(role), "parts": .array([.object(["type": .string("text"), "text": .string(text)])])]),
        ])])))
    }

    /// The reader who types the marker sees what they typed; a reply that is
    /// the marker alone is still a reply.
    func testOnlyARepliesMarkerCounts() throws {
        let model = ThreadModel(threadId: "xmas-roles", app: AppModel())
        model.handle(try event("u", "user", "<span christmas>"))
        XCTAssertEqual(model.messages.last?.plainText, "<span christmas>")
        XCTAssertFalse(Christmas.marked(try XCTUnwrap(model.messages.last)))
        let scan = Christmas.Scan()
        XCTAssertFalse(scan.finds(model.messages, thread: "a"))
        model.handle(try event("a", "assistant", "<span christmas>"))
        XCTAssertEqual(model.messages.last?.plainText, "")
        XCTAssertTrue(Christmas.marked(try XCTUnwrap(model.messages.last)))
        XCTAssertTrue(scan.finds(model.messages, thread: "a"))
        XCTAssertFalse(scan.finds([], thread: "b"), "another chat starts over")
    }

    /// The chat itself, at Christmas and on the day after, light and dark
    /// (/tmp/alma-xmas).
    func testAGreetingAtChristmasSnows() async throws {
        let dir = "/tmp/alma-xmas"
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.first as? UIWindowScene)
        defer { DevFlags.christmas = nil }
        func day(_ d: Int) -> Date { Calendar.current.date(from: DateComponents(year: 2026, month: 12, day: d, hour: 20))! }
        for (name, date, style, snows) in [("light", day(24), UIUserInterfaceStyle.light, true), ("dark", day(25), .dark, true), ("after", day(26), .light, false)] {
            DevFlags.christmas = date
            let app = AppModel()
            let model = ThreadModel(threadId: "xmas-\(name)", app: app)
            model.handle(try event("u1", "user", "你好"))
            model.handle(try event("a1", "assistant", "<span christmas>\n\n圣诞快乐！今晚想聊点什么？我可以帮你写贺卡，也可以陪你把手上的事收个尾。"))
            let window = UIWindow(windowScene: scene)
            window.overrideUserInterfaceStyle = style
            window.rootViewController = UIHostingController(rootView: NavigationStack { ChatView(model: model) }.environment(app))
            window.makeKeyAndVisible()
            defer { window.isHidden = true }
            try await Task.sleep(for: .milliseconds(1800))
            let snow = Self.find(SnowfallView.self, in: window)
            XCTAssertEqual(snow != nil, snows, name)
            if let snow {
                XCTAssertGreaterThan(snow.flakes.count, 40)
                XCTAssertEqual(snow.bounds.size, window.bounds.size, "the snow covers the whole screen")
                XCTAssertNil(snow.hitTest(CGPoint(x: 100, y: 300), with: nil), "it takes no touches")
                let ys = snow.flakes.compactMap { $0.presentation()?.position.y }
                try await Task.sleep(for: .milliseconds(300))
                let later = snow.flakes.compactMap { $0.presentation()?.position.y }
                XCTAssertGreaterThan(zip(ys, later).filter { $0 < $1 }.count, ys.count / 2, "it falls")
            }
            let img = UIGraphicsImageRenderer(bounds: window.bounds).image { _ in window.drawHierarchy(in: window.bounds, afterScreenUpdates: false) }
            try img.pngData()?.write(to: URL(fileURLWithPath: "\(dir)/ios-\(name).png"))
        }
    }

    private static func find<V: UIView>(_ type: V.Type, in view: UIView) -> V? {
        if let v = view as? V { return v }
        for s in view.subviews { if let v = find(type, in: s) { return v } }
        return nil
    }
}
