// About you: what Alma remembers. A headline that says how much and when
// it is tidied, the newest things it learned as panels, the long-held ones
// as a short list, and everything behind one pill.
// Port of Personal/MemoryView.swift.

package me.yetone.alma.personal

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.async
import kotlinx.coroutines.launch
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.*
import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.networking.ApiError
import me.yetone.alma.support.ErrorText
import me.yetone.alma.support.Haptics
import java.text.NumberFormat
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale

class MemoriesModel {
    var items by mutableStateOf<List<Memory>>(emptyList()); private set
    var total by mutableIntStateOf(0); private set
    var sleep by mutableStateOf<MemorySleep?>(null); private set
    var loaded by mutableStateOf(false); private set
    var error by mutableStateOf<String?>(null); private set

    suspend fun load(api: AlmaApi?) = kotlinx.coroutines.coroutineScope {
        api ?: return@coroutineScope
        try {
            val sleepJob = async { runCatching { api.memorySleep() }.getOrNull() }
            val (list, count) = api.memories(limit = 300)
            items = list
            total = count
            sleep = sleepJob.await()
            error = null
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (e: Throwable) {
            if (!loaded) error = if ((e as? ApiError)?.status == 503) "Memory is off on the computer." else ErrorText.of(e, "Couldn't load memories.")
        }
        loaded = true
    }

    suspend fun delete(m: Memory, api: AlmaApi?) {
        api ?: return
        val before = items to total
        items = items.filter { it.id != m.id }
        total = maxOf(0, total - 1)
        try { api.deleteMemory(m.id) } catch (e: kotlinx.coroutines.CancellationException) { throw e } catch (_: Throwable) {
            items = before.first; total = before.second
        }
    }

    val newToday: Int get() = items.count { isToday(it.createdAt) }

    /** The newest things learned this week, for the panels. */
    val recent: List<Memory>
        get() {
            val week = Instant.now().minusSeconds(7 * 86_400)
            return items.filter { (it.createdAt ?: Instant.EPOCH) > week && !it.content.contains("```") }
                .sortedByDescending { it.createdAt ?: Instant.EPOCH }
                .take(2)
        }

    /** Long-held, often-used memories. */
    val kept: List<Memory>
        get() {
            val shown = recent.map { it.id }.toSet()
            // A line someone would say about themselves, not a stored document.
            val pool = items.filter { it.id !in shown && isShort(it.content) }
            val permanent = pool.filter { it.permanent }
            return (permanent.ifEmpty { pool })
                .sortedWith(compareByDescending<Memory> { it.accessCount }.thenBy { it.createdAt ?: Instant.EPOCH })
                .take(4)
        }

    companion object {
        fun isShort(s: String) = s.length <= 90 && !s.contains("\n") && !s.contains("```")
        fun isToday(i: Instant?) = i != null && i.atZone(ZoneId.systemDefault()).toLocalDate() == LocalDate.now()
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MemoryView() {
    val app = LocalApp.current ?: return
    val nav = LocalNav.current
    val model = remember { MemoriesModel() }
    var showAll by remember { mutableStateOf(false) }
    var refreshing by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(app.connectionGeneration) { model.load(app.api) }

    if (showAll) {
        BackHandler { showAll = false }
        MemoryListView(model) { showAll = false }
        return
    }

    val top = WindowInsets.statusBars.asPaddingValues().calculateTopPadding() + 54.dp
    Box(Modifier.fillMaxSize().background(Theme.Personal.page)) {
        PullToRefreshBox(
            isRefreshing = refreshing,
            onRefresh = {
                refreshing = true
                scope.launch { model.load(app.api); refreshing = false }
            },
            modifier = Modifier.fillMaxSize(),
        ) {
            Column(
                Modifier.fillMaxSize().verticalScroll(rememberScrollState())
                    .padding(horizontal = Theme.Spacing.gutter)
                    .padding(top = top + 12.dp, bottom = 32.dp)
                    .navigationBarsPadding(),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Box(Modifier.padding(horizontal = 4.dp).padding(bottom = 8.dp)) { Headline(model) }
                if (!model.loaded) {
                    repeat(2) { Box(Modifier.fillMaxWidth().height(110.dp).clip(RoundedCornerShape(24.dp)).background(Theme.Personal.glassLight)) }
                }
                model.recent.forEach { m -> key(m.id) { MemoryPanel(m) } }
                val kept = model.kept
                if (kept.isNotEmpty()) KeptPanel(kept)
                if (model.total > 0) {
                    Box(Modifier.fillMaxWidth().padding(top = 4.dp), contentAlignment = Alignment.Center) {
                        Row(
                            Modifier.height(40.dp)
                                .pressable {
                                    Haptics.selection()
                                    showAll = true
                                }
                                .personalGlass(CircleShape, GlassWeight.Light)
                                .padding(start = 16.dp, end = 12.dp),
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            T("All ${NumberFormat.getIntegerInstance().format(model.total)}", sysFont(15, FontWeight.Medium), Theme.Personal.ink)
                            Sym("chevron.right", 12.dp, Theme.Personal.ink)
                        }
                    }
                }
            }
        }
        NavBar(
            title = { NavTitle("About You") },
            leading = { if (nav?.canPop != false) NavCircleButton("chevron.left", "Back") { nav?.pop() } },
            scrollEdge = Theme.Personal.page,
        )
    }
}

@Composable
private fun Headline(model: MemoriesModel) {
    val err = model.error
    when {
        err != null -> TwoTone("Nothing to show.", err)
        model.loaded && model.total == 0 -> TwoTone("Nothing remembered yet.", "Tell Alma what matters to you and it keeps it here.")
        model.loaded -> TwoTone(
            if (model.total == 1) "Remembers 1 thing." else "Remembers ${NumberFormat.getIntegerInstance().format(model.total)} things.",
            tidyLine(model),
        )
        else -> TwoTone("About You", "")
    }
}

private fun tidyLine(model: MemoriesModel): String {
    val today = model.newToday
    val added = when (today) { 0 -> "nothing new today"; 1 -> "1 new today"; else -> "$today new today" }
    model.sleep?.nextRun?.let { next ->
        val time = DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT).format(next.atZone(ZoneId.systemDefault()))
        return "Tidied nightly at $time, $added."
    }
    return added.replaceFirstChar { it.uppercase() } + "."
}

/**
 * A memory as a panel: what it is about, when it was learned, and the
 * memory itself with its first sentence carrying the weight.
 */
@Composable
private fun MemoryPanel(memory: Memory) {
    val look = MemoryLook.of(memory)
    val (lead, rest) = MemoryLook.split(memory.content)
    Column(
        Modifier.fillMaxWidth().personalGlass(RoundedCornerShape(24.dp)).padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(horizontalArrangement = Arrangement.spacedBy(7.dp), verticalAlignment = Alignment.CenterVertically) {
            PersonalDot(look.symbol, look.tint)
            T(MemoryLook.header(memory, look.topic), sysFont(13, FontWeight.Medium), Theme.Personal.muted, maxLines = 1)
        }
        TwoTone(lead, rest, size = 17, restColor = Theme.Personal.muted, restWeight = FontWeight.Medium, maxLines = 5)
    }
}

@Composable
private fun KeptPanel(memories: List<Memory>) {
    Column(
        Modifier.fillMaxWidth().personalGlass(RoundedCornerShape(24.dp)).padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Row(horizontalArrangement = Arrangement.spacedBy(7.dp), verticalAlignment = Alignment.CenterVertically) {
            PersonalDot("pin.fill", Theme.Personal.red)
            T("Always kept", sysFont(13, FontWeight.Medium), Theme.Personal.muted)
        }
        Column(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp)).background(Theme.Personal.well)
                .padding(horizontal = 12.dp, vertical = 2.dp),
        ) {
            memories.forEachIndexed { i, m ->
                T(m.content, sysFont(15), Theme.Personal.ink, Modifier.fillMaxWidth().padding(vertical = 9.dp), maxLines = 2)
                if (i < memories.size - 1) Hairline0()
            }
        }
    }
}

/**
 * Every memory, newest first, searchable; hold one to forget it (iOS
 * swipes; Android's rows hold for their actions).
 */
@Composable
private fun MemoryListView(model: MemoriesModel, back: () -> Unit) {
    val app = LocalApp.current ?: return
    var query by remember { mutableStateOf("") }
    val scope = rememberCoroutineScope()
    val q = query.trim()
    val shown = if (q.isEmpty()) model.items else model.items.filter { m ->
        m.content.contains(q, ignoreCase = true) || m.tags.any { it.contains(q, ignoreCase = true) }
    }
    val top = WindowInsets.statusBars.asPaddingValues().calculateTopPadding() + 54.dp

    Box(Modifier.fillMaxSize().background(Theme.Personal.page)) {
        LazyColumn(
            Modifier.fillMaxSize(),
            contentPadding = PaddingValues(start = Theme.Spacing.gutter, end = Theme.Spacing.gutter, top = top + 8.dp, bottom = 32.dp),
        ) {
            item(key = "search") {
                SearchField(query, { query = it }, prompt = "Search memories", modifier = Modifier.padding(bottom = 12.dp))
            }
            items(shown, key = { it.id }) { m ->
                var menu by remember { mutableStateOf(false) }
                Box {
                    Column(
                        Modifier.fillMaxWidth().padding(bottom = 1.dp)
                            .background(Theme.Personal.glass)
                            .pressableRow(onLongClick = {
                                Haptics.impact(Haptics.Impact.Medium)
                                menu = true
                            }) {}
                            .padding(horizontal = 16.dp, vertical = 10.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        T(m.content, sysFont(16), Theme.Personal.ink)
                        T(MemoryLook.header(m, MemoryLook.of(m).topic), sysFont(13), Theme.Personal.muted)
                    }
                    IosMenu(menu, { menu = false }, listOf(
                        MenuItem("Forget", "trash", destructive = true) { scope.launch { model.delete(m, app.api) } },
                    ))
                }
            }
            if (model.items.size < model.total && q.isEmpty()) {
                item(key = "footer") {
                    T(
                        "Showing the newest ${model.items.size} of ${model.total}.", IosFont.footnote, Theme.Personal.mutedOnPage,
                        Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
                    )
                }
            }
        }
        NavBar(
            title = { NavTitle("Memories") },
            leading = {
                NavCircleButton("chevron.left", "Back") { back() }
                SidebarBackButton()
            },
            scrollEdge = Theme.Personal.page,
        )
    }
}

object MemoryLook {
    data class Look(val symbol: String, val tint: Color, val topic: String?)

    @Composable
    fun of(m: Memory): Look {
        val n = (m.tags.joinToString(" ") + " " + m.content.take(120)).lowercase()
        fun has(vararg words: String) = words.any { n.contains(it) }
        return when {
            has("travel", "flight", "trip", "hotel", "出行", "航班", "机票", "酒店") -> Look("airplane", Theme.Personal.navy, "Travel")
            has("email", "mail", "邮件") -> Look("envelope.fill", Theme.Personal.blue, "People")
            has("person", "people", "colleague", "friend", "family", "mom", "wife", "husband", "同事", "朋友", "妈妈", "家人") ->
                Look("person.fill", Theme.Personal.blue, "People")
            has("schedule", "calendar", "meeting", "birthday", "日历", "会议", "生日") -> Look("calendar", Theme.Personal.red, "Calendar")
            has("code", "git", "build", "release", "testflight", "deploy", "代码", "发布") ->
                Look("chevron.left.forwardslash.chevron.right", Theme.Personal.graphite, "Work")
            has("food", "eat", "diet", "coffee", "吃", "咖啡") -> Look("fork.knife", Theme.Personal.amber, "Food")
            has("prefer", "like", "always", "never", "喜欢", "不要", "总是") -> Look("heart.fill", Theme.Personal.coral, "Preferences")
            else -> Look("sparkle", Theme.Personal.teal, m.tags.firstOrNull()?.replaceFirstChar { it.uppercase() })
        }
    }

    /** "Travel · Nov 2" */
    fun header(m: Memory, topic: String?): String {
        val time = m.createdAt?.let {
            if (MemoriesModel.isToday(it)) "Today"
            else DateTimeFormatter.ofPattern("MMM d", Locale.getDefault()).format(it.atZone(ZoneId.systemDefault()))
        }
        return listOfNotNull(topic, time).joinToString(" · ")
    }

    /** The first sentence, and the rest. */
    fun split(text: String): Pair<String, String> {
        val t = text.trim()
        val enders = setOf('。', '！', '？', '.', '!', '?', '；', ';')
        var i = 0
        while (i < t.length) {
            val c = t[i]
            val next = i + 1
            if (c in enders && next < t.length && (if (c.code < 128) t[next] == ' ' else true)) {
                val rest = t.substring(next).trim { it == ' ' || it == '\t' }
                if (rest.isNotEmpty() && next >= 6) return t.substring(0, next) to rest
            }
            i = next
        }
        return t to ""
    }
}
