// The games offered while an agent works (iOS: Agents/BubbleWrap.swift):
// the working bar's hint, the sheet with its switcher and the agent's
// strip, and the pop sound. The games themselves are BubbleFilm.kt
// FirewoodWeb.kt (shapiro500's own page), CookieChips.kt and CatTrap.kt.

package me.yetone.alma.agents

import android.graphics.BitmapFactory
import android.media.AudioAttributes
import android.media.SoundPool
import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Outline
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import me.yetone.alma.design.*
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.Platform
import java.io.File
import java.time.Instant
import me.yetone.alma.support.sharedStateOf

/** The games offered while an agent works. */
enum class AgentGame(val key: String, val title: String, val symbol: String, val tip: String) {
    Bubbles("bubbles", "Bubble Wrap", "circle.grid.2x2", "Restless? Pop some bubbles"),
    Firewood("firewood", "Firewood", "flame", "Restless? Split some firewood"),
    Cookie("cookie", "Chocolate Chips", "circle.hexagongrid", "Restless? Pick some chocolate chips"),
    Cat("cat", "Catch the Cat", "cat", "Restless? Catch the cat");

    companion object {
        const val STORAGE_KEY = "agentGames.game"

        /** The one last played, kept between visits (iOS's @AppStorage). */
        var current by sharedStateOf(load())
            private set

        fun set(g: AgentGame) {
            current = g
            Defaults.set(STORAGE_KEY, g.key)
        }

        private fun load(): AgentGame {
            // A screenshot run can pick one, as iOS's `-agentGames.game x`.
            val want = me.yetone.alma.support.DevFlags.env("ALMA_DEV_GAME") ?: runCatching { Defaults.string(STORAGE_KEY) }.getOrNull()
            return entries.firstOrNull { it.key == want } ?: Bubbles
        }
    }
}

/** The games' pictures: photographs in the app's `assets/AgentGames/`. */
internal object AgentGameAssets {
    fun bitmap(name: String): android.graphics.Bitmap? = runCatching {
        Platform.context.assets.open("AgentGames/$name.webp").use {
            BitmapFactory.decodeStream(it, null, BitmapFactory.Options().apply { inPreferredConfig = android.graphics.Bitmap.Config.ARGB_8888 })
        }
    }.getOrNull()
}

/**
 * A game to play while an agent works, opened from the working bar, or from
 * the agents list's More → Games at any time: a sheet of bubble wrap to
 * squeeze, shapiro500's Firewood, played on its own page, a cookie to
 * pick the chips out of, or a cat to fence in with stones. The header
 * switches between them. Opened for an
 * agent, the strip on top keeps it in view and says when it's done; opened
 * from Games there is no agent and no strip.
 */
private val KeepEase = CubicBezierEasing(0.23f, 1f, 0.32f, 1f)

@Composable
fun BubbleWrapSheet(
    agentName: String? = null, status: AgentStatus = AgentStatus.Idle, working: Boolean = false,
    activity: String? = null, start: Instant = remember { Instant.now() },
    // The agent waits on the reader (the chat's prompt card: a permission or
    // a question), maybe from inside a turn that still counts as working. It
    // outranks that (X: @lanyang_ai).
    needsYou: Boolean = false,
    onDismiss: () -> Unit,
) {
    val sound = remember { PopSound() }
    DisposableEffect(Unit) {
        sound.start()
        onDispose { sound.stop() }
    }
    var popped by remember { mutableIntStateOf(0) }
    var count by remember { mutableIntStateOf(0) }
    var total by remember { mutableIntStateOf(Defaults.double(BubbleFilmState.TOTAL_KEY)?.toInt() ?: 0) }
    var fresh by remember { mutableIntStateOf(0) }
    var rolled by remember { mutableStateOf(false) }
    var menu by remember { mutableStateOf(false) }
    var cookieScore by remember { mutableStateOf("") }
    var catScore by remember { mutableStateOf("") }
    // Every sheet popped to the last bubble, kept to look back on.
    var kept by remember { BubbleKeepsakes.devFill(); mutableStateOf(BubbleKeepsakes.load()) }
    var showKept by remember { mutableStateOf(false) }
    // The kept sheet open large, by its place in `kept`.
    var viewing by remember { mutableStateOf<Int?>(null) }
    // A sheet was just popped clean and put with the others.
    var justKept by remember { mutableStateOf(false) }
    val game = AgentGame.current
    LaunchedEffect(game) { showKept = false; viewing = null }
    var was by remember { mutableStateOf(working) }
    LaunchedEffect(working) {
        if (was && !working && !needsYou) Haptics.notify(if (status == AgentStatus.Blocked) Haptics.Notify.Warning else Haptics.Notify.Success)
        was = working
    }
    var waited by remember { mutableStateOf(needsYou) }
    LaunchedEffect(needsYou) {
        if (!waited && needsYou) Haptics.notify(Haptics.Notify.Warning)
        waited = needsYou
    }
    IosSheet(onDismiss = onDismiss, page = true) {
        Column(Modifier.fillMaxWidth().weight(1f).navigationBarsPadding()) {
            Row(
                Modifier.fillMaxWidth().padding(start = 20.dp, end = 20.dp, top = 20.dp, bottom = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    // The title, which is also the way to the other game.
                    Box {
                        Row(
                            Modifier.pressable { menu = true }.testTag("agentGameSwitcher"),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            T(game.title, IosFont.headline, Theme.Text.primary, maxLines = 1)
                            Sym("chevron.up.chevron.down", IosFont.caption2.semibold, Theme.Text.tertiary)
                        }
                        IosMenu(
                            menu, { menu = false },
                            AgentGame.entries.map { g ->
                                MenuItem(g.title, g.symbol, checked = g == game) {
                                    if (g != game) { Haptics.selection(); AgentGame.set(g) }
                                }
                            },
                        )
                    }
                    T(
                        when (game) {
                            AgentGame.Bubbles -> "$popped / $count"
                            AgentGame.Firewood -> "by shapiro500"
                            AgentGame.Cookie -> cookieScore
                            AgentGame.Cat -> catScore
                        },
                        IosFont.footnote.copy(fontFeatureSettings = "tnum"), Theme.Text.secondary,
                        Modifier.testTag("agentGameScore"), maxLines = 1,
                    )
                }
                Box(
                    Modifier.size(30.dp).clip(CircleShape).background(Theme.Text.primary.copy(alpha = 0.07f))
                        .pressable { onDismiss() }.semantics { contentDescription = "Close" }.testTag("bubbleWrapClose"),
                    contentAlignment = Alignment.Center,
                ) { Sym("xmark", IosFont.body.semibold, Theme.Text.secondary) }
            }
            if (agentName != null) GameStrip(agentName, status, working, needsYou, activity, start, onDismiss, Modifier.padding(start = 16.dp, end = 16.dp, bottom = 12.dp))
            when (game) {
                AgentGame.Bubbles -> {
                    Box(Modifier.weight(1f).fillMaxWidth().padding(horizontal = 12.dp).clip(RoundedCornerShape(16.dp))) {
                        BubbleFilm(
                            fresh, rolled, sound,
                            onCount = { p, c -> popped = p; count = c },
                            onPop = { total += 1; justKept = false; Defaults.set(BubbleFilmState.TOTAL_KEY, total.toDouble()) },
                            onRolled = { rolled = it },
                            modifier = Modifier.fillMaxSize().testTag("bubbleWrapFilm"),
                            onKept = { kept = BubbleKeepsakes.load(); justKept = true },
                        )
                        // The keepsakes lie over the film, which stays as it was under them.
                        // null: the film; -1: the kept sheets; else the one open large.
                        Crossfade(if (showKept) viewing ?: -1 else null, animationSpec = tween(200, easing = KeepEase), label = "keepsake") { v ->
                            if (v != null) BubbleKeepsakesView(kept, v.takeIf { it >= 0 }, { viewing = it })
                        }
                    }
                    Row(
                        Modifier.fillMaxWidth().padding(horizontal = 20.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        val v = viewing
                        T(
                            when {
                                v != null && v in kept.indices -> BubbleKeepsakes.caption(v, kept[v])
                                showKept -> "Sheets kept: ${kept.size}"
                                rolled -> "Turn the phone to wring it"
                                justKept -> "Sheet kept"
                                else -> "$total popped in all"
                            },
                            IosFont.footnote.copy(fontFeatureSettings = "tnum"), Theme.Text.tertiary,
                            Modifier.weight(1f).padding(end = 8.dp).testTag("bubbleWrapFooter"), maxLines = 2,
                        )
                        if (showKept) {
                            Box(
                                Modifier.clip(CircleShape).background(Theme.Text.primary.copy(alpha = 0.07f))
                                    .pressable { Haptics.selection(); if (viewing != null) viewing = null else showKept = false }
                                    .padding(horizontal = 14.dp, vertical = 7.dp).testTag("bubbleWrapKeptBack"),
                            ) { T("Back", IosFont.footnote.semibold, Theme.Text.primary, maxLines = 1) }
                        } else {
                        if (kept.isNotEmpty()) {
                            Box(
                                Modifier.clip(CircleShape).background(Theme.Text.primary.copy(alpha = 0.07f))
                                    .pressable { Haptics.selection(); showKept = true }
                                    .padding(horizontal = 14.dp, vertical = 7.dp).testTag("bubbleWrapKept"),
                            ) { T("Keepsakes", IosFont.footnote.semibold, Theme.Text.primary, maxLines = 1) }
                            Spacer(Modifier.width(8.dp))
                        }
                        Box(
                            Modifier.clip(CircleShape).background(Theme.Text.primary.copy(alpha = 0.07f))
                                .pressable { Haptics.selection(); rolled = !rolled }
                                .padding(horizontal = 14.dp, vertical = 7.dp).testTag("bubbleWrapRoll"),
                        ) { T(if (rolled) "Unroll" else "Roll Up", IosFont.footnote.semibold, Theme.Text.primary, maxLines = 1) }
                        Spacer(Modifier.width(8.dp))
                        Box(
                            Modifier.clip(CircleShape).background(Theme.Text.primary.copy(alpha = 0.07f))
                                .pressable { Haptics.selection(); fresh += 1 }
                                .padding(horizontal = 14.dp, vertical = 7.dp).testTag("bubbleWrapFresh"),
                        ) { T("New Sheet", IosFont.footnote.semibold, Theme.Text.primary, maxLines = 1) }
                        }
                    }
                }
                AgentGame.Firewood -> FirewoodWeb(
                    Modifier.weight(1f).fillMaxWidth().padding(start = 12.dp, end = 12.dp, bottom = 12.dp)
                        .clip(RoundedCornerShape(16.dp)).testTag("firewoodYard"),
                )
                AgentGame.Cookie -> CookieChips(
                    { cookieScore = it },
                    Modifier.weight(1f).fillMaxWidth().padding(start = 12.dp, end = 12.dp, bottom = 12.dp)
                        .clip(RoundedCornerShape(16.dp)).testTag("cookieTable"),
                )
                AgentGame.Cat -> CatTrap(
                    { catScore = it },
                    Modifier.weight(1f).fillMaxWidth().padding(start = 12.dp, end = 12.dp, bottom = 12.dp)
                        .clip(RoundedCornerShape(16.dp)).testTag("catBoard"),
                )
            }
        }
    }
}

/** What the agent is up to, the way the working bar says it; once it
 *  stops, a way back to the chat. */
@Composable
private fun GameStrip(agentName: String, status: AgentStatus, working: Boolean, needsYou: Boolean, activity: String?, start: Instant, back: () -> Unit, modifier: Modifier) {
    // Waiting on the reader: herdr calls it blocked, or the chat holds its question.
    val waits = needsYou || (!working && status == AgentStatus.Blocked)
    // Waiting, the strip takes the colour of "needs you", to be seen from
    // the corner of an eye that is on the bubbles.
    val tint by androidx.compose.animation.animateColorAsState(
        if (waits) AgentStatus.Blocked.color.copy(alpha = 0.12f) else androidx.compose.ui.graphics.Color.Transparent, label = "stripTint",
    )
    val edge by androidx.compose.animation.animateColorAsState(
        if (waits) AgentStatus.Blocked.color.copy(alpha = 0.5f) else Theme.Surface.separator, label = "stripEdge",
    )
    Row(
        modifier.fillMaxWidth().height(36.dp).clip(CircleShape).background(tint).border(1.dp, edge, CircleShape)
            .padding(start = 10.dp, end = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (working && !waits) {
            AlmaBusy(20.dp)
            T(
                "$agentName · ${me.yetone.alma.support.L10n.tr(activity ?: "Working…")}", IosFont.footnote, Theme.Text.secondary,
                Modifier.weight(1f), maxLines = 1, overflow = androidx.compose.ui.text.style.TextOverflow.MiddleEllipsis,
            )
            ElapsedText(start, IosFont.footnote.copy(fontFeatureSettings = "tnum"), Theme.Text.tertiary, Modifier.padding(end = 6.dp))
        } else {
            val blocked = waits
            Sym(if (blocked) "exclamationmark.circle.fill" else "checkmark.circle.fill", IosFont.body, if (blocked) AgentStatus.Blocked.color else AgentStatus.Done.color)
            T(if (blocked) "$agentName needs you" else "$agentName is done", IosFont.footnote.medium, Theme.Text.primary, Modifier.weight(1f), maxLines = 1)
            Box(
                Modifier.clip(CircleShape).background(Theme.Text.primary).pressable { back() }
                    .padding(horizontal = 12.dp, vertical = 5.dp).testTag("bubbleWrapBack"),
            ) { T("Back to Chat", IosFont.footnote.semibold, Theme.Palette.primaryForeground, maxLines = 1) }
        }
    }
}

/**
 * Whether the working bar offers a game: off for good in Settings, or put
 * away for a day by the hint's ×. The games stay a tap on Alma away either
 * way (X: @Orz_C). As iOS's GamesHint.
 */
object GamesHint {
    const val OFF_KEY = "agentGames.hintOff"
    const val SNOOZED_UNTIL_KEY = "agentGames.hintSnoozedUntil"
    const val SNOOZE_SECONDS = 24 * 3600.0

    var off by sharedStateOf(runCatching { Defaults.bool(OFF_KEY) }.getOrDefault(false))
        private set
    /** Seconds since 1970 the hint is away until. */
    var snoozedUntil by sharedStateOf(runCatching { Defaults.double(SNOOZED_UNTIL_KEY) }.getOrNull() ?: 0.0)
        private set

    fun turnOff(v: Boolean) { off = v; Defaults.set(OFF_KEY, v) }

    fun snooze(now: java.time.Instant = java.time.Instant.now()) {
        snoozedUntil = now.epochSecond + SNOOZE_SECONDS
        Defaults.set(SNOOZED_UNTIL_KEY, snoozedUntil)
    }

    fun shows(off: Boolean, snoozedUntil: Double, now: java.time.Instant = java.time.Instant.now()): Boolean =
        !off && now.epochSecond >= snoozedUntil
}

/** The working bar's hint: a small glass tip rising off Alma's animation.
 *  [close], the ×: the hint goes for a day. */
@Composable
fun BubbleWrapTip(modifier: Modifier = Modifier, close: () -> Unit = {}, open: () -> Unit) {
    val game = AgentGame.current
    // The pictures are decoded once; start while the game is only offered.
    val density = androidx.compose.ui.platform.LocalDensity.current.density
    val dark = LocalDark.current
    LaunchedEffect(game, dark) {
        if (game == AgentGame.Bubbles) withContext(Dispatchers.Default) { BubbleArt.make(dark, density) }
    }
    Row(modifier.floatingChrome(TipShape), verticalAlignment = Alignment.CenterVertically) {
        Row(
            Modifier.pressable { open() }
                .padding(start = 9.dp, end = 4.dp, top = 6.dp, bottom = 6.dp + TipShape.TAIL)
                .testTag("bubbleWrapTip"),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Sym(game.symbol, IosFont.caption, Theme.Text.secondary)
            T(game.tip, IosFont.caption, Theme.Text.primary, maxLines = 1)
        }
        Box(
            Modifier.pressable { close() }
                .padding(start = 4.dp, end = 10.dp, top = 6.dp, bottom = 6.dp + TipShape.TAIL)
                .testTag("bubbleWrapTipClose"),
        ) { Sym("xmark", IosFont.caption2.semibold, Theme.Text.tertiary) }
    }
}

/**
 * A capsule with a little tail under it, at [TAIL_X] from the leading edge.
 * One outline, the tail grown out of the flat of the bottom edge: a capsule
 * unioned with a separate tail left a notch where the tail sat in the
 * capsule's rounded end (iOS's glass showed it as a seam).
 */
object TipShape : Shape {
    val TAIL = 5.dp
    /** Where its tail is, from its leading edge: past the rounded end, so the hint lines up with the working bar. */
    val TAIL_X = 26.dp

    override fun createOutline(size: Size, layoutDirection: LayoutDirection, density: Density): Outline {
        val u = density.density
        val b = size.height - TAIL.value * u
        val r = b / 2
        val base = 6 * u
        // Kept on the flat even when large text makes the ends rounder.
        val x = (TAIL_X.value * u).coerceAtLeast(r + base + u).coerceAtMost(size.width - r - base - u)
        val w = size.width
        val p = Path()
        p.moveTo(r, 0f)
        p.lineTo(w - r, 0f)
        p.arcTo(Rect(w - 2 * r, 0f, w, b), -90f, 180f, false)
        p.lineTo(x + base, b)
        p.quadraticTo(x + 2 * u, b + 1 * u, x, size.height)
        p.quadraticTo(x - 2 * u, b + 1 * u, x - base, b)
        p.lineTo(r, b)
        p.arcTo(Rect(0f, 0f, 2 * r, b), 90f, 180f, false)
        p.close()
        return Outline.Generic(p)
    }
}

/** 0..<1, the same each time for a seed (iOS's SeededRandom). */
class SeededRandom(seed: Long) {
    private var state: Long = if (seed == 0L) -0x61c8864680b583ebL else seed

    fun next(): Double {
        state = state xor (state shl 13)
        state = state xor (state ushr 7)
        state = state xor (state shl 17)
        return (state ushr 11).toDouble() / (1L shl 53).toDouble()
    }
}

// MARK: - Sound

/**
 * The bubbles' pop, recorded: twelve real pops of bubble wrap
 * (`assets/AgentGames/pop01…12.wav`, cut from CC0 recordings on Freesound —
 * "Bubble wrap" by Macif and "Popping Bubble Wrap" by Dwums96), because a
 * real pop is an instant crack, bright around 6–8 kHz, gone to -20 dB in two
 * or three milliseconds, then a faint plastic tail, and nothing made up from
 * noise or a tone sounded like it.
 */
class PopSound {
    private var pool: SoundPool? = null
    private val ids = mutableListOf<Int>()

    fun start() {
        if (pool != null) return
        val p = SoundPool.Builder()
            .setMaxStreams(6)
            .setAudioAttributes(
                AudioAttributes.Builder()
                    .setUsage(AudioAttributes.USAGE_GAME)
                    .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
                    .build(),
            )
            .build()
        pool = p
        Thread {
            val dir = File(Platform.context.cacheDir, "agentgames-sound").apply { mkdirs() }
            for (i in 1..12) {
                // Copied out of the APK each start (a few kilobytes) so a new
                // version's pops replace the old.
                val name = "pop%02d.wav".format(i)
                val f = File(dir, name)
                runCatching {
                    Platform.context.assets.open("AgentGames/$name").use { src -> f.outputStream().use { src.copyTo(it) } }
                }.onSuccess {
                    val id = p.load(f.path, 1)
                    synchronized(ids) { ids.add(id) }
                }
            }
        }.apply { priority = Thread.MIN_PRIORITY }.start()
    }

    /** Below 1 for the softer crackle of a wrung tube. */
    fun pop(volume: Float = 1f) {
        val p = pool ?: return
        val id = synchronized(ids) { ids.randomOrNull() } ?: return
        p.play(id, volume, volume, 1, 0, 1f)
    }

    fun stop() {
        pool?.release()
        pool = null
        synchronized(ids) { ids.clear() }
    }
}
