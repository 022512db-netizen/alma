// herdr's view of the Mac's terminals: workspaces, tabs, panes and the
// coding agents running in them, as /ws/herdr reports it. Named Herdr* so
// they never clash with Alma's own workspaces.

import Foundation

/// The lifecycle state herdr reports for an agent.
enum AgentStatus: String, Sendable, Comparable {
    case blocked, working, done, idle, unknown

    init(_ json: JSONValue?) { self = json?.string.flatMap(AgentStatus.init(rawValue:)) ?? .unknown }

    /// Lower sorts first: what needs the user comes before what doesn't.
    private var rank: Int {
        switch self {
        case .blocked: 0
        case .done: 1
        case .working: 2
        case .idle: 3
        case .unknown: 4
        }
    }

    static func < (a: Self, b: Self) -> Bool { a.rank < b.rank }

    var needsYou: Bool { self == .blocked || self == .done }

    var label: String {
        switch self {
        case .blocked: "Needs input"
        case .working: "Working"
        case .done: "Done"
        case .idle: "Idle"
        case .unknown: "—"
        }
    }
}

struct HerdrWorkspace: Identifiable, Hashable, Sendable {
    var id: String
    var label: String
    var tabCount: Int

    init?(_ j: JSONValue) {
        guard let id = j["workspace_id"]?.string else { return nil }
        self.id = id
        label = j["label"]?.string ?? id
        tabCount = j["tab_count"]?.int ?? 0
    }
}

struct HerdrTab: Identifiable, Hashable, Sendable {
    var id: String
    var workspaceID: String
    var number: Int
    var label: String
    var agentStatus: AgentStatus

    init?(_ j: JSONValue) {
        guard let id = j["tab_id"]?.string, let ws = j["workspace_id"]?.string else { return nil }
        self.id = id
        workspaceID = ws
        number = j["number"]?.int ?? 0
        label = j["label"]?.string ?? ""
        agentStatus = AgentStatus(j["agent_status"])
    }

    var displayName: String { label.isEmpty ? "Tab \(number)" : label }
}

struct HerdrPane: Identifiable, Hashable, Sendable {
    var id: String
    var workspaceID: String
    var tabID: String
    var cwd: String?
    var agent: String?
    var title: String?
    /// What the session's latest turn was about, named by the Mac's tool model.
    /// The terminal title is set once, from the session's first message.
    var turnTitle: String?
    var agentStatus: AgentStatus
    var sessionAgent: String?
    var sessionKind: String?
    var sessionID: String?

    init?(_ j: JSONValue) {
        guard let id = j["pane_id"]?.string, let ws = j["workspace_id"]?.string, let tab = j["tab_id"]?.string else { return nil }
        self.id = id
        workspaceID = ws
        tabID = tab
        cwd = j["cwd"]?.string
        agent = j["agent"]?.string
        title = j["terminal_title_stripped"]?.string
        turnTitle = j["turn_title"]?.string
        agentStatus = AgentStatus(j["agent_status"])
        sessionAgent = j["agent_session"]?["agent"]?.string
        sessionKind = j["agent_session"]?["kind"]?.string
        sessionID = j["agent_session"]?["value"]?.string
    }

    /// Whether the pane can be shown as a chat rather than a screen.
    var hasChat: Bool {
        ((sessionAgent == "claude" || sessionAgent == "codex") && sessionKind == "id") || (sessionAgent == "pi" && sessionKind != nil)
    }

    /// Whether the pane opens as a chat: one with a session, or a new one
    /// whose agent keeps chats. Codex names its session only with the
    /// first message, so its new tab starts with an empty chat to write in.
    var opensInChat: Bool {
        hasChat || agent == "claude" || agent == "codex" || agent == "pi"
    }

    /// Whether a message is a slash command the chat can't follow: pi and
    /// Codex keep their commands out of the session, and most open a picker
    /// on the terminal. A message that starts with a path isn't one.
    func commandShowsOnScreen(_ message: String) -> Bool {
        guard agent == "pi" || agent == "codex" else { return false }
        let m = message.drop { $0.isWhitespace }
        return m.firstMatch(of: /^\/[A-Za-z][\w:.\-]*(\s|$)/) != nil
    }

    /// Whether the Mac can quit the agent and open its session again.
    var canRestart: Bool { hasChat && agent != nil }

    /// The agent's name in a sentence ("Restart Claude").
    var agentName: String {
        switch sessionAgent ?? agent {
        case "claude": "Claude"
        case "codex": "Codex"
        case "pi": "pi"
        case let other?: other.capitalized
        case nil: "the agent"
        }
    }

    /// Whether the terminal title only names the agent ("Claude Code",
    /// pi's "π - folder"), which a row's agent mark already says.
    var titleIsAgentName: Bool {
        guard let title else { return false }
        switch agent {
        case "claude": return title == "Claude Code"
        case "pi": return title == "π" || title.hasPrefix("π - ")
        default: return false
        }
    }

    var displayName: String {
        if let title, !title.isEmpty { return title }
        if let agent { return agent.capitalized }
        return cwd.map { ($0 as NSString).lastPathComponent } ?? id
    }

    var shortCwd: String? {
        guard let cwd else { return nil }
        let home = "/Users/"
        if cwd.hasPrefix(home), let slash = cwd.dropFirst(home.count).firstIndex(of: "/") {
            return "~" + cwd[slash...]
        }
        return cwd
    }
}

struct HerdrSnapshot: Equatable, Sendable {
    var version: String?
    var workspaces: [HerdrWorkspace] = []
    var tabs: [HerdrTab] = []
    var panes: [HerdrPane] = []

    static let empty = HerdrSnapshot()

    init() {}

    init(_ j: JSONValue) {
        version = j["version"]?.string
        workspaces = (j["workspaces"]?.array ?? []).compactMap(HerdrWorkspace.init)
        tabs = (j["tabs"]?.array ?? []).compactMap(HerdrTab.init)
        panes = (j["panes"]?.array ?? []).compactMap(HerdrPane.init)
    }

    /// In herdr's order, which is the order on screen. `number` can lag
    /// behind a tab that was moved, so it isn't used for sorting.
    func tabs(in workspace: HerdrWorkspace) -> [HerdrTab] { tabs.filter { $0.workspaceID == workspace.id } }
    func panes(in tab: HerdrTab) -> [HerdrPane] { panes.filter { $0.tabID == tab.id } }
    func pane(_ id: String) -> HerdrPane? { panes.first { $0.id == id } }
    func tab(_ id: String) -> HerdrTab? { tabs.first { $0.id == id } }
    func workspace(_ id: String) -> HerdrWorkspace? { workspaces.first { $0.id == id } }

    /// What to call a pane: its tab's name, as the tab list shows it. The
    /// pane's own terminal title is the agent's session name.
    func name(of pane: HerdrPane) -> String { tab(pane.tabID)?.displayName ?? pane.displayName }

    /// Agents waiting on the user, most urgent first.
    var needsYou: [HerdrPane] {
        panes.filter { $0.agent != nil && $0.agentStatus.needsYou }.sorted { $0.agentStatus < $1.agentStatus }
    }

    var anyBlocked: Bool { panes.contains { $0.agent != nil && $0.agentStatus == .blocked } }
}

// MARK: - Chat

/// An image the transcript refers to, as a path the backend serves.
struct HerdrImage: Hashable, Sendable {
    var url: String

    init?(_ j: JSONValue) {
        guard let url = j["url"]?.string else { return nil }
        self.url = url
    }
}

struct HerdrToolCall: Hashable, Sendable {
    var id: String
    var name: String
    var summary: String?
    var input: [String: JSONValue]
    var result: String?
    var resultImages: [HerdrImage]
    var isError: Bool
    var done: Bool
    /// A background job's start, so its card can say how long it ran.
    var startedAt: Date?

    init?(_ j: JSONValue) {
        guard let id = j["id"]?.string, let name = j["name"]?.string else { return nil }
        self.id = id
        self.name = name
        summary = j["summary"]?.string
        input = j["input"]?.object ?? [:]
        result = j["result"]?.string
        resultImages = (j["result_images"]?.array ?? []).compactMap(HerdrImage.init)
        isError = j["is_error"]?.bool ?? false
        done = j["done"]?.bool ?? false
        startedAt = j["started_at"]?.string.flatMap {
            (try? Date.ISO8601FormatStyle(includingFractionalSeconds: true).parse($0)) ?? (try? Date.ISO8601FormatStyle().parse($0))
        }
    }

    func string(_ key: String) -> String? { input[key]?.string }
}

struct HerdrChatItem: Identifiable, Hashable, Sendable {
    /// `recap`: Claude Code's summary of where an idle session stands.
    /// `teammate`: a message an agent-teams teammate sent to this (lead) session.
    enum Kind: String, Sendable { case user, assistant, thinking, tool, notice, recap, teammate }

    var id: String
    var kind: Kind
    var text: String?
    /// `teammate`: who sent it.
    var from: String?
    /// `teammate`: the sender's one-line summary, if any.
    var summary: String?
    var images: [HerdrImage]
    var tool: HerdrToolCall?
    /// A message the user sent while the agent was working, which it took
    /// in mid-turn rather than as a new turn.
    var queued: Bool
    /// When the agent wrote it, if the transcript says.
    var time: Date?

    /// A message the phone just sent, shown until the transcript has it.
    init(sending text: String, id: String = "sending-\(UUID().uuidString)") {
        self.id = id
        kind = .user
        self.text = text
        images = []
        tool = nil
        queued = false
        time = .now
    }

    init?(_ j: JSONValue) {
        guard let id = j["id"]?.string, let kind = j["kind"]?.string.flatMap(Kind.init(rawValue:)) else { return nil }
        self.id = id
        self.kind = kind
        text = j["text"]?.string
        from = j["from"]?.string
        summary = j["summary"]?.string
        images = (j["images"]?.array ?? []).compactMap(HerdrImage.init)
        tool = j["tool"].flatMap(HerdrToolCall.init)
        queued = j["queued"]?.bool ?? false
        time = j["time"]?.string.flatMap {
            (try? Date.ISO8601FormatStyle(includingFractionalSeconds: true).parse($0)) ?? (try? Date.ISO8601FormatStyle().parse($0))
        }
    }
}

/// A message waiting in Claude Code's queue until the agent takes it.
struct HerdrQueuedMessage: Identifiable, Hashable, Sendable {
    var id: String
    var text: String

    init?(_ j: JSONValue) {
        guard let id = j["id"]?.string, let text = j["text"]?.string else { return nil }
        self.id = id
        self.text = text
    }

    static func list(_ j: JSONValue?) -> [HerdrQueuedMessage] { (j?.array ?? []).compactMap(HerdrQueuedMessage.init) }
}

/// What a Claude Code session runs on, as the Mac reads it from the
/// transcript (`readAgentSettings` in electron/herdr/transcript.ts).
struct HerdrAgentSettings: Equatable, Sendable {
    /// A model ID ("claude-opus-5-5") or the name `/model` printed ("Opus 5.5").
    var model: String?
    var effort: String?
    /// Whether the Mac reads them at all: one older than 0.4.383 doesn't.
    var known = false
    /// What each alias runs where the user pointed it elsewhere (Claude Code
    /// routed to another provider: `ANTHROPIC_DEFAULT_SONNET_MODEL=glm-4.6`),
    /// by alias. The Mac reads them from the session's environment and
    /// settings files (electron/herdr/claude-models.ts); an older one sends none.
    var aliases: [String: String] = [:]
    /// Other model IDs the user configured (ANTHROPIC_MODEL, settings `model`…).
    var configured: [String] = []
    /// What the session starts on, for before its first reply names the model.
    var defaultModel: String?

    init(model: String? = nil, effort: String? = nil, aliases: [String: String] = [:], configured: [String] = [], defaultModel: String? = nil) {
        self.model = model
        self.effort = effort
        self.aliases = aliases
        self.configured = configured
        self.defaultModel = defaultModel
    }

    init(_ j: JSONValue?) {
        model = j?["model"]?.string
        effort = j?["effort"]?.string
        known = j != nil
        let models = j?["models"]
        for (alias, target) in models?["aliases"]?.object ?? [:] {
            if let t = target.string?.trimmingCharacters(in: .whitespaces), !t.isEmpty { aliases[alias] = t }
        }
        configured = (models?["configured"]?.array ?? []).compactMap { $0.string?.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
        defaultModel = models?["default"]?.string
    }

    /// The aliases Claude Code's `/model` takes, and the levels `/effort` takes.
    static let models: [(alias: String, name: String)] = [("fable", "Fable"), ("opus", "Opus"), ("sonnet", "Sonnet"), ("haiku", "Haiku")]
    static let efforts: [(level: String, name: String)] = [("low", "Low"), ("medium", "Medium"), ("high", "High"), ("xhigh", "Extra high"), ("max", "Max"), ("auto", "Auto")]

    /// The model in use: the transcript's, or before any reply what the session starts on.
    var current: String? { model ?? defaultModel }

    /// The alias of the family the model belongs to, if it is one of `models`.
    var family: String? {
        guard let m = current?.lowercased() else { return nil }
        return Self.models.first { m.contains($0.alias) }?.alias
    }

    /// "claude-opus-5-5" reads "Opus 5.5"; a name, or another provider's ID, stays as it is.
    var modelName: String? { current.map(Self.displayName) }

    static func displayName(_ model: String) -> String {
        guard let m = model.wholeMatch(of: /claude-([a-z]+)-(\d+)(?:-(\d{1,2}))?(?:-\d{8})?(\[1m\])?/) else { return model }
        let version = [String(m.output.2), m.output.3.map(String.init)].compactMap { $0 }.joined(separator: ".")
        return "\(m.output.1.capitalized) \(version)" + (m.output.4 == nil ? "" : " (1M)")
    }

    /// One entry of the picker's Model section.
    struct ModelChoice: Equatable, Identifiable {
        /// What follows `/model`: an alias or a model ID; nil for one that can't be sent (a printed name).
        var argument: String?
        var name: String
        var checked: Bool
        /// What the session is taken to run on once it was picked, until the transcript says.
        var assumed: String?
        var id: String { "\(argument ?? "")|\(name)" }
    }

    /// The four aliases, each named with the model the user pointed it at
    /// ("Sonnet → glm-4.6"); then the other models configured; and the model
    /// in use when it is none of those, so one entry is always checked.
    var modelChoices: [ModelChoice] {
        let now = current?.trimmingCharacters(in: .whitespaces).lowercased()
        let same = { (m: String) in now != nil && m.lowercased() == now }
        // The exact model first; a family only where the alias goes to Claude's own.
        let exactAlias = Self.models.first { aliases[$0.alias].map(same) ?? false }?.alias
        let exactConfigured = exactAlias == nil ? configured.first(where: same) : nil
        let familyAlias = exactAlias == nil && exactConfigured == nil ? family.flatMap { aliases[$0] == nil ? $0 : nil } : nil
        var out: [ModelChoice] = Self.models.map { m in
            let checked = m.alias == exactAlias || m.alias == familyAlias
            if let target = aliases[m.alias] { return ModelChoice(argument: m.alias, name: "\(m.name) → \(Self.displayName(target))", checked: checked, assumed: target) }
            return ModelChoice(argument: m.alias, name: checked ? (modelName ?? m.name) : m.name, checked: checked, assumed: m.name)
        }
        let mapped = Set(aliases.values.map { $0.lowercased() })
        var seen = Set<String>()
        var others: [String] = []
        for m in configured where !mapped.contains(m.lowercased()) && seen.insert(m.lowercased()).inserted { others.append(m) }
        if exactAlias == nil, exactConfigured == nil, familyAlias == nil, let model = current?.trimmingCharacters(in: .whitespaces), !model.isEmpty {
            out.append(ModelChoice(argument: model.contains(" ") ? nil : model, name: Self.displayName(model), checked: true, assumed: model))
        }
        out += others.map { ModelChoice(argument: $0, name: Self.displayName($0), checked: $0 == exactConfigured, assumed: $0) }
        return out
    }

    /// A model ID typed in for `/model`, or nil when it can't be one.
    static func customModel(_ typed: String) -> String? {
        let id = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        return id.isEmpty || id.contains(where: \.isWhitespace) ? nil : id
    }
}

struct HerdrChatPage: Sendable {
    var items: [HerdrChatItem]
    var start: Int64
    var end: Int64

    init?(_ j: JSONValue?) {
        guard let j, let start = j["start"]?.double, let end = j["end"]?.double else { return nil }
        items = (j["items"]?.array ?? []).compactMap(HerdrChatItem.init)
        self.start = Int64(start)
        self.end = Int64(end)
    }
}

enum HerdrMedia {
    static let extensions: Set<String> = ["png", "jpg", "jpeg", "gif", "webp", "heic"]

    /// What RemoteImage fetches for an image the chat refers to: the
    /// backend's own `/api/herdr/image/…` URL, or a file on the Mac.
    static func url(for ref: String) -> String {
        if ref.hasPrefix("/api/") { return ref }
        var c = URLComponents()
        c.path = "/api/herdr/file"
        c.queryItems = [URLQueryItem(name: "path", value: ref)]
        return c.string ?? ref
    }

    /// Absolute image paths mentioned in a piece of text, for showing the
    /// screenshots an agent talks about. A path may follow any punctuation
    /// ("全开：/tmp/a.png") but not a word or another path, and "//" is a
    /// URL's, not a path; CJK punctuation ends one.
    static func imagePaths(in text: String) -> [String] {
        let pattern = /(?:^|[^A-Za-z0-9_.\/~\\-])(~?\/(?!\/)[^\s`)\]"'<>，。；、！？）」》]+\.(?:png|jpe?g|gif|webp|heic))(?![A-Za-z0-9_-]|\.[A-Za-z0-9])/.ignoresCase()
        var seen = Set<String>()
        return text.matches(of: pattern).compactMap { m in
            let p = String(m.output.1)
            return seen.insert(p).inserted ? p : nil
        }
    }
}

/// The prompt Claude Code suggests next. It draws it as dim text on an
/// empty prompt line (`❯ ` then SGR 2), which the transcript never sees.
enum ClaudeSuggestion {
    static func parse(ansi: String) -> String? {
        // A terminal ends its lines with "\r\n", which Swift reads as one
        // Character, so a split on "\n" alone would never split.
        for line in ansi.split(whereSeparator: \.isNewline).reversed() {
            guard line.hasPrefix("❯\u{a0}") || line.hasPrefix("❯ ") else { continue }
            let rest = line.dropFirst(2)
            // Only dim text: anything the user typed draws in plain colors.
            guard let m = rest.wholeMatch(of: /(?:\e\[0m)?\e\[2m([^\e]+)\e\[0m\s*/) else { return nil }
            let text = String(m.output.1).trimmingCharacters(in: .whitespaces)
            return text.isEmpty ? nil : text
        }
        return nil
    }
}

/// The line a working agent shows above its input box: Claude Code's
/// spinner ("✽ Compacting conversation… (40s · ↓ 2.6k tokens)", "✻ Waiting
/// for 3 background agents to finish") or Codex's "• Working (12s • esc to
/// interrupt)", the text without the counters, which the bar shows itself.
/// Compaction, hooks and waiting on agents leave no transcript item, so this
/// is the only place they show.
struct AgentStatusLine: Equatable {
    let text: String
    /// The agent's own counter in brackets ("3m 12s"): how long this step has run.
    let elapsed: TimeInterval?
    /// Counters in brackets: the spinner is running, not a finished turn's summary.
    let live: Bool

    private static let spinners: Set<Character> = ["·", "✢", "✳", "✶", "✻", "✽", "*", "•"]

    static func parse(_ screen: String) -> AgentStatusLine? {
        let edge = CharacterSet(charactersIn: "│ \u{a0}").union(.whitespaces)
        let lines = screen.split(whereSeparator: \.isNewline).map { raw in
            // herdr's side panel sits to the right of a │ on the same rows.
            let line = raw.trimmingCharacters(in: edge)
            return line.split(separator: "│", maxSplits: 1).first.map { $0.trimmingCharacters(in: edge) } ?? line
        }
        guard let input = lines.lastIndex(where: { $0.hasPrefix("❯") || $0.hasPrefix("›") }) else { return nil }
        for line in lines[..<input].reversed().prefix(8) {
            if line.isEmpty || line.hasPrefix("⎿") || line.allSatisfy({ "─━═╭╮╰╯".contains($0) }) { continue }
            guard let glyph = line.first, spinners.contains(glyph) else { return nil }
            var text = line.dropFirst().trimmingCharacters(in: .whitespaces)
            // Codex draws its output with the same bullet; only its status line can be interrupted.
            if glyph == "•", !text.contains("interrupt") { return nil }
            // Whatever box drawing shares the row (a rule, a panel's border) is not the status.
            if let box = text.firstMatch(of: /\s*[\u{2500}-\u{257F}].*$/) { text = String(text[..<box.range.lowerBound]) }
            // Cells of earlier frames can linger on the row ("… (4s · ↓ 145 tokens)    22985   else {"):
            // the status ends at its counters, or at a wide gap.
            if let closed = text.firstMatch(of: /\([^()]*(?:\d+s|interrupt|tokens)[^()]*\)/) { text = String(text[..<closed.range.upperBound]) }
            if let gap = text.firstMatch(of: /\s{3,}/) { text = String(text[..<gap.range.lowerBound]) }
            // The counters in brackets, cut off at the edge when the pane is narrow.
            var elapsed: TimeInterval?
            var live = false
            if let m = text.firstMatch(of: /\s*\(([^()]*)\)?\s*$/), m.output.1.contains(/\d+s|interrupt|tokens/) {
                elapsed = counter(String(m.output.1))
                live = true
                text = String(text[..<m.range.lowerBound])
            }
            return text.isEmpty ? nil : AgentStatusLine(text: text, elapsed: elapsed, live: live)
        }
        return nil
    }

    /// "1h 2m 3s" / "45s" at the start of the counters.
    private static func counter(_ s: String) -> TimeInterval? {
        guard let m = s.prefixMatch(of: /\s*(?:(\d+)h\s*)?(?:(\d+)m\s*)?(?:(\d+)s)?/),
              m.output.1 != nil || m.output.2 != nil || m.output.3 != nil else { return nil }
        let h = Double(m.output.1 ?? "0") ?? 0, mi = Double(m.output.2 ?? "0") ?? 0, sec = Double(m.output.3 ?? "0") ?? 0
        return (h * 60 + mi) * 60 + sec
    }
}

/// An agent the phone can start in a new tab; the raw value is its command.
enum AgentKind: String, CaseIterable, Identifiable {
    case claude
    case codex
    case pi

    var id: String { rawValue }

    var title: String {
        switch self {
        case .claude: "Claude Code"
        case .codex: "Codex"
        case .pi: "pi"
        }
    }

    /// The agent's monochrome mark in the asset catalog.
    var image: String {
        switch self {
        case .claude: "AgentClaude"
        case .codex: "AgentCodex"
        case .pi: "AgentPi"
        }
    }

    /// The agent's mark in its own colours, padded to an SF Symbol's size,
    /// for menus and pickers: there a template image takes the accent tint
    /// and fills the whole slot.
    var menuImage: String { image + "Menu" }
}

/// How the home page lists chats and spaces.
enum AgentSort: String, CaseIterable, Identifiable {
    /// The order on the Mac.
    case herdr
    /// What needs the user first.
    case status
    case name

    var id: String { rawValue }

    var title: String {
        switch self {
        case .herdr: "As on Computer"
        case .status: "Needs You First"
        case .name: "Name"
        }
    }

    var icon: String {
        switch self {
        case .herdr: "desktopcomputer"
        case .status: "exclamationmark.bubble"
        case .name: "textformat"
        }
    }
}

extension HerdrSnapshot {
    func workspaces(sortedBy sort: AgentSort) -> [HerdrWorkspace] {
        switch sort {
        case .herdr: workspaces
        case .status: workspaces.stableSorted { status(of: $0) < status(of: $1) }
        case .name: workspaces.stableSorted { $0.label.localizedStandardCompare($1.label) == .orderedAscending }
        }
    }

    func tabs(in workspace: HerdrWorkspace, sortedBy sort: AgentSort) -> [HerdrTab] {
        let tabs = tabs(in: workspace)
        switch sort {
        case .herdr: return tabs
        case .status: return tabs.stableSorted { $0.agentStatus < $1.agentStatus }
        case .name: return tabs.stableSorted { $0.displayName.localizedStandardCompare($1.displayName) == .orderedAscending }
        }
    }

    /// The most pressing status among a workspace's panes.
    private func status(of workspace: HerdrWorkspace) -> AgentStatus {
        panes.filter { $0.workspaceID == workspace.id }.map(\.agentStatus).min() ?? .unknown
    }
}

private extension Array {
    /// Sorted, ties kept in their order.
    func stableSorted(by less: (Element, Element) -> Bool) -> [Element] {
        enumerated().sorted { less($0.element, $1.element) || (!less($1.element, $0.element) && $0.offset < $1.offset) }.map(\.element)
    }
}

/// A restart of a pane's agent, as the phone follows it.
struct AgentRestart: Equatable {
    enum Phase: Equatable {
        case quitting, reopening
        /// Back, shown for a moment before the bar goes.
        case ready
        case done
        case failed(String)
    }

    var phase: Phase = .quitting
    let agentName: String
    let thenPrompt: String?
    let started = Date()
    var finished: Date?
    /// The request was cut off, so the snapshot says when it's done.
    var lost = false
    var afterItemID: String?
    var anchored = false

    var running: Bool { phase == .quitting || phase == .reopening }

    static func message(code: String?, detail: String?, name: String) -> String {
        switch code {
        case "quit_timeout": "\(name) wouldn't quit, even when it was killed."
        case "start_failed": "\(name) quit but didn't open again" + (detail.map { ": \($0)" } ?? ".")
        case "no_agent_session": "\(name) has no session to open again yet."
        case "unsupported_agent": "\(name) can't be restarted from the phone."
        case "pane_not_found": "This pane is no longer open."
        default: detail ?? "The restart didn't work."
        }
    }
}
