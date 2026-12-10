import SwiftUI

/// One model GET /api/herdr/models?agent= lists: its id (what the agent's
/// `--model` takes), the name the agent shows for it, the group it is
/// listed under (pi's provider), what its catalog says of it, and the
/// thinking levels it takes where they are its own.
struct AgentLaunchModel: Identifiable, Hashable, Sendable {
    let id: String
    var label: String?
    var group: String?
    var description: String?
    /// nil: the agent's levels; empty: a model that doesn't think.
    var efforts: [String]?
    var defaultEffort: String?

    init(id: String, label: String? = nil, group: String? = nil, description: String? = nil, efforts: [String]? = nil, defaultEffort: String? = nil) {
        self.id = id
        self.label = label
        self.group = group
        self.description = description
        self.efforts = efforts
        self.defaultEffort = defaultEffort
    }

    init?(_ j: JSONValue) {
        guard let id = j["id"]?.string, AgentLaunch.validModel(id) else { return nil }
        self.id = id
        label = Self.text(j["label"])
        group = Self.text(j["group"])
        description = Self.text(j["description"])
        efforts = j["efforts"]?.array.map { $0.compactMap(\.string).filter { !$0.isEmpty } }
        defaultEffort = Self.text(j["defaultEffort"])
    }

    /// The label, else the id.
    var name: String { label ?? id }

    private static func text(_ j: JSONValue?) -> String? {
        guard let s = j?.string?.trimmingCharacters(in: .whitespacesAndNewlines), !s.isEmpty else { return nil }
        return s
    }
}

/// What GET /api/herdr/models says of starting an agent on a model and a
/// thinking level: the models, the levels the agent takes, and the
/// arguments that pick them (`{model}` and `{effort}` stand for the picks,
/// e.g. Codex's `["-c", "model_reasoning_effort={effort}"]`). A host that
/// says nothing of `launch` (an older Alma, or an agent with no flag for
/// it: OpenCode, Amp, Devin) leaves both templates empty, and a new chat
/// offers no pickers (desktop: herdr.AgentLaunch).
struct AgentLaunch: Equatable, Sendable {
    var models: [AgentLaunchModel] = []
    var efforts: [String] = []
    var modelArgs: [String] = []
    var effortArgs: [String] = []

    init(models: [AgentLaunchModel] = [], efforts: [String] = [], modelArgs: [String] = [], effortArgs: [String] = []) {
        self.models = models
        self.efforts = efforts
        self.modelArgs = modelArgs.contains { $0.contains("{model}") } ? modelArgs : []
        self.effortArgs = effortArgs.contains { $0.contains("{effort}") } ? effortArgs : []
    }

    /// The route's answer; an old host's `{models:[…]}` reads as no launch.
    init(_ j: JSONValue?) {
        var seen = Set<String>()
        let models = (j?["models"]?.array ?? []).compactMap(AgentLaunchModel.init).filter { seen.insert($0.id).inserted }
        let strings = { (v: JSONValue?) in (v?.array ?? []).compactMap(\.string).filter { !$0.isEmpty } }
        let launch = j?["launch"]
        self.init(models: models, efforts: strings(j?["efforts"]), modelArgs: strings(launch?["model"]), effortArgs: strings(launch?["effort"]))
    }

    var canPickModel: Bool { !modelArgs.isEmpty }
    /// Whether a new chat shows any picker.
    var canPick: Bool { canPickModel || !effortArgs.isEmpty }

    func model(_ id: String?) -> AgentLaunchModel? {
        guard let id else { return nil }
        return models.first { $0.id == id }
    }

    /// The levels `model` takes (nil: the agent's default model): its own
    /// where the host lists them, else the agent's; none when the agent
    /// can't be started on one.
    func efforts(for model: String?) -> [String] {
        guard !effortArgs.isEmpty else { return [] }
        return self.model(model)?.efforts ?? efforts
    }

    /// Whether `id` can go on the agent's command line as one word, and not
    /// be read as a flag.
    static func validModel(_ id: String) -> Bool {
        !id.isEmpty && id.count <= 200 && !id.hasPrefix("-") && !id.unicodeScalars.contains {
            CharacterSet.whitespacesAndNewlines.contains($0) || CharacterSet.controlCharacters.contains($0)
        }
    }

    /// The arguments that start the agent on `model` at `effort` (nil: its
    /// default), to follow any others `agent.start` is given. A model that
    /// can't be one word, or a level the model doesn't take, is left out.
    func args(model: String?, effort: String?) -> [String] {
        var out: [String] = []
        if let model, canPickModel, Self.validModel(model) {
            out += modelArgs.map { $0.replacingOccurrences(of: "{model}", with: model) }
        }
        if let effort, efforts(for: model).contains(effort) {
            out += effortArgs.map { $0.replacingOccurrences(of: "{effort}", with: effort) }
        }
        return out
    }

    /// The models by group, groups in the order the host lists them; the
    /// ungrouped ones first, under no heading.
    var sections: [(group: String?, models: [AgentLaunchModel])] {
        var order: [String?] = []
        var by: [String?: [AgentLaunchModel]] = [:]
        for m in models {
            if by[m.group] == nil { order.append(m.group) }
            by[m.group, default: []].append(m)
        }
        if let i = order.firstIndex(where: { $0 == nil }), i > 0 { order.insert(order.remove(at: i), at: 0) }
        return order.map { ($0, by[$0] ?? []) }
    }

    /// Whether a model matches what is typed in the picker's search field.
    static func matches(_ m: AgentLaunchModel, _ query: String) -> Bool {
        let q = query.trimmingCharacters(in: .whitespaces)
        guard !q.isEmpty else { return true }
        return [m.id, m.label, m.group].contains { $0?.localizedCaseInsensitiveContains(q) == true }
    }

    /// A thinking level as the pickers say it.
    static func effortName(_ level: String) -> String {
        switch level {
        case "off": String(localized: "Off")
        case "none": String(localized: "None")
        case "minimal": String(localized: "Minimal")
        case "low": String(localized: "Low")
        case "medium": String(localized: "Medium")
        case "high": String(localized: "High")
        case "xhigh": String(localized: "Extra high")
        case "max": String(localized: "Max")
        case "ultra": String(localized: "Ultra")
        case "auto": String(localized: "Auto")
        default: level.prefix(1).uppercased() + level.dropFirst()
        }
    }
}

/// The model and level a new chat of one agent starts on, remembered per
/// agent (UserDefaults `herdr.launch.<agent>`); nil is the agent's own
/// default (no flag).
struct AgentLaunchPick: Codable, Equatable, Sendable {
    var model: String?
    var effort: String?
    /// The model was typed in, not picked from the host's list: kept even
    /// where the host doesn't list it.
    var custom = false

    static func key(_ agent: String) -> String { "herdr.launch.\(agent)" }

    static func saved(_ agent: String, in defaults: UserDefaults = .standard) -> AgentLaunchPick {
        guard let data = defaults.data(forKey: key(agent)),
              let pick = try? JSONDecoder().decode(AgentLaunchPick.self, from: data) else { return AgentLaunchPick() }
        return pick
    }

    func save(_ agent: String, in defaults: UserDefaults = .standard) {
        if self == AgentLaunchPick() {
            defaults.removeObject(forKey: Self.key(agent))
        } else if let data = try? JSONEncoder().encode(self) {
            defaults.set(data, forKey: Self.key(agent))
        }
    }

    /// The pick as this host can take it: a remembered model only while the
    /// host still lists it (a typed one while it is one word), a level only
    /// where the model takes it.
    func applied(to launch: AgentLaunch) -> AgentLaunchPick {
        var out = self
        if let m = model {
            let keep = launch.canPickModel && (launch.model(m) != nil || (custom && AgentLaunch.validModel(m)))
            if !keep { out.model = nil; out.custom = false }
        } else {
            out.custom = false
        }
        if let e = effort, !launch.efforts(for: out.model).contains(e) { out.effort = nil }
        return out
    }
}

/// A new chat's model and thinking level, picked before its first message
/// (the lazy page's composer, WorktreeCreatingView). The host is asked once
/// for its list; until it answers, or when it has nothing to offer,
/// nothing is shown and the agent starts on its own defaults.
@MainActor @Observable
final class AgentLaunchPicker {
    let agent: AgentKind
    private(set) var launch: AgentLaunch?
    private(set) var pick = AgentLaunchPick()
    @ObservationIgnored private let defaults: UserDefaults
    @ObservationIgnored private let load: (() async -> AgentLaunch?)?
    @ObservationIgnored private var loading: Task<Void, Never>?

    init(agent: AgentKind, defaults: UserDefaults = .standard, launch: AgentLaunch? = nil, load: (() async -> AgentLaunch?)? = nil) {
        self.agent = agent
        self.defaults = defaults
        self.load = load
        if let launch { took(launch) }
    }

    /// Asks the host for its list, once.
    func start() {
        guard launch == nil, loading == nil, let load else { return }
        loading = Task { [weak self] in
            let got = await load()
            guard let self else { return }
            if let got { withAnimation(Motion.enter) { self.took(got) } }
        }
    }

    private func took(_ l: AgentLaunch) {
        launch = l
        pick = AgentLaunchPick.saved(agent.rawValue, in: defaults).applied(to: l)
    }

    var shown: Bool { launch?.canPick == true }
    var showsModel: Bool { launch?.canPickModel == true }
    /// The levels the picked model takes; empty hides the level picker.
    var efforts: [String] { launch?.efforts(for: pick.model) ?? [] }

    var modelName: String {
        guard let m = pick.model else { return String(localized: "Default") }
        return launch?.model(m)?.name ?? m
    }

    var effortName: String { pick.effort.map(AgentLaunch.effortName) ?? String(localized: "Default") }

    /// The arguments the picks add to `agent.start`.
    var args: [String] { launch?.args(model: pick.model, effort: pick.effort) ?? [] }

    func choose(model: String?, custom: Bool = false) {
        guard let launch else { return }
        var next = pick
        next.model = model.flatMap { AgentLaunch.validModel($0) ? $0 : nil }
        next.custom = next.model != nil && custom && launch.model(next.model) == nil
        // A level the new model doesn't take goes back to its default.
        if let e = next.effort, !launch.efforts(for: next.model).contains(e) { next.effort = nil }
        set(next)
    }

    func choose(effort: String?) {
        var next = pick
        next.effort = effort.flatMap { efforts.contains($0) ? $0 : nil }
        set(next)
    }

    private func set(_ next: AgentLaunchPick) {
        guard next != pick else { return }
        pick = next
        next.save(agent.rawValue, in: defaults)
    }
}
