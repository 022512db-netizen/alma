#if DEBUG
import SwiftUI

/// The chat page with no pairing (ALMA_DEV_SCREEN=design): a fixed
/// conversation that is mid-turn, to look over the turn's capsules and
/// the queue. ALMA_DEV_QUEUED="a|b": messages already waiting;
/// ALMA_DEV_DESIGN_IDLE=1: the reply has ended.
struct DevDesignSurface: View {
    @AppEnvironment private var app
    @State private var model: ThreadModel?

    var body: some View {
        NavigationStack {
            if let model {
                ChatView(model: model)
            }
        }
        .onAppear {
            guard model == nil else { return }
            let m = ThreadModel(threadId: "design", app: app)
            let generating = ProcessInfo.processInfo.environment["ALMA_DEV_DESIGN_IDLE"] == nil
            m.devSeed(thread: ChatThread(Self.thread)!, messages: Self.messages(generating: generating).compactMap(ChatMessage.init), generating: generating)
            for q in (ProcessInfo.processInfo.environment["ALMA_DEV_QUEUED"] ?? "").split(separator: "|") {
                m.enqueue(text: String(q), files: [])
            }
            model = m
        }
    }

    private static let thread: JSONValue = [
        "id": "design", "title": "Fix the iOS archive on CI", "isGenerating": true,
    ]

    private static func iso(_ secondsAgo: Double) -> JSONValue {
        .string(ISO8601DateFormatter().string(from: Date().addingTimeInterval(-secondsAgo)))
    }

    private static func messages(generating: Bool) -> [JSONValue] {
        let running: JSONValue = generating ? "input-available" : "output-available"
        return [
            ["id": "p0", "threadId": "design", "createdAt": iso(1800), "message": ["role": "user", "parts": [
                ["type": "text", "text": "Why is the TestFlight build from Friday missing in App Store Connect?"],
            ]]],
            ["id": "p1", "threadId": "design", "createdAt": iso(1780), "message": ["role": "assistant", "parts": [
                ["type": "tool-Bash", "toolCallId": "pb", "state": "output-available",
                 "input": ["command": "asc builds list --limit 5"], "output": "…"],
                ["type": "text", "text": "It was processed, then **expired automatically** because a newer build with the same version replaced it on Saturday. Nothing is wrong with the upload itself.\n\nIf you need testers to stay on Friday's build, give the next upload a new version number instead of only a new build number."],
            ]]],
            ["id": "u0", "threadId": "design", "createdAt": iso(900), "message": ["role": "user", "parts": [
                ["type": "text", "text": "What changed in the release workflow last week?"],
            ]]],
            ["id": "a0", "threadId": "design", "createdAt": iso(880), "message": ["role": "assistant", "parts": [
                ["type": "tool-Bash", "toolCallId": "b0", "state": "output-available",
                 "input": ["command": "git log --since=1.week -- .github/workflows/release.yml"], "output": "3 commits"],
                ["type": "text", "text": "Three commits touched it. The one that matters raised the **iOS deployment target to 17.0** and moved archiving to the macOS 15 runner. The other two only renamed jobs."],
            ]]],
            ["id": "u1", "threadId": "design", "createdAt": iso(84), "message": ["role": "user", "parts": [
                ["type": "text", "text": "The archive has failed on CI since then. Find out why, fix it, and run the unit tests."],
            ]]],
            ["id": "a1", "threadId": "design", "createdAt": iso(80), "message": ["role": "assistant", "parts": [
                ["type": "tool-Bash", "toolCallId": "b1", "state": "output-available",
                 "input": ["command": "gh run view --log-failed | tail -40"], "output": "ld: framework 'SQLite' not found for architecture arm64"],
                ["type": "tool-Read", "toolCallId": "r1", "state": "output-available",
                 "input": ["file_path": "ios-native/project.yml"], "output": "…"],
                ["type": "tool-Edit", "toolCallId": "e1", "state": "output-available",
                 "input": ["file_path": "ios-native/project.yml", "old_string": "FRAMEWORK_SEARCH_PATHS: Carthage/Build", "new_string": "FRAMEWORK_SEARCH_PATHS: Vendor/SQLite"],
                 "output": "ok"],
                ["type": "text", "text": "The vendored SQLite framework still ships only an iOS 15 slice, so the linker skips it once the target is 17. I rebuilt it for distribution and pointed the search path at the new build. Running both test suites now."],
                ["type": "tool-Task", "toolCallId": "t1", "state": running,
                 "input": ["description": "Run AlmaTests", "subagent_type": "general-purpose", "prompt": "Run the unit tests and report failures."]],
                ["type": "tool-Task", "toolCallId": "t2", "state": running,
                 "input": ["description": "Run AlmaUITests", "subagent_type": "general-purpose", "prompt": "Run the UI tests and report failures."]],
            ]]],
        ]
    }
}
#endif
