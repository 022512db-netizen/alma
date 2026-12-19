// Live multi-bot, room, group-membership, and speaking-bot state kept in sync
// with the Mac over /ws/threads events (`bot_state_changed`, `room_state_changed`,
// `thread_generating`). Port of ios-native/Alma/Personal/BotsModel.swift.

package me.yetone.alma.personal

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.support.JsonValue

class BotsModel(private val scope: CoroutineScope) {
    var bots by mutableStateOf<List<BotProfile>>(emptyList()); private set
    var templates by mutableStateOf<List<BotTemplate>>(emptyList()); private set
    var proposals by mutableStateOf<List<BotProposal>>(emptyList()); private set
    var rooms by mutableStateOf<List<BotRoom>>(emptyList()); private set
    var groupTargets by mutableStateOf<List<GroupTarget>>(emptyList()); private set
    var groupMemberships by mutableStateOf<List<BotGroupMembership>>(emptyList()); private set
    var channelBindings by mutableStateOf<List<BotChannelBinding>>(emptyList()); private set
    var speakingByThread by mutableStateOf<Map<String, BotAuthorMeta>>(emptyMap()); private set
    var supported by mutableStateOf(true); private set
    var loaded by mutableStateOf(false); private set
    var lastError by mutableStateOf<String?>(null); private set

    private var reloadJob: Job? = null

    val pendingProposals: List<BotProposal>
        get() = proposals.filter { it.status == "pending" }

    fun room(threadId: String): BotRoom? = rooms.firstOrNull { it.threadId == threadId }

    fun bot(id: String): BotProfile? = bots.firstOrNull { it.id == id || it.slug == id }

    fun memberships(botId: String): List<BotGroupMembership> = groupMemberships.filter { it.botId == botId }

    fun speakingBot(threadId: String): BotAuthorMeta? = speakingByThread[threadId]

    fun handleThreadGenerating(threadId: String, isGenerating: Boolean, data: JsonValue) {
        if (!isGenerating) {
            if (threadId in speakingByThread) speakingByThread = speakingByThread - threadId
            return
        }
        val author = BotAuthorMeta.from(data["botAuthor"])
        if (author != null) {
            speakingByThread = speakingByThread + (threadId to author)
            return
        }
        val botId = data["botId"]?.string?.takeIf { it.isNotEmpty() } ?: return
        val existing = bot(botId)
        val name = data["botName"]?.string ?: existing?.name ?: botId
        val slug = data["botSlug"]?.string ?: existing?.slug ?: botId
        speakingByThread = speakingByThread + (
            threadId to BotAuthorMeta(
                botId = botId,
                slug = slug,
                name = name,
                avatar = existing?.avatar,
                color = existing?.color,
            )
        )
    }

    fun scheduleRefresh(api: AlmaApi?) {
        reloadJob?.cancel()
        reloadJob = scope.launch { refresh(api) }
    }

    suspend fun refresh(api: AlmaApi?) {
        api ?: return
        try {
            val overview = api.botsOverview()
            if (overview == null) {
                supported = false
                loaded = true
                return
            }
            supported = true
            val (fetchedRooms, fetchedGroups) = coroutineScope {
                val r = async { api.rooms() }
                val g = async { api.groupTargets() }
                r.await() to g.await()
            }
            bots = overview.bots
            templates = overview.templates
            proposals = overview.proposals
            rooms = fetchedRooms
            groupTargets = fetchedGroups.targets
            groupMemberships = fetchedGroups.memberships
            channelBindings = fetchedGroups.bindings
            lastError = null
            loaded = true
        } catch (e: CancellationException) {
            throw e
        } catch (e: Throwable) {
            lastError = e.message ?: "Failed to load bots"
        }
    }

    fun clear() {
        reloadJob?.cancel()
        reloadJob = null
        bots = emptyList()
        templates = emptyList()
        proposals = emptyList()
        rooms = emptyList()
        groupTargets = emptyList()
        groupMemberships = emptyList()
        channelBindings = emptyList()
        speakingByThread = emptyMap()
        loaded = false
        lastError = null
    }
}
