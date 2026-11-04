// Under a personal-agent message that some background work stands behind
// (a dispatched job, a routed message's work thread, a run asking for an
// OK): one quiet line with the session's name and how it is doing, live.
// Tapped, the session opens. A message with nothing behind it shows nothing.
//
// Where the reference comes from: the notice's `metadata.personal`
// (`runId` / `threadId`), or the turn's own tool output when the main
// conversation dispatched work itself (`alma personal dispatch` prints
// `Dispatched "<title>" (run <id>) to thread <id>.`). Herdr chats a turn
// started already end the reply as a PersonalHerdrCard, so they get no chip.
//
// The status comes from the Mac's run list, refetched on its
// `personal_state_changed` broadcast, and from the thread socket's
// generating flags. Nothing polls.

import SwiftUI

struct PersonalSessionRef: Identifiable, Equatable {
    var threadId: String?
    var runId: String?
    var title: String?
    /// The status the notice was posted with: a stand-in until the run list
    /// arrives, and the answer for a run the Mac no longer keeps.
    var noticeStatus: String?

    var id: String { runId ?? threadId ?? "" }

    /// Everything a finished message points at, each once. `ownThread` is
    /// the conversation the message is in: it never links to itself.
    static func find(notice: PersonalNotice?, parts: [Part], ownThread: String) -> [PersonalSessionRef] {
        var out: [PersonalSessionRef] = []
        func add(_ r: PersonalSessionRef) {
            guard r.runId != nil || r.threadId != nil, r.threadId != ownThread else { return }
            if out.contains(where: { ($0.runId != nil && $0.runId == r.runId) || ($0.threadId != nil && $0.threadId == r.threadId) }) { return }
            out.append(r)
        }
        if let n = notice, n.type != "routine", n.runId != nil || n.threadId != nil {
            add(PersonalSessionRef(threadId: n.threadId, runId: n.runId, title: n.title, noticeStatus: n.status))
        }
        // Only a call that dispatched is read: tool output can be long, and
        // this runs for every finished row.
        for p in parts where p.kind == .tool && (p.input["command"]?.string?.contains("personal dispatch") ?? false) {
            for r in parseDispatch(HerdrChatMade.text(p.output)) { add(r) }
        }
        return out
    }

    static func parseDispatch(_ s: String) -> [PersonalSessionRef] {
        s.matches(of: /Dispatched "([^"\n]*)" \(run (\S+)\) to thread (\S+?)\.(?:\s|$)/).map {
            PersonalSessionRef(threadId: String($0.3), runId: String($0.2), title: String($0.1), noticeStatus: "running")
        }
    }
}

/// How a session is doing, in the fewest words.
enum PersonalSessionPhase: Equatable {
    case running, waiting, done, failed, skipped, idle

    /// `loaded`: the run list has arrived, so a missing run means the Mac no
    /// longer has it, not that we haven't asked yet.
    static func resolve(run: BackgroundRun?, noticeStatus: String?, generating: Bool, loaded: Bool) -> PersonalSessionPhase {
        if generating { return .running }
        if let run {
            switch run.status {
            case .running: return .running
            case .waiting: return .waiting
            case .done: return .done
            case .failed: return .failed
            case .skipped: return .skipped
            }
        }
        switch noticeStatus {
        case "done": return .done
        case "failed": return .failed
        case "skipped": return .skipped
        case "pending": return .waiting
        // Said when the notice was posted; without a run to confirm it and
        // with nothing generating, it isn't running now.
        case "running", "progress": return loaded ? .idle : .running
        default: return .idle
        }
    }

    var label: String {
        switch self {
        case .running: String(localized: "Running")
        case .waiting: String(localized: "Waiting")
        case .done: String(localized: "Done")
        case .failed: String(localized: "Failed")
        case .skipped: String(localized: "Skipped")
        case .idle: String(localized: "Idle")
        }
    }

    /// Picked for both appearances: the dark variants are lifted so a 6pt
    /// dot still reads on the near-black page.
    var color: Color {
        switch self {
        case .running: Theme.dyn(0x2F7BF6, 0x5B9BFF)
        case .done: Theme.dyn(0x2E9E5B, 0x46C27C)
        case .failed: Theme.dyn(0xE5534B, 0xFF6F66)
        case .waiting, .skipped, .idle: Theme.dyn(0x8C929B, 0x737A85)
        }
    }
}

struct PersonalSessionChip: View {
    @Environment(AppModel.self) private var app
    let ref: PersonalSessionRef

    private var run: BackgroundRun? { app.personalRuns.run(id: ref.runId, thread: ref.threadId) }
    private var threadId: String? { app.personalRuns.threadId(for: ref) }

    var body: some View {
        let tid = threadId
        let phase = PersonalSessionPhase.resolve(
            run: run,
            noticeStatus: ref.noticeStatus,
            generating: tid.map(app.generatingIds.contains) ?? false,
            loaded: app.personalRuns.loaded
        )
        SwiftUI.Group {
            if let tid {
                Button {
                    Haptics.selection()
                    app.open(threadId: tid, push: true)
                } label: {
                    label(title: title(tid), phase: phase)
                }
                .buttonStyle(.pressable)
                .disabled(!app.status.isOnline)
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: "\(title(tid)), \(phase.label)"))
                .accessibilityHint(Text("Opens the session"))
            }
        }
    }

    private func title(_ tid: String) -> String {
        if let t = run?.title, !t.isEmpty { return t }
        if let t = ref.title, !t.isEmpty { return t }
        if let t = app.threads.first(where: { $0.id == tid })?.title, !t.isEmpty { return t }
        return String(localized: "Session")
    }

    private func label(title: String, phase: PersonalSessionPhase) -> some View {
        HStack(spacing: 5) {
            Image(systemName: "link")
                .font(.system(size: 9.5, weight: .semibold))
                .foregroundStyle(Theme.Personal.muted)
            Text(title)
                .font(.system(size: 12.5, weight: .medium))
                // A step under the bubble's ink: it names the session, it doesn't speak.
                .foregroundStyle(Theme.Personal.ink.opacity(0.82))
                .lineLimit(1)
                .truncationMode(.tail)
            Text(verbatim: "·")
                .font(.system(size: 12))
                .foregroundStyle(Theme.Personal.muted.opacity(0.6))
            PersonalSessionDot(phase: phase)
            Text(phase.label)
                .font(.system(size: 12))
                .foregroundStyle(Theme.Personal.muted)
                .lineLimit(1)
                .fixedSize()
            Image(systemName: "chevron.right")
                .font(.system(size: 8, weight: .bold))
                .foregroundStyle(Theme.Personal.muted.opacity(0.7))
        }
        .padding(.leading, 9)
        .padding(.trailing, 8)
        .frame(height: 24)
        .background(Theme.Personal.well, in: Capsule())
        .overlay(Capsule().strokeBorder(Theme.Personal.hairline, lineWidth: 0.5))
        .frame(maxWidth: 300, alignment: .leading)
        // The capsule stays 24pt; the tap target is a comfortable 36.
        .padding(.vertical, 6)
        .contentShape(Rectangle())
        .animation(Motion.snappy, value: phase)
    }
}

/// The status dot. Running breathes (still under Reduce Motion).
private struct PersonalSessionDot: View {
    let phase: PersonalSessionPhase
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var dim = false

    var body: some View {
        let breathing = phase == .running && !reduceMotion
        Circle()
            .fill(phase.color)
            .frame(width: 6, height: 6)
            .opacity(breathing && dim ? 0.3 : 1)
            .animation(breathing ? .easeInOut(duration: 0.9).repeatForever(autoreverses: true) : .default, value: dim)
            .onAppear { dim = breathing }
            .onChange(of: breathing) { _, on in dim = on }
    }
}

/// The Mac's background runs, for the chips on screen. Fetched when the
/// first row with a chip shows and again (coalesced) on each
/// `personal_state_changed` while any is visible; a run older than the
/// list is fetched by id.
@MainActor
@Observable
final class PersonalRunStore {
    private(set) var runs: [String: BackgroundRun] = [:]
    /// The newest run working in each thread.
    private(set) var byThread: [String: String] = [:]
    /// The list has arrived at least once from this Mac.
    private(set) var loaded = false

    @ObservationIgnored private var watchers = 0
    @ObservationIgnored private var stale = true
    @ObservationIgnored private var wanted: Set<String> = []
    /// Ids the Mac answered 404 for; not asked again.
    @ObservationIgnored private var gone: Set<String> = []
    @ObservationIgnored private var task: Task<Void, Never>?
    @ObservationIgnored private var again = false
    @ObservationIgnored private weak var lastAPI: AlmaAPI?

    func run(id: String?, thread: String?) -> BackgroundRun? {
        if let id, let r = runs[id] { return r }
        if let thread, let rid = byThread[thread] { return runs[rid] }
        return nil
    }

    /// The thread a chip opens: the one the message named, else its run's.
    func threadId(for ref: PersonalSessionRef) -> String? {
        ref.threadId ?? ref.runId.flatMap { runs[$0]?.threadId }
    }

    /// A row pointing at these runs came on screen.
    func appeared(runIds: [String], api: AlmaAPI?) {
        watchers += 1
        var fresh = false
        for id in runIds where !wanted.contains(id) {
            wanted.insert(id)
            if runs[id] == nil && !gone.contains(id) { fresh = true }
        }
        if stale || (fresh && loaded) { schedule(api, after: .milliseconds(150)) }
    }

    func disappeared() { watchers = max(0, watchers - 1) }

    /// The Mac said something changed (or the socket came back).
    func changed(api: AlmaAPI?) {
        stale = true
        if watchers > 0 { schedule(api, after: .milliseconds(500)) }
    }

    /// Another Mac, or none: nothing here belongs to it.
    func reset() {
        task?.cancel()
        task = nil
        again = false
        runs = [:]
        byThread = [:]
        loaded = false
        stale = true
        wanted = []
        gone = []
    }

    private func schedule(_ api: AlmaAPI?, after delay: Duration) {
        guard let api = api ?? lastAPI else { return }
        lastAPI = api
        if task != nil { again = true; return }
        task = Task { [weak self] in
            try? await Task.sleep(for: delay)
            guard !Task.isCancelled else { return }
            await self?.fetch(api)
        }
    }

    private func fetch(_ api: AlmaAPI) async {
        stale = false
        var next = runs
        var ok = false
        if let list = try? await api.personalActivity(limit: 60).runs {
            ok = true
            for r in list { next[r.id] = r }
            // A chip for a run past the list's end: fetched by id, unless it
            // has settled (done / failed / skipped don't change back).
            let listed = Set(list.map(\.id))
            for id in wanted.subtracting(listed).subtracting(gone) {
                if let r = next[id], r.status != .running, r.status != .waiting { continue }
                guard !Task.isCancelled else { break }
                switch await api.personalRun(id) {
                case .found(let r): next[id] = r
                case .missing: gone.insert(id)
                case .failed: break
                }
            }
        }
        guard !Task.isCancelled else { return }
        if next != runs {
            runs = next
            var map: [String: String] = [:]
            for r in next.values.sorted(by: { ($0.startedAt ?? .distantPast) < ($1.startedAt ?? .distantPast) }) {
                if let t = r.threadId { map[t] = r.id }
            }
            byThread = map
        }
        if ok, !loaded { loaded = true }
        task = nil
        if again {
            again = false
            schedule(api, after: .milliseconds(500))
        }
    }
}
