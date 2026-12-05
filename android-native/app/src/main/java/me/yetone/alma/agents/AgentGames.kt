// The games offered while an agent works (iOS: Agents/BubbleWrap.swift):
// the working bar's hint, the sheet with its switcher and the agent's
// strip, and the games' sounds. The games themselves are BubbleFilm.kt
// and Firewood.kt.

package me.yetone.alma.agents

import android.graphics.BitmapFactory
import android.media.AudioAttributes
import android.media.SoundPool
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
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
import java.io.FileOutputStream
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.time.Instant
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.exp
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow
import kotlin.math.sin
import kotlin.random.Random

/** The games offered while an agent works. */
enum class AgentGame(val key: String, val title: String, val symbol: String, val tip: String) {
    Bubbles("bubbles", "Bubble Wrap", "circle.grid.2x2", "Restless? Pop some bubbles"),
    Firewood("firewood", "Firewood", "flame", "Restless? Split some firewood");

    companion object {
        const val STORAGE_KEY = "agentGames.game"

        /** The one last played, kept between visits (iOS's @AppStorage). */
        var current by mutableStateOf(load())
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
 * A game to play while an agent works, opened from the working bar: a
 * sheet of bubble wrap to squeeze, or rounds to split on a block. Each keeps
 * its place between visits; the header switches between them. The strip on
 * top keeps the agent in view and says when it's done.
 */
@Composable
fun BubbleWrapSheet(
    agentName: String, status: AgentStatus, working: Boolean, activity: String?, start: Instant,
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
    var split by remember { mutableIntStateOf(0) }
    var total by remember { mutableIntStateOf(Defaults.double(BubbleFilmState.TOTAL_KEY)?.toInt() ?: 0) }
    var fresh by remember { mutableIntStateOf(0) }
    var rolled by remember { mutableStateOf(false) }
    var menu by remember { mutableStateOf(false) }
    val game = AgentGame.current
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
                        if (game == AgentGame.Bubbles) "$popped / $count" else "$split split",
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
            GameStrip(agentName, status, working, needsYou, activity, start, onDismiss, Modifier.padding(start = 16.dp, end = 16.dp, bottom = 12.dp))
            when (game) {
                AgentGame.Bubbles -> {
                    BubbleFilm(
                        fresh, rolled, sound,
                        onCount = { p, c -> popped = p; count = c },
                        onPop = { total += 1; Defaults.set(BubbleFilmState.TOTAL_KEY, total.toDouble()) },
                        onRolled = { rolled = it },
                        modifier = Modifier.weight(1f).fillMaxWidth().padding(horizontal = 12.dp).clip(RoundedCornerShape(16.dp)).testTag("bubbleWrapFilm"),
                    )
                    Row(
                        Modifier.fillMaxWidth().padding(horizontal = 20.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        T(
                            if (rolled) "Turn the phone to wring it" else "$total popped in all",
                            IosFont.footnote.copy(fontFeatureSettings = "tnum"), Theme.Text.tertiary,
                            Modifier.weight(1f).padding(end = 8.dp).testTag("bubbleWrapFooter"), maxLines = 2,
                        )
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
                AgentGame.Firewood -> FirewoodYard(
                    sound,
                    onCount = { split = it },
                    modifier = Modifier.weight(1f).fillMaxWidth().padding(start = 12.dp, end = 12.dp, bottom = 12.dp)
                        .clip(RoundedCornerShape(16.dp)).testTag("firewoodYard"),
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

/** The working bar's hint: a small glass tip rising off Alma's animation. */
@Composable
fun BubbleWrapTip(modifier: Modifier = Modifier, open: () -> Unit) {
    val game = AgentGame.current
    // The pictures are decoded once; start while the game is only offered.
    val density = androidx.compose.ui.platform.LocalDensity.current.density
    val dark = LocalDark.current
    LaunchedEffect(game, dark) {
        withContext(Dispatchers.Default) {
            when (game) {
                AgentGame.Bubbles -> BubbleArt.make(dark, density)
                AgentGame.Firewood -> FirewoodArt.warm()
            }
        }
    }
    Row(
        modifier.floatingChrome(TipShape).pressable { open() }
            .padding(start = 9.dp, end = 10.dp, top = 6.dp, bottom = 6.dp + TipShape.TAIL)
            .testTag("bubbleWrapTip"),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Sym(game.symbol, IosFont.caption, Theme.Text.secondary)
        T(game.tip, IosFont.caption, Theme.Text.primary, maxLines = 1)
        Sym("chevron.right", IosFont.caption2.semibold, Theme.Text.tertiary)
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
 * The games' sounds. A bubble's pop is recorded: twelve real pops of bubble
 * wrap (`assets/AgentGames/pop01…12.wav`, cut from CC0 recordings on
 * Freesound — "Bubble wrap" by Macif and "Popping Bubble Wrap" by Dwums96),
 * because a real pop is an instant crack, bright around 6–8 kHz, gone to
 * -20 dB in two or three milliseconds, then a faint plastic tail, and nothing
 * made up from noise or a tone sounded like it. The rest are made up at
 * start. The axe biting is a hard click and the ring of the
 * round's wood; a split adds the crackle of fibres tearing; a round set on
 * the block is a dull knock. The axe's swish through the air, the skid of
 * a blow that glances, and the clack of firewood landing come with them.
 * Each one a little different every time.
 */
class PopSound {
    enum class Kind { Pop, Chop, Split, Knock, Swish, Glance, Clatter }

    private var pool: SoundPool? = null
    private val ids = HashMap<Kind, MutableList<Int>>()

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
            for ((kind, n) in listOf(
                Kind.Pop to 12, Kind.Chop to 6, Kind.Split to 4, Kind.Knock to 4, Kind.Swish to 4, Kind.Glance to 4, Kind.Clatter to 6,
            )) {
                for (i in 0 until n) {
                    if (kind == Kind.Pop) {
                        // A recording, copied out of the APK each start (a few
                        // kilobytes) so a new version's pops replace the old.
                        val name = "pop%02d.wav".format(i + 1)
                        val f = File(dir, name)
                        runCatching {
                            Platform.context.assets.open("AgentGames/$name").use { src -> f.outputStream().use { src.copyTo(it) } }
                        }.onSuccess {
                            val id = p.load(f.path, 1)
                            synchronized(ids) { ids.getOrPut(kind) { mutableListOf() }.add(id) }
                        }
                        continue
                    }
                    val samples = when (kind) {
                        Kind.Swish -> swishSamples()
                        Kind.Glance -> glanceSamples()
                        Kind.Clatter -> clatterSamples()
                        else -> woodSamples(kind)
                    }
                    val f = File(dir, "${kind.name.lowercase()}$i.wav")
                    runCatching { writeWav(f, samples) }.onSuccess {
                        val id = p.load(f.path, 1)
                        synchronized(ids) { ids.getOrPut(kind) { mutableListOf() }.add(id) }
                    }
                }
            }
        }.apply { priority = Thread.MIN_PRIORITY }.start()
    }

    /** A softer one for the crackle of a wrung tube. */
    fun pop(volume: Float = 1f) = play(Kind.Pop, volume)
    fun chop() = play(Kind.Chop)
    fun split() = play(Kind.Split)
    fun knock() = play(Kind.Knock)
    fun swish() = play(Kind.Swish)
    fun glance() = play(Kind.Glance)
    fun clatter() = play(Kind.Clatter)

    private fun play(kind: Kind, volume: Float = 1f) {
        val p = pool ?: return
        val id = synchronized(ids) { ids[kind]?.randomOrNull() } ?: return
        p.play(id, volume, volume, 1, 0, 1f)
    }

    fun stop() {
        pool?.release()
        pool = null
        synchronized(ids) { ids.clear() }
    }

    private companion object {
        const val RATE = 44_100

        /** RBJ biquad. */
        class Biquad(val b0: Double, val b1: Double, val b2: Double, val a1: Double, val a2: Double) {
            private var x1 = 0.0; private var x2 = 0.0; private var y1 = 0.0; private var y2 = 0.0

            /** The same filter state under new coefficients, for a sweep. */
            fun carrying(old: Biquad): Biquad {
                x1 = old.x1; x2 = old.x2; y1 = old.y1; y2 = old.y2
                return this
            }

            fun run(x: Double): Double {
                val y = b0 * x + b1 * x1 + b2 * x2 - a1 * y1 - a2 * y2
                x2 = x1; x1 = x; y2 = y1; y1 = y
                return y
            }

            companion object {
                fun bandPass(f0: Double, q: Double): Biquad {
                    val w0 = 2 * PI * f0 / RATE; val alpha = sin(w0) / (2 * q); val a0 = 1 + alpha
                    return Biquad(alpha / a0, 0.0, -alpha / a0, -2 * cos(w0) / a0, (1 - alpha) / a0)
                }

                fun highPass(f0: Double): Biquad {
                    val w0 = 2 * PI * f0 / RATE; val alpha = sin(w0) / (2 * 0.707); val a0 = 1 + alpha; val c = cos(w0)
                    return Biquad((1 + c) / 2 / a0, -(1 + c) / a0, (1 + c) / 2 / a0, -2 * c / a0, (1 - alpha) / a0)
                }
            }
        }

        fun r(a: Double, b: Double) = Random.nextDouble(a, b)

        fun buffer(seconds: Double, gain: Double, fill: (Double) -> Double): FloatArray {
            val frames = (RATE * seconds).toInt()
            val out = FloatArray(frames)
            var peak = 0.0
            for (i in 0 until frames) {
                val s = fill(i.toDouble() / RATE)
                out[i] = s.toFloat()
                peak = maxOf(peak, abs(s))
            }
            if (peak > 0) for (i in 0 until frames) out[i] = (out[i] * gain / peak).toFloat()
            // A short fade at the end so nothing clicks.
            val tail = (RATE * 0.005).toInt()
            for (k in 0 until tail) out[frames - 1 - k] *= k.toFloat() / tail
            return out
        }

        /** The axe coming down: noise through a band that rises and swells
         *  as the head speeds up, cut off where it meets the wood. */
        fun swishSamples(): FloatArray {
            val seconds = 0.16
            val f0 = r(380.0, 520.0); val f1 = r(1300.0, 1800.0)
            var bp = Biquad.bandPass(f0, 1.1)
            var low = 0.0
            var i = 0
            return buffer(seconds, 0.32) { t ->
                val u = t / seconds
                if (i++ % 64 == 0) bp = Biquad.bandPass(f0 * (f1 / f0).pow(u), 1.1).carrying(bp)
                low += (r(-1.0, 1.0) - low) * 0.5
                // Up as it speeds through the air, gone in the last few ms.
                val env = u.pow(1.6) * (if (u > 0.94) max(0.0, (1 - u) / 0.06) else 1.0)
                bp.run(low) * env
            }
        }

        /** The edge skidding off: a bright click, a thin ring, a little scrape. */
        fun glanceSamples(): FloatArray {
            val click = Biquad.highPass(3000.0)
            val scrape = Biquad.bandPass(r(3200.0, 4200.0), 2.5)
            val ring = r(1900.0, 2400.0)
            var phase = 0.0; var phase2 = 0.0
            return buffer(0.2, 0.5) { t ->
                phase += 2 * PI * ring / RATE
                phase2 += 2 * PI * ring * 2.76 / RATE
                var s = click.run(r(-1.0, 1.0) * exp(-t / 0.001)) * 1.4
                s += (sin(phase) * 0.35 + sin(phase2) * 0.15) * exp(-t / 0.05)
                s += scrape.run(r(-1.0, 1.0)) * 0.5 * exp(-t / 0.03)
                s
            }
        }

        /** A split stick landing on hard ground: a dry, hollow clack, higher
         *  and shorter than the block's knock. */
        fun clatterSamples(): FloatArray {
            val base = r(380.0, 560.0)
            val modes = listOf(Triple(base, 1.0, 0.03), Triple(base * r(2.6, 2.9), 0.5, 0.018), Triple(base * r(5.2, 5.8), 0.25, 0.01))
            val phases = DoubleArray(modes.size) { r(0.0, 2 * PI) }
            val click = Biquad.highPass(1500.0)
            return buffer(0.12, r(0.3, 0.42)) { t ->
                var s = click.run(r(-1.0, 1.0) * exp(-t / 0.002)) * 0.9
                for ((k, m) in modes.withIndex()) {
                    phases[k] += 2 * PI * m.first / RATE
                    s += sin(phases[k]) * m.second * exp(-t / m.third) * 0.5
                }
                s
            }
        }

        /** A blow on wood: the click of contact, the round's body ringing in
         *  a few inharmonic modes, the block's low thud under it; for a
         *  split, the fibres giving way in a crackle that trails off. */
        fun woodSamples(kind: Kind): FloatArray {
            val soft = kind == Kind.Knock
            val base = if (soft) r(150.0, 190.0) else r(210.0, 280.0)
            val modes = listOf(
                Triple(base, 1.0, if (soft) 0.05 else 0.07),
                Triple(base * r(2.3, 2.5), 0.6, if (soft) 0.03 else 0.045),
                Triple(base * r(4.1, 4.6), 0.35, 0.025),
                Triple(base * r(6.8, 7.6), 0.2, 0.015),
            )
            val phases = DoubleArray(modes.size) { r(0.0, 2 * PI) }
            val click = Biquad.highPass(if (soft) 900.0 else 2200.0)
            val crackle = Biquad.bandPass(r(1800.0, 2600.0), 0.9)
            val thud0 = if (soft) 95.0 else r(70.0, 90.0)
            var thudPhase = 0.0
            val seconds = if (kind == Kind.Split) 0.42 else if (soft) 0.18 else 0.26
            return buffer(seconds, if (soft) 0.45 else if (kind == Kind.Split) 0.95 else 0.85) { t ->
                var s = click.run(r(-1.0, 1.0) * exp(-t / (if (soft) 0.003 else 0.0015))) * (if (soft) 0.6 else 1.6)
                for ((k, m) in modes.withIndex()) {
                    phases[k] += 2 * PI * m.first / RATE
                    s += sin(phases[k]) * m.second * exp(-t / m.third) * 0.5
                }
                thudPhase += 2 * PI * thud0 / RATE
                s += sin(thudPhase) * (if (soft) 0.9 else 0.6) * exp(-t / (if (soft) 0.04 else 0.05))
                if (kind == Kind.Split && t > 0.004) {
                    // Sparse grains, thinning out, as the halves tear apart.
                    val density = 0.06 * exp(-(t - 0.004) / 0.09)
                    val grain = if (Random.nextDouble() < density) r(-1.0, 1.0) else 0.0
                    s += crackle.run(grain * 6 + r(-1.0, 1.0) * 0.25 * exp(-t / 0.05)) * 1.4
                }
                s
            }
        }

        fun writeWav(f: File, samples: FloatArray) {
            val data = ByteBuffer.allocate(samples.size * 2).order(ByteOrder.LITTLE_ENDIAN)
            for (s in samples) data.putShort((s.coerceIn(-1f, 1f) * 32767).toInt().toShort())
            val h = ByteBuffer.allocate(44).order(ByteOrder.LITTLE_ENDIAN)
            h.put("RIFF".toByteArray()).putInt(36 + data.capacity()).put("WAVE".toByteArray())
            h.put("fmt ".toByteArray()).putInt(16).putShort(1).putShort(1).putInt(RATE).putInt(RATE * 2).putShort(2).putShort(16)
            h.put("data".toByteArray()).putInt(data.capacity())
            FileOutputStream(f).use { it.write(h.array()); it.write(data.array()) }
        }
    }
}
