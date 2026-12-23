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
import me.yetone.alma.support.ErrorText
import me.yetone.alma.support.Haptics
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
    /** Each room's members thinking now, as the newest room_state_changed
     *  said, and when: they light up at once, and a refresh that began
     *  before it cannot put back an older set. */
    var thinkingByRoom by mutableStateOf<Map<String, List<String>>>(emptyMap()); private set
    private val thinkingAt = HashMap<String, Long>()
    var supported by mutableStateOf(true); private set
    var loaded by mutableStateOf(false); private set
    var lastError by mutableStateOf<String?>(null); private set

    private var reloadJob: Job? = null
    private val details = HashMap<String, BotDetailModel>()

    /** The bot's routines and memory, kept while the app runs so its pages
     *  open on what they last showed. */
    fun detail(botId: String): BotDetailModel = details.getOrPut(botId) { BotDetailModel(botId) }

    val pendingProposals: List<BotProposal>
        get() = proposals.filter { it.status == "pending" }

    fun room(threadId: String): BotRoom? = rooms.firstOrNull { it.threadId == threadId }

    /** The bot whose DM this thread is, if it is one. */
    fun dmBot(threadId: String): BotProfile? = bots.firstOrNull { it.dmThreadId == threadId }

    fun bot(id: String): BotProfile? = bots.firstOrNull { it.id == id || it.slug == id }

    fun memberships(botId: String): List<BotGroupMembership> = groupMemberships.filter { it.botId == botId }

    fun speakingBot(threadId: String): BotAuthorMeta? = speakingByThread[threadId]

    /** Who in a room is thinking now, longest first: what the newest
     *  room_state_changed said, else the room as last read, else the one bot
     *  a Mac from before concurrent rooms says is speaking. */
    fun thinkingBots(threadId: String): List<BotAuthorMeta> {
        val room = room(threadId) ?: return emptyList()
        val ids = thinkingByRoom[threadId] ?: room.thinkingBotIds
            ?: listOfNotNull(speakingByThread[threadId]?.botId)
        return room.authors(ids)
    }

    /** A room's change, as the Mac sends it: who is thinking comes with it. */
    fun handleRoomChanged(data: JsonValue) {
        val id = data["threadId"]?.string?.takeIf { it.isNotEmpty() } ?: return
        val list = data["thinkingBotIds"]?.array ?: return
        val ids = list.mapNotNull { it.string?.takeIf { s -> s.isNotEmpty() } }
        if (thinkingByRoom[id] != ids) thinkingByRoom = thinkingByRoom + (id to ids)
        thinkingAt[id] = System.nanoTime()
    }

    fun handleThreadGenerating(threadId: String, isGenerating: Boolean, data: JsonValue) {
        if (!isGenerating) {
            if (threadId in speakingByThread) speakingByThread = speakingByThread - threadId
            // A room stops generating when none of its members thinks.
            if (room(threadId) != null) {
                if (thinkingByRoom[threadId] != emptyList<String>()) thinkingByRoom = thinkingByRoom + (threadId to emptyList())
                thinkingAt[threadId] = System.nanoTime()
            }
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
        val started = System.nanoTime()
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
            // The rooms as read are newer than an event they began after.
            val older = thinkingAt.filterValues { it < started }.keys
            if (older.isNotEmpty()) {
                older.forEach { thinkingAt.remove(it) }
                thinkingByRoom = thinkingByRoom - older
            }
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

    /** Tests: rooms as a refresh would have read them. */
    internal fun devSeed(rooms: List<BotRoom>) {
        this.rooms = rooms
        loaded = true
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
        thinkingByRoom = emptyMap()
        thinkingAt.clear()
        details.clear()
        loaded = false
        lastError = null
    }
}

/**
 * One bot's routines (cron jobs with its payload.botId) and memory
 * (MEMORY.md, daily notes, people), never mixed with another bot's.
 * The default bot `alma` reads the computer's own.
 */
class BotDetailModel(val botId: String) {
    var routines by mutableStateOf<List<Routine>>(emptyList()); private set
    var routinesLoaded by mutableStateOf(false); private set
    /** False when the computer's Alma has no per-bot routines (404). */
    var routinesSupported by mutableStateOf(true); private set
    var memory by mutableStateOf<BotMemory?>(null); private set
    var memoryLoaded by mutableStateOf(false); private set
    var memorySupported by mutableStateOf(true); private set
    var error by mutableStateOf<String?>(null)

    suspend fun loadRoutines(api: AlmaApi?) {
        api ?: return
        try {
            val list = api.botRoutines(botId)
            routinesSupported = list != null
            routines = sorted(list.orEmpty())
        } catch (e: CancellationException) {
            throw e
        } catch (e: Throwable) {
            if (!routinesLoaded) error = ErrorText.of(e, "Couldn't load routines.")
        }
        routinesLoaded = true
    }

    suspend fun loadMemory(api: AlmaApi?) {
        api ?: return
        try {
            val m = api.botMemory(botId)
            memorySupported = m != null
            memory = m
        } catch (e: CancellationException) {
            throw e
        } catch (e: Throwable) {
            if (!memoryLoaded) error = ErrorText.of(e, "Couldn't load memory.")
        }
        memoryLoaded = true
    }

    fun routine(id: String): Routine? = routines.firstOrNull { it.id == id }

    /** The switch moves at once; put back if the computer says no. */
    suspend fun setEnabled(r: Routine, on: Boolean, api: AlmaApi?) {
        api ?: return
        routines = routines.map { if (it.id == r.id) it.copy(enabled = on) else it }
        try {
            val fresh = api.setRoutine(r.id, on)
            if (fresh != null) routines = routines.map { if (it.id == r.id) fresh else it }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Throwable) {
            routines = routines.map { if (it.id == r.id) it.copy(enabled = !on) else it }
            Haptics.notify(Haptics.Notify.Error)
        }
    }

    /** Creates or updates; throws what the computer said. */
    suspend fun save(draft: BotRoutineDraft, existing: Routine?, api: AlmaApi) {
        val fresh = if (existing == null) api.createBotRoutine(botId, draft) else api.updateBotRoutine(existing.id, botId, draft)
        if (fresh != null) {
            routines = sorted(if (routines.any { it.id == fresh.id }) routines.map { if (it.id == fresh.id) fresh else it } else routines + fresh)
        }
        loadRoutines(api)
    }

    suspend fun delete(r: Routine, api: AlmaApi) {
        val before = routines
        routines = routines.filter { it.id != r.id }
        try {
            api.deleteRoutine(r.id)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Throwable) {
            routines = before
            throw e
        }
    }

    suspend fun saveMemory(content: String, api: AlmaApi) {
        val m = api.saveBotMemory(botId, content)
        memory = m ?: memory?.copy(memory = content)
    }

    private fun sorted(list: List<Routine>) =
        list.sortedWith(compareBy<Routine> { !it.enabled }.thenBy { RoutineSchedule.sortKey(it) })
}
