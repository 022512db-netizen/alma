#if DEBUG
import SwiftUI

/// The chat list with no pairing (ALMA_DEV_SCREEN=threads): a fixed set of
/// chats. ALMA_DEV_THREADS_DESIGN=after: the proposal (Later, undo, the
/// system's bottom search bar). ALMA_DEV_THREADS_LATER=<id>: that chat is
/// put off until tomorrow 9:00.
struct DevThreadsSurface: View {
    @AppEnvironment private var app
    @State private var ready = false

    var body: some View {
        Group {
            if ready { ThreadsView() } else { Color.clear }
        }
        .onAppear {
            guard !ready else { return }
            UserDefaults.standard.set(false, forKey: "home.personal")
            UserDefaults.standard.set(LaunchPage.home.rawValue, forKey: LaunchPage.key)
            UserDefaults.standard.set("recents", forKey: "threads.layout")
            let key = MacScope.active("threads.later")
            if let id = ProcessInfo.processInfo.environment["ALMA_DEV_THREADS_LATER"], let day = Calendar.current.date(byAdding: .day, value: 1, to: .now),
               let morning = Calendar.current.date(bySettingHour: 9, minute: 0, second: 0, of: day) {
                UserDefaults.standard.set("\(id)\t\(Int(morning.timeIntervalSince1970))", forKey: key)
            } else {
                UserDefaults.standard.removeObject(forKey: key)
            }
            app.devSeedThreads(Self.threads.compactMap(ChatThread.init), workspaces: Self.workspaces.compactMap(Workspace.init))
            // ALMA_DEV_THREADS_UNSEEN="c4,c6": replies that ended while those were closed.
            let unseen = (ProcessInfo.processInfo.environment["ALMA_DEV_THREADS_UNSEEN"] ?? "").split(separator: ",").enumerated()
            app.devSeedUnseen(Dictionary(uniqueKeysWithValues: unseen.map { (String($1), Date().addingTimeInterval(-Double($0 + 1) * 240)) }))
            ready = true
        }
    }

    private static func iso(_ minutesAgo: Double) -> JSONValue {
        .string(ISO8601DateFormatter().string(from: Date().addingTimeInterval(-minutesAgo * 60)))
    }

    private static let workspaces: [JSONValue] = [
        ["id": "w1", "name": "alma", "path": "/Users/me/code/alma", "threadCount": 5],
        ["id": "w2", "name": "website", "path": "/Users/me/code/website", "threadCount": 2],
    ]

    private static var threads: [JSONValue] {
        func t(_ id: String, _ title: String, _ ws: String?, _ ago: Double, generating: Bool = false, fav: Bool = false) -> JSONValue {
            var o: [String: JSONValue] = ["id": .string(id), "title": .string(title), "updatedAt": iso(ago), "createdAt": iso(ago + 30),
                                          "isGenerating": .bool(generating), "isFavorited": .bool(fav)]
            if let ws { o["workspaceId"] = .string(ws) }
            return .object(o)
        }
        return [
            t("c1", "Fix the iOS archive on CI", "w1", 1, generating: true),
            t("c2", "Why is Friday's TestFlight build missing", "w1", 18),
            t("c3", "Landing page hero copy", "w2", 52, fav: true),
            t("c4", "Weekend trip to Hakone", nil, 95),
            t("c5", "Settings redesign review", "w1", 160),
            t("c6", "Flaky UI tests on the Mac mini", "w1", 300),
            t("c7", "Pricing table for the docs", "w2", 60 * 26),
            t("c8", "Read aloud voices compared", "w1", 60 * 50),
            t("c9", "Tax receipts for October", nil, 60 * 74),
        ]
    }
}
#endif
