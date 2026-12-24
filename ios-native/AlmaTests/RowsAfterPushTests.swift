import SwiftUI
import UIKit
import XCTest
@testable import Alma

/// A chat pushed in from the list starts to slide before its rows are made,
/// and has them a frame later, at the end of the conversation. A page that
/// is put there without a slide has them in its first frame
/// (postmortem/487).
@MainActor
final class RowsAfterPushTests: XCTestCase {
    /// ThreadModel holds its AppModel unowned (ChatReturnPlaceTests).
    private static var apps: [AppModel] = []
    private var window: UIWindow?

    override func tearDown() {
        window?.isHidden = true
        window = nil
        super.tearDown()
    }

    @Observable final class Stage { var path: [String] = [] }

    struct Pages: View {
        @Bindable var stage: Stage
        let model: ThreadModel
        var body: some View {
            NavigationStack(path: $stage.path) {
                Text("List").navigationDestination(for: String.self) { _ in ChatView(model: model) }
            }
        }
    }

    private func pages(_ stage: Stage) throws -> UIWindow {
        let app = AppModel()
        Self.apps.append(app)
        let model = app.threadModel(for: "after-push")
        let thread = try XCTUnwrap(ChatThread(["id": "after-push", "title": "Rows", "createdAt": "2026-12-20T10:00:00.000Z",
                                               "updatedAt": "2026-12-20T10:00:00.000Z", "isGenerating": false]))
        let messages = try (0..<30).map { i in
            try XCTUnwrap(ChatMessage([
                "id": .string("m\(i)"), "threadId": "after-push", "createdAt": "2026-12-20T10:00:00.000Z",
                "message": ["role": .string(i % 2 == 0 ? "user" : "assistant"),
                            "parts": .array([["type": "text", "text": .string("\(i) " + String(repeating: "Some words to wrap over lines. ", count: 6))]])],
            ]))
        }
        model.devSeed(thread: thread, messages: messages, generating: false)
        ReadMarks.markSeen(model)
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.first as? UIWindowScene)
        let window = UIWindow(windowScene: scene)
        window.rootViewController = UIHostingController(rootView: Pages(stage: stage, model: model).environment(app))
        window.makeKeyAndVisible()
        self.window = window
        return window
    }

    private func list(in view: UIView) -> ChatListCollectionView? {
        if let cv = view as? ChatListCollectionView { return cv }
        for sub in view.subviews { if let found = list(in: sub) { return found } }
        return nil
    }

    /// Rows on the page at the end of each pass, from the first with a page.
    private func rowsPerPass(_ window: UIWindow, _ passes: Int = 3, first: @escaping @MainActor () -> Void = {}, _ go: () -> Void) async throws -> [Int] {
        var seen: [Int] = []
        // Core Animation's own observer commits at 2000000.
        let watch = CFRunLoopObserverCreateWithHandler(nil, CFRunLoopActivity.beforeWaiting.rawValue, true, 2_000_000) { _, _ in
            MainActor.assumeIsolated {
                if seen.count < passes, let cv = self.list(in: window) {
                    if seen.isEmpty { first() }
                    seen.append(cv.numberOfSections == 0 ? 0 : cv.numberOfItems(inSection: 0))
                }
            }
        }
        CFRunLoopAddObserver(CFRunLoopGetMain(), watch, .commonModes)
        defer { CFRunLoopRemoveObserver(CFRunLoopGetMain(), watch, .commonModes) }
        go()
        for _ in 0..<200 where seen.count < passes { try await Task.sleep(for: .milliseconds(20)) }
        return seen
    }

    private func stack(_ vc: UIViewController?) -> UINavigationController? {
        guard let vc else { return nil }
        if let nav = vc as? UINavigationController { return nav }
        for child in vc.children { if let found = stack(child) { return found } }
        return nil
    }

    /// Pushed in the middle of a long run the page is at times put there
    /// without a slide, by SwiftUI's own choice: then nothing waits, and the
    /// push is tried again in a new window.
    func testAPushedPageSlidesFirstAndHasItsRowsNext() async throws {
        for _ in 0..<4 {
            let stage = Stage()
            let window = try pages(stage)
            try await Task.sleep(for: .milliseconds(600))
            var slides = false
            let seen = try await rowsPerPass(window, first: {
                slides = self.stack(window.rootViewController)?.transitionCoordinator?.isAnimated == true
            }) { stage.path = ["after-push"] }
            guard slides else {
                XCTAssertGreaterThanOrEqual(seen.first ?? 0, 30, "nothing slides, so nothing waits")
                window.isHidden = true
                window.rootViewController = nil
                continue
            }
            XCTAssertEqual(seen.first, 0, "the pass that starts the slide makes no rows")
            XCTAssertGreaterThanOrEqual(seen.dropFirst().first ?? 0, 30, "the next one has them all")
            try await Task.sleep(for: .seconds(1.5))
            let cv = try XCTUnwrap(list(in: window))
            XCTAssertGreaterThanOrEqual(cv.numberOfItems(inSection: 0), 30)
            let end = cv.contentSize.height + cv.adjustedContentInset.bottom - cv.bounds.height
            XCTAssertEqual(cv.contentOffset.y, end, accuracy: 2, "at the end of the conversation")
            return
        }
        throw XCTSkip("the system gave no push a slide")
    }

    func testAPagePutThereHasItsRowsAtOnce() async throws {
        let stage = Stage()
        stage.path = ["after-push"]
        let window = try pages(stage)
        let seen = try await rowsPerPass(window, 1) {}
        XCTAssertGreaterThanOrEqual(seen.first ?? 0, 30, "nothing slides, so nothing waits")
    }

    func testAPageChangedWithoutAnimationHasItsRowsAtOnce() async throws {
        let stage = Stage()
        let window = try pages(stage)
        try await Task.sleep(for: .milliseconds(600))
        let seen = try await rowsPerPass(window, 1) {
            var still = Transaction()
            still.disablesAnimations = true
            withTransaction(still) { stage.path = ["after-push"] }
        }
        XCTAssertGreaterThanOrEqual(seen.first ?? 0, 30, "nothing slides, so nothing waits")
    }
}
