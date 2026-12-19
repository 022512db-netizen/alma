// Multi-bot personal agents, collaborative bot rooms, goal blackboards,
// and group chat memberships (/api/bots, /api/groups, /api/rooms).
// Port of ios-native/Alma/Personal/BotsAPI.swift.

package me.yetone.alma.personal

import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.networking.ApiError
import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.L10n
import java.net.URLEncoder

data class BotAuthorMeta(
    val botId: String,
    val slug: String,
    val name: String,
    val avatar: String?,
    val color: String?,
) {
    val badgeText: String
        get() = avatar?.takeIf { it.isNotEmpty() } ?: name.take(1).uppercase().ifEmpty { "B" }

    companion object {
        fun from(j: JsonValue?): BotAuthorMeta? {
            j ?: return null
            val id = j["botId"]?.string ?: j["id"]?.string ?: ""
            val name = j["name"]?.string ?: ""
            if (id.isEmpty() && name.isEmpty()) return null
            val slug = j["slug"]?.string ?: id
            return BotAuthorMeta(
                botId = id,
                slug = slug,
                name = name.ifEmpty { slug },
                avatar = j["avatar"]?.string?.takeIf { it.isNotEmpty() },
                color = j["color"]?.string?.takeIf { it.isNotEmpty() },
            )
        }
    }
}

data class BotProfile(
    val id: String,
    val slug: String,
    val name: String,
    val avatar: String?,
    val color: String?,
    val description: String,
    val model: String?,
    val workspaceId: String?,
    val dmThreadId: String?,
    val isDefault: Boolean,
    val enabled: Boolean,
    val dailyBudgetUsd: Double?,
    val permissions: Map<String, PersonalRules.Mode>?,
    /** Chats that belong to the bot: their messages continue its DM thread. */
    val channels: List<BotChannelBinding> = emptyList(),
) {
    val badgeText: String
        get() = avatar?.takeIf { it.isNotEmpty() } ?: name.take(1).uppercase().ifEmpty { "B" }

    companion object {
        fun from(j: JsonValue): BotProfile? {
            val id = j["id"]?.string ?: return null
            val slug = j["slug"]?.string ?: id
            val rawPerms = j["permissions"]?.obj
            val perms = rawPerms?.mapNotNull { (k, v) ->
                val raw = v.string ?: return@mapNotNull null
                val mode = PersonalRules.Mode.entries.firstOrNull { it.raw == raw } ?: return@mapNotNull null
                k to mode
            }?.toMap()?.takeIf { it.isNotEmpty() }
            return BotProfile(
                id = id,
                slug = slug,
                name = j["name"]?.string ?: slug,
                avatar = j["avatar"]?.string?.takeIf { it.isNotEmpty() },
                color = j["color"]?.string?.takeIf { it.isNotEmpty() },
                description = j["description"]?.string ?: "",
                model = j["model"]?.string?.takeIf { it.isNotEmpty() },
                workspaceId = j["workspaceId"]?.string?.takeIf { it.isNotEmpty() },
                dmThreadId = j["dmThreadId"]?.string?.takeIf { it.isNotEmpty() },
                isDefault = j["isDefault"]?.bool ?: (id == "alma"),
                enabled = j["enabled"]?.bool ?: true,
                dailyBudgetUsd = j["dailyBudgetUsd"]?.double,
                permissions = perms,
                channels = j["channels"]?.array.orEmpty().mapNotNull { BotChannelBinding.from(it) },
            )
        }
    }
}

/**
 * A Telegram/Discord/Feishu/Lark/WeChat chat that belongs to a bot: one
 * conversation with the bot in the app and in that chat (X: Ari_Yin_).
 */
data class BotChannelBinding(
    val platform: String,
    val chatId: String,
    val name: String,
    val botId: String,
) {
    val id: String get() = "$platform:$chatId"
    val displayName: String get() = name.ifEmpty { chatId }

    companion object {
        fun from(j: JsonValue): BotChannelBinding? {
            val platform = j["platform"]?.string ?: return null
            val chatId = j["chatId"]?.string?.takeIf { it.isNotEmpty() } ?: return null
            return BotChannelBinding(platform, chatId, j["name"]?.string ?: "", j["botId"]?.string ?: "")
        }
    }
}

data class BotTemplate(
    val id: String,
    val name: String,
    val slug: String,
    val summary: String,
    val avatar: String?,
    val color: String?,
    val model: String?,
) {
    companion object {
        fun from(j: JsonValue): BotTemplate? {
            val id = j["id"]?.string ?: return null
            return BotTemplate(
                id = id,
                name = j["name"]?.string ?: id,
                slug = j["slug"]?.string ?: id,
                summary = j["description"]?.string ?: j["summary"]?.string ?: "",
                avatar = j["avatar"]?.string?.takeIf { it.isNotEmpty() },
                color = j["color"]?.string?.takeIf { it.isNotEmpty() },
                model = j["model"]?.string?.takeIf { it.isNotEmpty() },
            )
        }
    }
}

data class BotProposal(
    val id: String,
    val name: String,
    val slug: String,
    val description: String,
    val reason: String,
    val avatar: String?,
    val color: String?,
    val soul: String?,
    val proposedByBotId: String?,
    val status: String,
) {
    companion object {
        fun from(j: JsonValue): BotProposal? {
            val id = j["id"]?.string ?: return null
            val inp = j["input"] ?: j
            return BotProposal(
                id = id,
                name = inp["name"]?.string ?: j["name"]?.string ?: "New Bot",
                slug = inp["slug"]?.string ?: j["slug"]?.string ?: "",
                description = inp["description"]?.string ?: j["description"]?.string ?: "",
                reason = j["reason"]?.string ?: "",
                avatar = (inp["avatar"]?.string ?: j["avatar"]?.string)?.takeIf { it.isNotEmpty() },
                color = (inp["color"]?.string ?: j["color"]?.string)?.takeIf { it.isNotEmpty() },
                soul = inp["soul"]?.string ?: j["soul"]?.string,
                proposedByBotId = j["proposedByBotId"]?.string,
                status = j["status"]?.string ?: "pending",
            )
        }
    }
}

data class BotGroupMembership(
    val id: String,
    val botId: String,
    val targetKind: String,
    val platform: String,
    val targetId: String,
    val targetName: String,
    val mode: String,
    val enabled: Boolean,
) {
    val modeLabel: String
        get() = when (mode) {
            "active" -> "Active"
            "silent" -> "Silent"
            else -> "On @mention"
        }

    companion object {
        fun from(j: JsonValue): BotGroupMembership? {
            val id = j["id"]?.string ?: return null
            val targetId = j["targetId"]?.string ?: ""
            return BotGroupMembership(
                id = id,
                botId = j["botId"]?.string ?: "",
                targetKind = j["targetKind"]?.string ?: "external_group",
                platform = j["platform"]?.string ?: "telegram",
                targetId = targetId,
                targetName = j["targetName"]?.string?.takeIf { it.isNotEmpty() } ?: targetId,
                mode = j["mode"]?.string ?: "on_mention",
                enabled = j["enabled"]?.bool ?: true,
            )
        }
    }
}

data class GroupTarget(
    val targetKind: String,
    val platform: String,
    val targetId: String,
    val targetName: String,
) {
    val id: String get() = "$targetKind:$platform:$targetId"

    companion object {
        fun from(j: JsonValue): GroupTarget? {
            val targetId = j["targetId"]?.string?.takeIf { it.isNotEmpty() } ?: return null
            return GroupTarget(
                targetKind = j["targetKind"]?.string ?: "external_group",
                platform = j["platform"]?.string ?: "team",
                targetId = targetId,
                targetName = j["targetName"]?.string?.takeIf { it.isNotEmpty() } ?: targetId,
            )
        }
    }
}

data class BotRoomMember(
    val botId: String,
    val slug: String,
    val name: String,
    val avatar: String?,
    val color: String?,
    val role: String,
) {
    val badgeText: String
        get() = avatar?.takeIf { it.isNotEmpty() } ?: name.take(1).uppercase().ifEmpty { "B" }

    companion object {
        fun from(j: JsonValue): BotRoomMember? {
            val botId = j["botId"]?.string ?: return null
            val slug = j["slug"]?.string ?: botId
            return BotRoomMember(
                botId = botId,
                slug = slug,
                name = j["name"]?.string ?: slug,
                avatar = j["avatar"]?.string?.takeIf { it.isNotEmpty() },
                color = j["color"]?.string?.takeIf { it.isNotEmpty() },
                role = j["role"]?.string ?: "member",
            )
        }
    }
}

data class BotGoalDecision(
    val text: String,
    val byBotId: String?,
    val at: String,
) {
    companion object {
        fun from(j: JsonValue): BotGoalDecision? {
            val text = j["text"]?.string?.takeIf { it.isNotEmpty() } ?: return null
            return BotGoalDecision(
                text = text,
                byBotId = j["byBotId"]?.string,
                at = j["at"]?.string ?: "",
            )
        }
    }
}

data class BotGoalTask(
    val id: String,
    val goalId: String,
    val title: String,
    val description: String,
    val ownerBotId: String,
    val dependsOn: List<String>,
    val status: String,
    val runId: String?,
    val runThreadId: String?,
    val herdrPaneId: String?,
    val resultSummary: String?,
) {
    companion object {
        fun from(j: JsonValue): BotGoalTask? {
            val id = j["id"]?.string ?: return null
            return BotGoalTask(
                id = id,
                goalId = j["goalId"]?.string ?: "",
                title = j["title"]?.string ?: "",
                description = j["description"]?.string ?: "",
                ownerBotId = j["ownerBotId"]?.string ?: "",
                dependsOn = j["dependsOn"]?.array.orEmpty().mapNotNull { it.string },
                status = j["status"]?.string ?: "todo",
                runId = j["runId"]?.string?.takeIf { it.isNotEmpty() },
                runThreadId = j["runThreadId"]?.string?.takeIf { it.isNotEmpty() },
                herdrPaneId = j["herdrPaneId"]?.string?.takeIf { it.isNotEmpty() },
                resultSummary = j["resultSummary"]?.string?.takeIf { it.isNotEmpty() },
            )
        }
    }
}

data class BotGoal(
    val id: String,
    val roomThreadId: String,
    val title: String,
    val objective: String,
    val acceptanceCriteria: List<String>,
    val decisions: List<BotGoalDecision>,
    val status: String,
    val leadBotId: String?,
    val tasks: List<BotGoalTask>,
) {
    companion object {
        fun from(j: JsonValue?): BotGoal? {
            val id = j?.get("id")?.string ?: return null
            return BotGoal(
                id = id,
                roomThreadId = j["roomThreadId"]?.string ?: "",
                title = j["title"]?.string ?: "",
                objective = j["objective"]?.string ?: "",
                acceptanceCriteria = j["acceptanceCriteria"]?.array.orEmpty().mapNotNull { it.string },
                decisions = j["decisions"]?.array.orEmpty().mapNotNull { BotGoalDecision.from(it) },
                status = j["status"]?.string ?: "planning",
                leadBotId = j["leadBotId"]?.string?.takeIf { it.isNotEmpty() },
                tasks = j["tasks"]?.array.orEmpty().mapNotNull { BotGoalTask.from(it) },
            )
        }
    }
}

data class BotRoom(
    val threadId: String,
    val title: String,
    val description: String,
    val mode: String,
    val maxConsecutiveTurns: Int,
    val consecutiveBotTurns: Int,
    val budgetUsd: Double?,
    val spentUsd: Double,
    val paused: Boolean,
    val pauseReason: String?,
    val members: List<BotRoomMember>,
    val activeGoal: BotGoal?,
) {
    companion object {
        fun from(j: JsonValue): BotRoom? {
            val threadId = j["threadId"]?.string ?: return null
            return BotRoom(
                threadId = threadId,
                title = j["title"]?.string ?: "Bot Room",
                description = j["description"]?.string ?: "",
                mode = j["mode"]?.string ?: "lead",
                maxConsecutiveTurns = j["maxConsecutiveTurns"]?.int ?: 8,
                consecutiveBotTurns = j["runtime"]?.get("consecutiveBotTurns")?.int ?: j["consecutiveBotTurns"]?.int ?: 0,
                budgetUsd = j["budgetUsd"]?.double,
                spentUsd = j["spentUsd"]?.double ?: 0.0,
                paused = j["paused"]?.bool ?: false,
                pauseReason = j["pauseReason"]?.string?.takeIf { it.isNotEmpty() },
                members = j["members"]?.array.orEmpty().mapNotNull { BotRoomMember.from(it) },
                activeGoal = BotGoal.from(j["goal"] ?: j["activeGoal"]),
            )
        }
    }
}

data class BotsOverviewPayload(
    val bots: List<BotProfile>,
    val templates: List<BotTemplate>,
    val proposals: List<BotProposal>,
)

data class BotDetailPayload(
    val bot: BotProfile,
    val soul: String,
    val groups: List<BotGroupMembership>,
)

data class GroupTargetsPayload(
    val targets: List<GroupTarget>,
    val memberships: List<BotGroupMembership>,
    val bindings: List<BotChannelBinding> = emptyList(),
)

private fun encodeSeg(s: String): String = URLEncoder.encode(s, "UTF-8").replace("+", "%20")

/** null when the Mac's Alma predates multi-bot support (404). */
suspend fun AlmaApi.botsOverview(): BotsOverviewPayload? {
    val r = backend.get("/api/bots?all=1")
    if (r.status == 404) return null
    val j = check(r).json
    val bots = j?.get("bots")?.array.orEmpty().mapNotNull { BotProfile.from(it) }
    val proposals = j?.get("proposals")?.array.orEmpty().mapNotNull { BotProposal.from(it) }
    var templates = j?.get("templates")?.array.orEmpty().mapNotNull { BotTemplate.from(it) }
    if (templates.isEmpty()) {
        val tr = runCatching { backend.get("/api/bots/templates") }.getOrNull()
        if (tr != null && tr.isOK) {
            templates = tr.json?.get("templates")?.array.orEmpty().mapNotNull { BotTemplate.from(it) }
        }
    }
    return BotsOverviewPayload(bots, templates, proposals)
}

suspend fun AlmaApi.botDetail(id: String): BotDetailPayload {
    val j = check(backend.get("/api/bots/${encodeSeg(id)}")).json
    val bot = (j?.get("bot") ?: j)?.let { BotProfile.from(it) } ?: throw ApiError(500, "Bad bot payload")
    val soul = j?.get("soul")?.string ?: ""
    val groups = j?.get("groups")?.array.orEmpty().mapNotNull { BotGroupMembership.from(it) }
    return BotDetailPayload(bot, soul, groups)
}

suspend fun AlmaApi.createBot(body: JsonValue): BotProfile {
    val j = check(backend.post("/api/bots", body)).json
    return j?.let { BotProfile.from(it) } ?: throw ApiError(500, "Bad bot payload")
}

suspend fun AlmaApi.createBotFromTemplate(templateId: String): BotProfile {
    val j = check(backend.post("/api/bots/from-template", JsonValue.of("templateId" to templateId))).json
    return j?.let { BotProfile.from(it) } ?: throw ApiError(500, "Bad bot payload")
}

suspend fun AlmaApi.updateBot(id: String, body: JsonValue): BotProfile {
    val j = check(backend.put("/api/bots/${encodeSeg(id)}", body)).json
    return j?.let { BotProfile.from(it) } ?: throw ApiError(500, "Bad bot payload")
}

suspend fun AlmaApi.deleteBot(id: String) {
    check(backend.delete("/api/bots/${encodeSeg(id)}"))
}

suspend fun AlmaApi.updateBotSoul(id: String, content: String) {
    check(backend.put("/api/bots/${encodeSeg(id)}/soul", JsonValue.of("content" to content)))
}

suspend fun AlmaApi.openBotDM(id: String): String {
    val j = check(backend.post("/api/bots/${encodeSeg(id)}/dm", JsonValue.Obj(emptyMap()))).json
    return j?.get("threadId")?.string?.takeIf { it.isNotEmpty() } ?: throw ApiError(500, "Missing DM threadId")
}

suspend fun AlmaApi.decideBotProposal(id: String, approve: Boolean) {
    check(backend.post("/api/bots/proposals/${encodeSeg(id)}", JsonValue.of("decision" to if (approve) "approve" else "deny")))
}

suspend fun AlmaApi.groupTargets(): GroupTargetsPayload {
    val r = backend.get("/api/groups/targets")
    if (r.status == 404) return GroupTargetsPayload(emptyList(), emptyList())
    val j = check(r).json
    return GroupTargetsPayload(
        targets = j?.get("targets")?.array.orEmpty().mapNotNull { GroupTarget.from(it) },
        memberships = j?.get("memberships")?.array.orEmpty().mapNotNull { BotGroupMembership.from(it) },
        bindings = j?.get("bindings")?.array.orEmpty().mapNotNull { BotChannelBinding.from(it) },
    )
}

/** Makes the chat belong to the bot (taking it from any other bot). */
suspend fun AlmaApi.bindBotChannel(botId: String, platform: String, chatId: String, name: String): BotProfile {
    val j = check(backend.post("/api/bots/${encodeSeg(botId)}/channels", JsonValue.of("platform" to platform, "chatId" to chatId, "name" to name))).json
    return j?.let { BotProfile.from(it) } ?: throw ApiError(500, "Bad bot payload")
}

/** Lets the chat go back to a thread of its own. */
suspend fun AlmaApi.unbindBotChannel(botId: String, platform: String, chatId: String) {
    check(backend.delete("/api/bots/${encodeSeg(botId)}/channels?platform=${encodeSeg(platform)}&chatId=${encodeSeg(chatId)}"))
}

suspend fun AlmaApi.joinBotGroup(botId: String, body: JsonValue): BotGroupMembership {
    val j = check(backend.post("/api/bots/${encodeSeg(botId)}/groups", body)).json
    return j?.let { BotGroupMembership.from(it) } ?: throw ApiError(500, "Bad group membership")
}

suspend fun AlmaApi.leaveBotGroup(botId: String, targetOrMembershipId: String) {
    check(backend.delete("/api/bots/${encodeSeg(botId)}/groups/${encodeSeg(targetOrMembershipId)}"))
}

suspend fun AlmaApi.rooms(): List<BotRoom> {
    val r = backend.get("/api/rooms")
    if (r.status == 404) return emptyList()
    return check(r).json?.get("rooms")?.array.orEmpty().mapNotNull { BotRoom.from(it) }
}

suspend fun AlmaApi.createRoom(body: JsonValue): BotRoom {
    val j = check(backend.post("/api/rooms", body)).json
    return j?.let { BotRoom.from(it) } ?: throw ApiError(500, "Bad room payload")
}

suspend fun AlmaApi.updateRoom(threadId: String, body: JsonValue): BotRoom {
    val j = check(backend.put("/api/rooms/${encodeSeg(threadId)}", body)).json
    return j?.let { BotRoom.from(it) } ?: throw ApiError(500, "Bad room payload")
}

suspend fun AlmaApi.deleteRoom(threadId: String, deleteThread: Boolean = false) {
    val suffix = if (deleteThread) "?deleteThread=1" else ""
    check(backend.delete("/api/rooms/${encodeSeg(threadId)}$suffix"))
}

suspend fun AlmaApi.addRoomMember(threadId: String, botId: String, role: String = "member"): BotRoom {
    val j = check(backend.post("/api/rooms/${encodeSeg(threadId)}/members", JsonValue.of("botId" to botId, "role" to role))).json
    return j?.let { BotRoom.from(it) } ?: throw ApiError(500, "Bad room payload")
}

suspend fun AlmaApi.removeRoomMember(threadId: String, botId: String): BotRoom {
    val j = check(backend.delete("/api/rooms/${encodeSeg(threadId)}/members/${encodeSeg(botId)}")).json
    return j?.let { BotRoom.from(it) } ?: throw ApiError(500, "Bad room payload")
}

suspend fun AlmaApi.pauseRoom(threadId: String): BotRoom {
    val j = check(backend.post("/api/rooms/${encodeSeg(threadId)}/pause", JsonValue.Obj(emptyMap()))).json
    return j?.let { BotRoom.from(it) } ?: throw ApiError(500, "Bad room payload")
}

suspend fun AlmaApi.resumeRoom(threadId: String): BotRoom {
    val j = check(backend.post("/api/rooms/${encodeSeg(threadId)}/resume", JsonValue.Obj(emptyMap()))).json
    return j?.let { BotRoom.from(it) } ?: throw ApiError(500, "Bad room payload")
}

suspend fun AlmaApi.setRoomGoal(threadId: String, body: JsonValue): BotGoal {
    val j = check(backend.put("/api/rooms/${encodeSeg(threadId)}/goal", body)).json
    return BotGoal.from(j) ?: throw ApiError(500, "Bad goal payload")
}

suspend fun AlmaApi.startRoomGoal(threadId: String): BotGoal {
    val j = check(backend.post("/api/rooms/${encodeSeg(threadId)}/goal/start", JsonValue.Obj(emptyMap()))).json
    return BotGoal.from(j?.get("goal") ?: j) ?: throw ApiError(500, "Bad goal payload")
}

suspend fun AlmaApi.updateRoomGoalStatus(threadId: String, status: String): BotGoal {
    val j = check(backend.post("/api/rooms/${encodeSeg(threadId)}/goal/status", JsonValue.of("status" to status))).json
    return BotGoal.from(j) ?: throw ApiError(500, "Bad goal payload")
}

suspend fun AlmaApi.addRoomGoalTask(threadId: String, body: JsonValue): BotGoalTask {
    val j = check(backend.post("/api/rooms/${encodeSeg(threadId)}/goal/tasks", body)).json
    return j?.let { BotGoalTask.from(it) } ?: throw ApiError(500, "Bad task payload")
}

suspend fun AlmaApi.updateRoomGoalTask(threadId: String, taskId: String, body: JsonValue): BotGoalTask {
    val j = check(backend.put("/api/rooms/${encodeSeg(threadId)}/goal/tasks/${encodeSeg(taskId)}", body)).json
    return j?.let { BotGoalTask.from(it) } ?: throw ApiError(500, "Bad task payload")
}

/**
 * The name a room left unnamed takes, from its bots' names in the order
 * picked: "Ada", "Ada & Bo", "Ada, Bo & Cy", "Ada, Bo & 3 more" — the
 * desktop's New room and iOS name it the same way. Built here rather than
 * through [L10n.tr]: "%@ & %@" is all slots, which the table skips.
 */
fun botGroupRoomTitle(names: List<String>, chinese: Boolean = L10n.chinese): String = when (names.size) {
    0 -> ""
    1 -> names[0]
    2 -> if (chinese) "${names[0]} 和 ${names[1]}" else "${names[0]} & ${names[1]}"
    3 -> if (chinese) "${names[0]}、${names[1]} 和 ${names[2]}" else "${names[0]}, ${names[1]} & ${names[2]}"
    else -> if (chinese) "${names[0]}、${names[1]} 和另外 ${names.size - 2} 位"
    else "${names[0]}, ${names[1]} & ${names.size - 2} more"
}
