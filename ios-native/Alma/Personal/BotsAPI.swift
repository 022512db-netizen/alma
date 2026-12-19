// Multi-bot personal agents, collaborative bot rooms, goal blackboards,
// and group chat memberships (/api/bots, /api/groups, /api/rooms).

import Foundation

struct BotAuthorMeta: Equatable, Hashable, Sendable {
    var botId: String
    var slug: String
    var name: String
    var avatar: String?
    var color: String?

    init?(_ j: JSONValue?) {
        guard let j else { return nil }
        let id = j["botId"]?.string ?? j["id"]?.string ?? ""
        let name = j["name"]?.string ?? ""
        guard !id.isEmpty || !name.isEmpty else { return nil }
        self.botId = id
        self.slug = j["slug"]?.string ?? id
        self.name = name.isEmpty ? self.slug : name
        self.avatar = j["avatar"]?.string.flatMap { $0.isEmpty ? nil : $0 }
        self.color = j["color"]?.string.flatMap { $0.isEmpty ? nil : $0 }
    }
}

struct BotProfile: Identifiable, Equatable, Sendable {
    let id: String
    var slug: String
    var name: String
    var avatar: String?
    var color: String?
    var description: String
    var model: String?
    var workspaceId: String?
    var dmThreadId: String?
    var isDefault: Bool
    var enabled: Bool
    var dailyBudgetUsd: Double?
    var permissions: [String: PersonalRules.Mode]?
    /// Chats that belong to the bot: their messages continue its DM thread.
    var channels: [BotChannelBinding]

    init?(_ j: JSONValue) {
        guard let id = j["id"]?.string else { return nil }
        self.id = id
        slug = j["slug"]?.string ?? id
        name = j["name"]?.string ?? slug
        avatar = j["avatar"]?.string.flatMap { $0.isEmpty ? nil : $0 }
        color = j["color"]?.string.flatMap { $0.isEmpty ? nil : $0 }
        description = j["description"]?.string ?? ""
        model = j["model"]?.string.flatMap { $0.isEmpty ? nil : $0 }
        workspaceId = j["workspaceId"]?.string.flatMap { $0.isEmpty ? nil : $0 }
        dmThreadId = j["dmThreadId"]?.string.flatMap { $0.isEmpty ? nil : $0 }
        isDefault = j["isDefault"]?.bool ?? (id == "alma")
        enabled = j["enabled"]?.bool ?? true
        dailyBudgetUsd = j["dailyBudgetUsd"]?.double
        channels = (j["channels"]?.array ?? []).compactMap(BotChannelBinding.init)
        if case .object(let raw) = j["permissions"] {
            var map: [String: PersonalRules.Mode] = [:]
            for (k, v) in raw {
                if let s = v.string, let m = PersonalRules.Mode(rawValue: s) {
                    map[k] = m
                }
            }
            permissions = map.isEmpty ? nil : map
        } else {
            permissions = nil
        }
    }

    var badgeText: String {
        if let avatar, !avatar.isEmpty { return avatar }
        return String(name.prefix(1)).uppercased()
    }
}

struct BotTemplate: Identifiable, Equatable, Sendable {
    let id: String
    var name: String
    var slug: String
    var summary: String
    var avatar: String?
    var color: String?
    var model: String?

    init?(_ j: JSONValue) {
        guard let id = j["id"]?.string else { return nil }
        self.id = id
        name = j["name"]?.string ?? id
        slug = j["slug"]?.string ?? id
        summary = j["description"]?.string ?? j["summary"]?.string ?? ""
        avatar = j["avatar"]?.string.flatMap { $0.isEmpty ? nil : $0 }
        color = j["color"]?.string.flatMap { $0.isEmpty ? nil : $0 }
        model = j["model"]?.string.flatMap { $0.isEmpty ? nil : $0 }
    }
}

struct BotProposal: Identifiable, Equatable, Sendable {
    let id: String
    var name: String
    var slug: String
    var description: String
    var reason: String
    var avatar: String?
    var color: String?
    var soul: String?
    var proposedByBotId: String?
    var status: String

    init?(_ j: JSONValue) {
        guard let id = j["id"]?.string else { return nil }
        self.id = id
        let inp = j["input"] ?? j
        name = inp["name"]?.string ?? j["name"]?.string ?? "New Bot"
        slug = inp["slug"]?.string ?? j["slug"]?.string ?? ""
        description = inp["description"]?.string ?? j["description"]?.string ?? ""
        reason = j["reason"]?.string ?? ""
        avatar = (inp["avatar"]?.string ?? j["avatar"]?.string).flatMap { $0.isEmpty ? nil : $0 }
        color = (inp["color"]?.string ?? j["color"]?.string).flatMap { $0.isEmpty ? nil : $0 }
        soul = inp["soul"]?.string ?? j["soul"]?.string
        proposedByBotId = j["proposedByBotId"]?.string
        status = j["status"]?.string ?? "pending"
    }
}

struct BotGroupMembership: Identifiable, Equatable, Sendable {
    let id: String
    var botId: String
    var targetKind: String
    var platform: String
    var targetId: String
    var targetName: String
    var mode: String
    var enabled: Bool

    init?(_ j: JSONValue) {
        guard let id = j["id"]?.string else { return nil }
        self.id = id
        botId = j["botId"]?.string ?? ""
        targetKind = j["targetKind"]?.string ?? "external_group"
        platform = j["platform"]?.string ?? "telegram"
        targetId = j["targetId"]?.string ?? ""
        targetName = j["targetName"]?.string ?? targetId
        mode = j["mode"]?.string ?? "on_mention"
        enabled = j["enabled"]?.bool ?? true
    }

    var modeLabel: String {
        switch mode {
        case "active": "Active"
        case "silent": "Silent"
        default: "On @mention"
        }
    }
}

/// A Telegram/Discord/Feishu/Lark/WeChat chat that belongs to a bot: one
/// conversation with the bot in the app and in that chat (X: Ari_Yin_).
struct BotChannelBinding: Identifiable, Equatable, Sendable {
    var platform: String
    var chatId: String
    var name: String
    var botId: String

    var id: String { "\(platform):\(chatId)" }
    var displayName: String { name.isEmpty ? chatId : name }

    init?(_ j: JSONValue) {
        guard let platform = j["platform"]?.string, let chatId = j["chatId"]?.string, !chatId.isEmpty else { return nil }
        self.platform = platform
        self.chatId = chatId
        self.name = j["name"]?.string ?? ""
        self.botId = j["botId"]?.string ?? ""
    }
}

struct GroupTarget: Identifiable, Equatable, Sendable {
    var targetKind: String
    var platform: String
    var targetId: String
    var targetName: String

    var id: String { "\(targetKind):\(platform):\(targetId)" }

    init?(_ j: JSONValue) {
        guard let targetId = j["targetId"]?.string, !targetId.isEmpty else { return nil }
        self.targetKind = j["targetKind"]?.string ?? "external_group"
        self.platform = j["platform"]?.string ?? "team"
        self.targetId = targetId
        self.targetName = j["targetName"]?.string ?? targetId
    }
}

struct BotRoomMember: Identifiable, Equatable, Sendable {
    let botId: String
    var slug: String
    var name: String
    var avatar: String?
    var color: String?
    var role: String
    var muted: Bool

    var id: String { botId }

    init?(_ j: JSONValue) {
        guard let botId = j["botId"]?.string else { return nil }
        self.botId = botId
        slug = j["slug"]?.string ?? botId
        name = j["name"]?.string ?? slug
        avatar = j["avatar"]?.string.flatMap { $0.isEmpty ? nil : $0 }
        color = j["color"]?.string.flatMap { $0.isEmpty ? nil : $0 }
        role = j["role"]?.string ?? "member"
        muted = j["muted"]?.bool ?? false
    }
}

struct BotGoalDecision: Identifiable, Equatable, Sendable {
    var text: String
    var byBotId: String?
    var at: String

    var id: String { "\(at)-\(text)" }

    init?(_ j: JSONValue) {
        guard let text = j["text"]?.string, !text.isEmpty else { return nil }
        self.text = text
        byBotId = j["byBotId"]?.string
        at = j["at"]?.string ?? ""
    }
}

struct BotGoalTask: Identifiable, Equatable, Sendable {
    let id: String
    var goalId: String
    var title: String
    var description: String
    var ownerBotId: String
    var dependsOn: [String]
    var status: String
    var runId: String?
    var runThreadId: String?
    var herdrPaneId: String?
    var resultSummary: String?

    init?(_ j: JSONValue) {
        guard let id = j["id"]?.string else { return nil }
        self.id = id
        goalId = j["goalId"]?.string ?? ""
        title = j["title"]?.string ?? ""
        description = j["description"]?.string ?? ""
        ownerBotId = j["ownerBotId"]?.string ?? ""
        dependsOn = (j["dependsOn"]?.array ?? []).compactMap(\.string)
        status = j["status"]?.string ?? "todo"
        runId = j["runId"]?.string.flatMap { $0.isEmpty ? nil : $0 }
        runThreadId = j["runThreadId"]?.string.flatMap { $0.isEmpty ? nil : $0 }
        herdrPaneId = j["herdrPaneId"]?.string.flatMap { $0.isEmpty ? nil : $0 }
        resultSummary = j["resultSummary"]?.string.flatMap { $0.isEmpty ? nil : $0 }
    }
}

struct BotGoal: Identifiable, Equatable, Sendable {
    let id: String
    var roomThreadId: String
    var title: String
    var objective: String
    var acceptanceCriteria: [String]
    var decisions: [BotGoalDecision]
    var status: String
    var leadBotId: String?
    var tasks: [BotGoalTask]

    init?(_ j: JSONValue?) {
        guard let j, let id = j["id"]?.string else { return nil }
        self.id = id
        roomThreadId = j["roomThreadId"]?.string ?? ""
        title = j["title"]?.string ?? ""
        objective = j["objective"]?.string ?? ""
        acceptanceCriteria = (j["acceptanceCriteria"]?.array ?? []).compactMap(\.string)
        decisions = (j["decisions"]?.array ?? []).compactMap(BotGoalDecision.init)
        status = j["status"]?.string ?? "planning"
        leadBotId = j["leadBotId"]?.string.flatMap { $0.isEmpty ? nil : $0 }
        tasks = (j["tasks"]?.array ?? []).compactMap(BotGoalTask.init)
    }
}

struct BotRoom: Identifiable, Equatable, Sendable {
    let threadId: String
    var title: String
    var description: String
    var mode: String
    var maxConsecutiveTurns: Int
    var consecutiveBotTurns: Int
    var budgetUsd: Double?
    var spentUsd: Double
    var paused: Bool
    var pauseReason: String?
    var members: [BotRoomMember]
    var activeGoal: BotGoal?

    var id: String { threadId }

    init?(_ j: JSONValue) {
        guard let threadId = j["threadId"]?.string else { return nil }
        self.threadId = threadId
        title = j["title"]?.string ?? "Bot Room"
        description = j["description"]?.string ?? ""
        mode = j["mode"]?.string ?? "lead"
        maxConsecutiveTurns = j["maxConsecutiveTurns"]?.int ?? 8
        consecutiveBotTurns = j["runtime"]?["consecutiveBotTurns"]?.int ?? j["consecutiveBotTurns"]?.int ?? 0
        budgetUsd = j["budgetUsd"]?.double
        spentUsd = j["spentUsd"]?.double ?? 0
        paused = j["paused"]?.bool ?? false
        pauseReason = j["pauseReason"]?.string.flatMap { $0.isEmpty ? nil : $0 }
        members = (j["members"]?.array ?? []).compactMap(BotRoomMember.init)
        activeGoal = BotGoal(j["goal"] ?? j["activeGoal"])
    }

}

/// The name a room left unnamed takes, from its bots' names in the order
/// picked: "Ada", "Ada & Bo", "Ada, Bo & Cy", "Ada, Bo & 3 more" — the
/// desktop's New room and Android name it the same way.
func botGroupRoomTitle(_ names: [String]) -> String {
    switch names.count {
    case 0: return ""
    case 1: return names[0]
    case 2: return String(format: String(localized: "%@ & %@"), names[0], names[1])
    case 3: return String(format: String(localized: "%@, %@ & %@"), names[0], names[1], names[2])
    default: return String(format: String(localized: "%@, %@ & %lld more"), names[0], names[1], names.count - 2)
    }
}

extension AlmaAPI {
    /// nil when the Mac's Alma predates multi-bot support (404).
    func botsOverview() async throws -> (bots: [BotProfile], templates: [BotTemplate], proposals: [BotProposal])? {
        let r = try await backend.get("/api/bots?all=1")
        if r.status == 404 { return nil }
        let j = try check(r).json
        let bots = (j?["bots"]?.array ?? []).compactMap(BotProfile.init)
        let proposals = (j?["proposals"]?.array ?? []).compactMap(BotProposal.init)
        var templates = (j?["templates"]?.array ?? []).compactMap(BotTemplate.init)
        if templates.isEmpty {
            let tr = try? await backend.get("/api/bots/templates")
            if let tr, tr.status >= 200 && tr.status < 300 {
                templates = (tr.json?["templates"]?.array ?? []).compactMap(BotTemplate.init)
            }
        }
        return (bots, templates, proposals)
    }

    func botDetail(_ id: String) async throws -> (bot: BotProfile, soul: String, groups: [BotGroupMembership]) {
        let enc = id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id
        let j = try check(await backend.get("/api/bots/\(enc)")).json
        guard let bot = (j?["bot"] ?? j).flatMap(BotProfile.init) else {
            throw APIError(status: 500, message: "Bad bot payload")
        }
        let soul = j?["soul"]?.string ?? ""
        let groups = (j?["groups"]?.array ?? []).compactMap(BotGroupMembership.init)
        return (bot, soul, groups)
    }

    @discardableResult
    func createBot(_ body: JSONValue) async throws -> BotProfile {
        let j = try check(await backend.post("/api/bots", json: body)).json
        guard let bot = j.flatMap(BotProfile.init) else { throw APIError(status: 500, message: "Bad bot payload") }
        return bot
    }

    @discardableResult
    func createBotFromTemplate(_ templateId: String) async throws -> BotProfile {
        let j = try check(await backend.post("/api/bots/from-template", json: ["templateId": .string(templateId)])).json
        guard let bot = j.flatMap(BotProfile.init) else { throw APIError(status: 500, message: "Bad bot payload") }
        return bot
    }

    @discardableResult
    func updateBot(_ id: String, body: JSONValue) async throws -> BotProfile {
        let j = try check(await backend.put("/api/bots/\(id)", json: body)).json
        guard let bot = j.flatMap(BotProfile.init) else { throw APIError(status: 500, message: "Bad bot payload") }
        return bot
    }

    func deleteBot(_ id: String) async throws {
        _ = try check(await backend.delete("/api/bots/\(id)"))
    }

    func updateBotSoul(_ id: String, content: String) async throws {
        _ = try check(await backend.put("/api/bots/\(id)/soul", json: ["content": .string(content)]))
    }

    func openBotDM(_ id: String) async throws -> String {
        let j = try check(await backend.post("/api/bots/\(id)/dm", json: .object([:]))).json
        guard let tid = j?["threadId"]?.string, !tid.isEmpty else {
            throw APIError(status: 500, message: "Missing DM threadId")
        }
        return tid
    }

    func decideBotProposal(_ id: String, approve: Bool) async throws {
        _ = try check(await backend.post("/api/bots/proposals/\(id)", json: ["decision": .string(approve ? "approve" : "deny")]))
    }

    func groupTargets() async throws -> (targets: [GroupTarget], memberships: [BotGroupMembership], bindings: [BotChannelBinding]) {
        let r = try await backend.get("/api/groups/targets")
        if r.status == 404 { return ([], [], []) }
        let j = try check(r).json
        return (
            (j?["targets"]?.array ?? []).compactMap(GroupTarget.init),
            (j?["memberships"]?.array ?? []).compactMap(BotGroupMembership.init),
            (j?["bindings"]?.array ?? []).compactMap(BotChannelBinding.init)
        )
    }

    /// Makes the chat belong to the bot (taking it from any other bot).
    @discardableResult
    func bindBotChannel(_ botId: String, platform: String, chatId: String, name: String) async throws -> BotProfile {
        let enc = botId.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? botId
        let j = try check(await backend.post("/api/bots/\(enc)/channels", json: .object([
            "platform": .string(platform), "chatId": .string(chatId), "name": .string(name),
        ]))).json
        guard let bot = j.flatMap(BotProfile.init) else { throw APIError(status: 500, message: "Bad bot payload") }
        return bot
    }

    /// Lets the chat go back to a thread of its own.
    func unbindBotChannel(_ botId: String, platform: String, chatId: String) async throws {
        let enc = botId.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? botId
        var q = URLComponents()
        q.queryItems = [URLQueryItem(name: "platform", value: platform), URLQueryItem(name: "chatId", value: chatId)]
        _ = try check(await backend.delete("/api/bots/\(enc)/channels?\(q.percentEncodedQuery ?? "")"))
    }

    @discardableResult
    func joinBotGroup(_ botId: String, body: JSONValue) async throws -> BotGroupMembership {
        let j = try check(await backend.post("/api/bots/\(botId)/groups", json: body)).json
        guard let m = j.flatMap(BotGroupMembership.init) else { throw APIError(status: 500, message: "Bad group membership") }
        return m
    }

    func leaveBotGroup(_ botId: String, targetOrMembershipId: String) async throws {
        let enc = targetOrMembershipId.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? targetOrMembershipId
        _ = try check(await backend.delete("/api/bots/\(botId)/groups/\(enc)"))
    }

    func rooms() async throws -> [BotRoom] {
        let r = try await backend.get("/api/rooms")
        if r.status == 404 { return [] }
        let j = try check(r).json
        return (j?["rooms"]?.array ?? []).compactMap(BotRoom.init)
    }

    @discardableResult
    func createRoom(_ body: JSONValue) async throws -> BotRoom {
        let j = try check(await backend.post("/api/rooms", json: body)).json
        guard let room = j.flatMap(BotRoom.init) else { throw APIError(status: 500, message: "Bad room payload") }
        return room
    }

    @discardableResult
    func updateRoom(_ threadId: String, body: JSONValue) async throws -> BotRoom {
        let j = try check(await backend.put("/api/rooms/\(threadId)", json: body)).json
        guard let room = j.flatMap(BotRoom.init) else { throw APIError(status: 500, message: "Bad room payload") }
        return room
    }

    func deleteRoom(_ threadId: String, deleteThread: Bool = false) async throws {
        let suffix = deleteThread ? "?deleteThread=1" : ""
        _ = try check(await backend.delete("/api/rooms/\(threadId)\(suffix)"))
    }

    @discardableResult
    func addRoomMember(_ threadId: String, botId: String, role: String = "member") async throws -> BotRoom {
        let j = try check(await backend.post("/api/rooms/\(threadId)/members", json: ["botId": .string(botId), "role": .string(role)])).json
        guard let room = j.flatMap(BotRoom.init) else { throw APIError(status: 500, message: "Bad room payload") }
        return room
    }

    @discardableResult
    func removeRoomMember(_ threadId: String, botId: String) async throws -> BotRoom {
        let j = try check(await backend.delete("/api/rooms/\(threadId)/members/\(botId)")).json
        guard let room = j.flatMap(BotRoom.init) else { throw APIError(status: 500, message: "Bad room payload") }
        return room
    }

    @discardableResult
    func pauseRoom(_ threadId: String) async throws -> BotRoom {
        let j = try check(await backend.post("/api/rooms/\(threadId)/pause", json: .object([:]))).json
        guard let room = j.flatMap(BotRoom.init) else { throw APIError(status: 500, message: "Bad room payload") }
        return room
    }

    @discardableResult
    func resumeRoom(_ threadId: String) async throws -> BotRoom {
        let j = try check(await backend.post("/api/rooms/\(threadId)/resume", json: .object([:]))).json
        guard let room = j.flatMap(BotRoom.init) else { throw APIError(status: 500, message: "Bad room payload") }
        return room
    }

    @discardableResult
    func setRoomGoal(_ threadId: String, body: JSONValue) async throws -> BotGoal {
        let j = try check(await backend.put("/api/rooms/\(threadId)/goal", json: body)).json
        guard let goal = BotGoal(j) else { throw APIError(status: 500, message: "Bad goal payload") }
        return goal
    }

    @discardableResult
    func updateRoomGoalStatus(_ threadId: String, status: String) async throws -> BotGoal {
        let j = try check(await backend.post("/api/rooms/\(threadId)/goal/status", json: ["status": .string(status)])).json
        guard let goal = BotGoal(j) else { throw APIError(status: 500, message: "Bad goal payload") }
        return goal
    }

    @discardableResult
    func startRoomGoal(_ threadId: String) async throws -> BotGoal {
        let j = try check(await backend.post("/api/rooms/\(threadId)/goal/start", json: .object([:]))).json
        guard let goal = BotGoal(j?["goal"] ?? j) else { throw APIError(status: 500, message: "Bad goal payload") }
        return goal
    }

    @discardableResult
    func addRoomGoalTask(_ threadId: String, body: JSONValue) async throws -> BotGoalTask {
        let j = try check(await backend.post("/api/rooms/\(threadId)/goal/tasks", json: body)).json
        guard let task = j.flatMap(BotGoalTask.init) else { throw APIError(status: 500, message: "Bad task payload") }
        return task
    }

    @discardableResult
    func updateRoomGoalTask(_ threadId: String, taskId: String, body: JSONValue) async throws -> BotGoalTask {
        let j = try check(await backend.put("/api/rooms/\(threadId)/goal/tasks/\(taskId)", json: body)).json
        guard let task = j.flatMap(BotGoalTask.init) else { throw APIError(status: 500, message: "Bad task payload") }
        return task
    }
}
