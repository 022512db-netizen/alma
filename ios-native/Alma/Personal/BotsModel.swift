// Live multi-bot, room, group-membership, and speaking-bot state kept in sync
// with the Mac over /ws/threads events (`bot_state_changed`, `room_state_changed`,
// `thread_generating`).

import Foundation
import Observation

@MainActor
@Observable
final class BotsModel {
    private(set) var bots: [BotProfile] = []
    private(set) var templates: [BotTemplate] = []
    private(set) var proposals: [BotProposal] = []
    private(set) var rooms: [BotRoom] = []
    private(set) var groupTargets: [GroupTarget] = []
    private(set) var groupMemberships: [BotGroupMembership] = []
    private(set) var channelBindings: [BotChannelBinding] = []
    private(set) var speakingByThread: [String: BotAuthorMeta] = [:]
    private(set) var supported = true
    private(set) var loaded = false
    private(set) var lastError: String?

    private var reloadTask: Task<Void, Never>?

    var pendingProposals: [BotProposal] {
        proposals.filter { $0.status == "pending" }
    }

    #if DEBUG
    /// Bots with no Mac behind them (ALMA_DEV_SCREEN=bots); a delete
    /// drops the row here instead of asking the server.
    private(set) var devSeeded = false
    func devSeed(_ bots: [BotProfile], rooms: [BotRoom] = []) {
        self.bots = bots
        self.rooms = rooms
        devSeeded = true
        loaded = true
    }
    func devDelete(_ id: String) { bots.removeAll { $0.id == id } }
    #endif

    func room(for threadId: String) -> BotRoom? {
        rooms.first { $0.threadId == threadId }
    }

    func bot(for id: String) -> BotProfile? {
        bots.first { $0.id == id || $0.slug == id }
    }

    func memberships(for botId: String) -> [BotGroupMembership] {
        groupMemberships.filter { $0.botId == botId }
    }

    func speakingBot(for threadId: String) -> BotAuthorMeta? {
        speakingByThread[threadId]
    }

    func handleThreadGenerating(threadId: String, isGenerating: Bool, data: JSONValue) {
        if !isGenerating {
            speakingByThread.removeValue(forKey: threadId)
            return
        }
        if let author = BotAuthorMeta(data["botAuthor"]) {
            speakingByThread[threadId] = author
        } else if let botId = data["botId"]?.string, !botId.isEmpty {
            let name = data["botName"]?.string ?? bot(for: botId)?.name ?? botId
            let slug = data["botSlug"]?.string ?? bot(for: botId)?.slug ?? botId
            let existing = bot(for: botId)
            speakingByThread[threadId] = BotAuthorMeta(
                .object([
                    "botId": .string(botId),
                    "slug": .string(slug),
                    "name": .string(name),
                    "avatar": .string(existing?.avatar ?? ""),
                    "color": .string(existing?.color ?? ""),
                ])
            )
        }
    }

    func scheduleRefresh(_ api: AlmaAPI?) {
        reloadTask?.cancel()
        reloadTask = Task { [weak self] in
            await self?.refresh(api)
        }
    }

    func refresh(_ api: AlmaAPI?) async {
        guard let api else { return }
        do {
            guard let overview = try await api.botsOverview() else {
                supported = false
                loaded = true
                return
            }
            supported = true
            async let roomsReq = api.rooms()
            async let groupsReq = api.groupTargets()
            let (fetchedRooms, fetchedGroups) = try await (roomsReq, groupsReq)
            bots = overview.bots
            templates = overview.templates
            proposals = overview.proposals
            rooms = fetchedRooms
            groupTargets = fetchedGroups.targets
            groupMemberships = fetchedGroups.memberships
            channelBindings = fetchedGroups.bindings
            lastError = nil
            loaded = true
        } catch is CancellationError {
            return
        } catch {
            lastError = error.localizedDescription
        }
    }

    func clear() {
        reloadTask?.cancel()
        reloadTask = nil
        bots = []
        templates = []
        proposals = []
        rooms = []
        groupTargets = []
        groupMemberships = []
        channelBindings = []
        speakingByThread = [:]
        loaded = false
        lastError = nil
    }
}
