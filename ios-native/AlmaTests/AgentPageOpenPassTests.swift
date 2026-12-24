import Observation
import SwiftUI
import UIKit
import XCTest
@testable import Alma

/// What an agent's page came to a moment after it opened, there from its
/// first frame (PM-428): the games hint over the working bar, and the models
/// the agent can run.
@MainActor
final class AgentPageOpenPassTests: XCTestCase {
    private func wait(_ s: Double) { RunLoop.main.run(until: Date().addingTimeInterval(s)) }

    func testAHintAlreadyDueIsThereFromTheStart() {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        func due(_ ago: TimeInterval) -> Bool { GamesHintDue.already(now.addingTimeInterval(-ago), now: now) }
        XCTAssertFalse(GamesHintDue.already(nil, now: now), "no start: the bar counts from when it shows up")
        XCTAssertFalse(due(GamesHintDue.after - 1))
        XCTAssertTrue(due(GamesHintDue.after))
        XCTAssertTrue(due(3600))
        // The clocks disagree, or it wasn't a message that started it.
        XCTAssertFalse(due(-30))
        XCTAssertFalse(due(7 * 3600))
    }

    @MainActor @Observable
    final class Stage {
        @ObservationIgnored let hint = GamesHintDue()
        @ObservationIgnored var chats = 0
        @ObservationIgnored var hints: [Bool] = []
    }

    private struct Chat: View {
        let stage: Stage
        var body: some View {
            stage.chats += 1
            return VStack {
                Watching {
                    let _ = stage.hints.append(stage.hint.due)
                    Text(verbatim: stage.hint.due ? "hint" : "none")
                }
            }
        }
    }

    func testTheHintLeavesTheChatAlone() throws {
        let stage = Stage()
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let window = UIWindow(windowScene: scene)
        window.rootViewController = UIHostingController(rootView: Chat(stage: stage))
        window.makeKeyAndVisible()
        defer { window.isHidden = true }
        wait(0.2)
        let chats = stage.chats
        XCTAssertGreaterThan(chats, 0)
        XCTAssertEqual(stage.hints.last, false)
        stage.hint.due = true
        wait(0.2)
        XCTAssertEqual(stage.hints.last, true, "the hint never came")
        XCTAssertEqual(stage.chats, chats, "the chat was made again for the hint")
    }

    private func find(_ id: String, in view: UIView) -> UIView? {
        if view.accessibilityIdentifier == id, view.window != nil { return view }
        for v in view.subviews { if let found = find(id, in: v) { return found } }
        return nil
    }

    /// The models come with the first answer, and are there at once on the
    /// next opening.
    func testTheModelsAreThereFromTheSecondOpening() throws {
        try XCTSkipIf(OrientationLock.isDuo || UIDevice.current.userInterfaceIdiom == .pad, "a phone's stack")
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let used = UserDefaults.standard.string(forKey: PhoneUse.key)
        defer { UserDefaults.standard.set(used, forKey: PhoneUse.key) }
        UserDefaults.standard.set(PhoneUse.both.rawValue, forKey: PhoneUse.key)
        let app = AppModel()
        let snap = DuoSideSwitchCostTests.bigSnapshot(tabs: 24)
        let backend = FakeHerdrBackend(reachable: true, snapshot: snap)
        app.useBackendForTesting(backend)
        let agents = AgentsModel(backend: backend)
        app.devUseAgents(agents, snapshot: snap)
        let window = UIWindow(windowScene: scene)
        window.rootViewController = UIHostingController(rootView: ThreadsView().environment(app))
        window.makeKeyAndVisible()
        defer { window.isHidden = true; window.rootViewController = nil }
        window.layoutIfNeeded(); wait(1)
        app.devPhoneTabs?.side = .herdr
        wait(0.8)
        let cwd = "/Users/me/x-hands" // p4's: claude, idle
        XCTAssertNil(agents.heldLaunch(.claude, cwd: cwd))
        app.devPhoneTabs?.herdrPath = [AgentRoute.pane("p4")]
        wait(1.5)
        XCTAssertNotNil(agents.heldLaunch(.claude, cwd: cwd))
        XCTAssertNil(agents.heldLaunch(.claude, cwd: "/Users/me/elsewhere"), "another folder's settings may differ")
        XCTAssertNotNil(find("agentPicker", in: window), "the answer never reached the composer")
        app.devPhoneTabs?.herdrPath = []
        wait(1.2)
        XCTAssertNil(find("agentPicker", in: window))
        app.devPhoneTabs?.herdrPath = [AgentRoute.pane("p4")]
        window.layoutIfNeeded()
        XCTAssertNotNil(find("agentPicker", in: window), "not in the page's first layout")
    }
}
