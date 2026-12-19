// The bubble wrap (iOS: BubbleFilmView in Agents/BubbleWrap.swift): a
// sheet of photographed bubbles to squeeze, one finger or several, kept
// between visits.

package me.yetone.alma.agents

import android.graphics.Bitmap
import android.graphics.BitmapShader
import android.graphics.Canvas as ACanvas
import android.graphics.Paint
import android.graphics.PorterDuff
import android.graphics.PorterDuffXfermode
import android.graphics.RadialGradient
import android.graphics.Rect
import android.graphics.RectF
import android.graphics.Shader
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Box
import android.content.Context
import android.hardware.Sensor
import android.hardware.SensorEvent
import android.hardware.SensorEventListener
import android.hardware.SensorManager
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.input.pointer.PointerId
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.LocalReduceMotion
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.Platform
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.exp
import kotlin.math.sin
import kotlin.math.ceil
import kotlin.math.floor
import kotlin.math.hypot
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow
import kotlin.math.roundToInt
import kotlin.random.Random

internal object BubbleFilmState {
    /** In dp, as iOS's points. */
    const val RADIUS = 18f
    const val GAP = 6f
    /** Shorter than this is a graze, and the bubble springs back (ms). */
    const val GRAZE = 45L
    /** A finger rolling across the film bursts every bubble whose middle it passes this close to (dp), however fast it goes. */
    const val CORE = RADIUS * 0.6f
    const val LEVELS = 8
    const val SOFT_REST = 0.3f
    /** ALMA_DEV_BUBBLES=soft: every bubble under-filled, for a test. */
    val allSoft by lazy { DevFlags.env("ALMA_DEV_BUBBLES")?.contains("soft") == true }

    /** Whether the bubble with this seed is an under-filled one: about one in nine. */
    fun isSoft(seed: Long): Boolean {
        val g = SeededRandom(seed or 1L)
        g.next(); g.next()
        return g.next() < 0.11
    }

    /** How long a soft bubble must be held before it gives (ms), after `tries` presses that didn't burst it. */
    fun softNeed(tries: Int, r: Float): Long = ((550f + 250f * r) * 0.6f.pow(min(tries, 4))).toLong()
    const val SAVED_KEY = "agentGames.bubbles.sheet"
    const val TOTAL_KEY = "bubbleWrap.total"
    const val MAX_TWIST = 2.4f
    const val ROLL_MS = 450f
    /** A finished sheet fills again where it lies (X: @ggnnggez): the wave
     *  spreads out from the last bubble popped and reaches the farthest one
     *  after INFLATE_SPREAD_MS; each bubble takes INFLATE_MS to swell from a
     *  flat, slightly small one past full and settle (iOS: inflateSpread). */
    const val INFLATE_SPREAD_MS = 300f
    const val INFLATE_MS = 340f
    const val INFLATE_FROM = 0.9f
    const val INFLATE_OVER = 1.035f
    const val INFLATE_PEAK = 0.55f

    fun grid(w: Float, h: Float): Pair<Int, Int> {
        val r = RADIUS; val pitch = 2 * r + GAP; val rowH = pitch * 0.866f
        val cols = floor((w - 12 - 2 * r - pitch / 2) / pitch).toInt() + 1
        val rows = floor((h - 12 - 2 * r) / rowH).toInt() + 1
        return max(cols, 1) to max(rows, 1)
    }
}

/** One sheet: where its bubbles are, in dp, and how each one is doing. */
private class Sheet(val cols: Int, val rows: Int, val seed: Long, w: Float, h: Float, gone: Set<Int>) {
    val n = cols * rows
    val cx = FloatArray(n)
    val cy = FloatArray(n)
    val seeds = LongArray(n)
    val popped = BooleanArray(n)
    /** How flat each one is, 0...1. */
    val squeeze = FloatArray(n)
    /** When the finger came down on it (ms); -1 while not held. */
    val pressedAt = LongArray(n) { -1 }
    /** How long it holds before it gives (ms). */
    val need = LongArray(n) { 150 }
    /** How much wringing each one takes before it gives: those in the
     *  middle of the tube, where it's squeezed most, give first. */
    val limits = FloatArray(n)
    /** Under-filled, as a few are on a real sheet (about one in nine, the
     *  same ones on a sheet brought back): it sits a little flat, a quick
     *  press only pushes its air aside, and it takes a firm hold (shorter
     *  with every try) before it gives, quietly. */
    val soft = BooleanArray(n)
    /** Presses a soft one has had without bursting. */
    val tries = IntArray(n)
    fun rest(i: Int) = if (soft[i]) BubbleFilmState.SOFT_REST else 0f
    var left = 0f
    var span = 1f

    init {
        val r = BubbleFilmState.RADIUS; val pitch = 2 * r + BubbleFilmState.GAP; val rowH = pitch * 0.866f
        val used = (cols - 1) * pitch + pitch / 2 + 2 * r
        val left = (w - used) / 2 + r
        val top = (h - (rows - 1) * rowH) / 2
        for (j in 0 until rows) for (i in 0 until cols) {
            val k = j * cols + i
            cx[k] = left + i * pitch + (if (j % 2 == 1) pitch / 2 else 0f)
            cy[k] = top + j * rowH
            seeds[k] = (seed xor (k.toLong() * -0x61c8864680b583ebL)) ushr 7
            popped[k] = k in gone
            val g = SeededRandom(seeds[k] or 1L)
            g.next()
            val u = (cx[k] - left + r) / max(used, 1f)
            limits[k] = (0.3f + 12.7f * g.next().toFloat()) * (0.7f + 1.2f * abs(u - 0.5f))
            soft[k] = BubbleFilmState.allSoft || BubbleFilmState.isSoft(seeds[k])
            if (soft[k]) { limits[k] *= 1.5f; squeeze[k] = BubbleFilmState.SOFT_REST }
        }
        this.left = left
        span = max((cols - 1) * pitch + pitch / 2, 1f)
    }

    val poppedCount get() = popped.count { it }
}

/** A finished sheet filling again in place: the flat one left under the
 *  new one, and when each new bubble starts to swell (ms after `start`). */
private class Refill(val flat: Sheet, val sheet: Sheet, val start: Long, val delays: LongArray, val reduce: Boolean) {
    val end = start + if (reduce) 200L else (delays.maxOrNull() ?: 0L) + BubbleFilmState.INFLATE_MS.toLong()
    /** Still swelling: it can't be pressed before it's full. */
    fun filling(i: Int, now: Long) = !reduce && i < delays.size && now < start + delays[i] + BubbleFilmState.INFLATE_MS
}

/** Rolled up: the film curled into a tube along its width, to be wrung. */
private class Tube {
    /** How far it's rolled, 0 flat ... 1 a tube. */
    var roll = 0f
    var from = 0f
    var start = 0L
    var on = false
    /** Turned about its axis, and the right end against the left. */
    var spin = 0f
    var twist = 0f
    /** Wringing done so far; a bubble gives when it passes its limit. */
    var strain = 0f
    val cracking = ArrayDeque<Int>()
    var nextCrack = 0L
    var lastWring = 0L
    var lastFrame = 0L
    var hold = false
    /** The phone's turn rate from the gyroscope (rad/s), read each frame. */
    @Volatile var rate = 0f
    val fingers = HashMap<PointerId, Offset>()
}

/**
 * The film: a bubble pressed in sinks for a moment, a little longer for
 * some than others, and bursts; let go too soon and it springs back. A
 * finger rolled across pops one after another, and the film holds on to
 * the drag so the sheet doesn't come down with it. When every bubble is
 * gone, a new sheet slides in.
 */
@Composable
internal fun BubbleFilm(
    fresh: Int,
    rolled: Boolean,
    sound: PopSound,
    onCount: (Int, Int) -> Unit,
    onPop: () -> Unit,
    onRolled: (Boolean) -> Unit,
    modifier: Modifier,
    onKept: () -> Unit = {},
) {
    val density = LocalDensity.current.density
    val dark = LocalDark.current
    val reduce = LocalReduceMotion.current
    val scope = rememberCoroutineScope()
    val count by rememberUpdatedState(onCount)
    val popCb by rememberUpdatedState(onPop)
    val rolledCb by rememberUpdatedState(onRolled)
    val keptCb by rememberUpdatedState(onKept)
    val tube = remember { Tube() }
    var size by remember { mutableStateOf(IntSize.Zero) }
    var sheet by remember { mutableStateOf<Sheet?>(null) }
    var old by remember { mutableStateOf<Sheet?>(null) }
    val slide = remember { Animatable(1f) }
    var frame by remember { mutableIntStateOf(0) }
    var art by remember { mutableStateOf(BubbleArt.cached(dark, density)) }
    var running by remember { mutableStateOf(false) }
    var refilling by remember { mutableStateOf(false) }
    var refill by remember { mutableStateOf<Refill?>(null) }
    // The wave of a refill starts here.
    val lastPopped = remember { intArrayOf(-1) }
    val held = remember { HashMap<PointerId, Int>() }
    // How close each finger has come to the middle of the bubble it holds (dp).
    val nearest = remember { HashMap<PointerId, Float>() }

    LaunchedEffect(dark, density) {
        art = BubbleArt.cached(dark, density) ?: withContext(Dispatchers.Default) { BubbleArt.make(dark, density) }
    }

    fun save(s: Sheet) {
        Defaults.setJson(
            BubbleFilmState.SAVED_KEY,
            JsonValue.of("cols" to s.cols, "rows" to s.rows, "seed" to s.seed.toDouble(), "popped" to (0 until s.n).filter { s.popped[it] }),
        )
    }

    fun report() { sheet?.let { count(it.poppedCount, it.n) } }

    fun make(resume: Boolean): Sheet? {
        if (size.width <= 0 || size.height <= 0) return null
        val w = size.width / density; val h = size.height / density
        val (cols, rows) = BubbleFilmState.grid(w, h)
        val saved = if (resume) Defaults.json(BubbleFilmState.SAVED_KEY)?.takeIf { it["cols"]?.int == cols && it["rows"]?.int == rows } else null
        val seed = saved?.get("seed")?.long?.takeIf { it > 0 } ?: Random.nextLong(1, 1L shl 52)
        val gone = saved?.get("popped")?.array?.mapNotNull { it.int }?.toSet() ?: emptySet()
        return Sheet(cols, rows, seed, w, h, gone)
    }

    fun newSheet() {
        val next = make(resume = false) ?: return
        if (tube.on || tube.roll > 0) {
            tube.on = false; tube.roll = 0f; tube.spin = 0f; tube.twist = 0f; tube.hold = false
            rolledCb(false)
        }
        tube.strain = 0f
        tube.cracking.clear()
        held.clear()
        refill = null
        old = sheet
        sheet = next
        refilling = false
        report(); save(next)
        scope.launch {
            if (reduce) { slide.snapTo(1f) } else {
                slide.snapTo(0f)
                slide.animateTo(1f, tween(420, easing = CubicBezierEasing(0.23f, 1f, 0.32f, 1f)))
            }
            old = null
        }
    }

    // Popped to the last bubble: the same film fills again. A new sheet all
    // the same (a new seed, the count back to none), drawn over the finished
    // one, each bubble swelling up out of the flat one under it in a wave
    // from the last one popped. A bubble can be pressed once it's full.
    fun refillSheet() {
        val done = sheet ?: return
        val next = make(resume = false) ?: return
        if (tube.on || tube.roll > 0) {
            tube.on = false; tube.roll = 0f; tube.spin = 0f; tube.twist = 0f; tube.hold = false
            rolledCb(false)
        }
        tube.strain = 0f
        tube.cracking.clear()
        held.clear()
        old = null
        val o = lastPopped[0].takeIf { it in 0 until done.n }
        val ox = if (o != null) done.cx[o] else size.width / density / 2
        val oy = if (o != null) done.cy[o] else size.height / density / 2
        val far = max(1f, (0 until next.n).maxOfOrNull { hypot(next.cx[it] - ox, next.cy[it] - oy) } ?: 1f)
        val delays = LongArray(next.n) { i ->
            // Out at an even pace, a few ms either way so it reads as air
            // finding its way back rather than a ruled line.
            val g = SeededRandom(next.seeds[i] xor 0x5BD1E995L)
            val d = hypot(next.cx[i] - ox, next.cy[i] - oy)
            max(0f, BubbleFilmState.INFLATE_SPREAD_MS * d / far + (g.next().toFloat() - 0.5f) * 24f).toLong()
        }
        val r = Refill(done, next, android.os.SystemClock.uptimeMillis(), delays, reduce)
        refill = r
        sheet = next
        refilling = false
        lastPopped[0] = -1
        report(); save(next)
        if (!reduce) {
            // A soft tick as it starts, a fainter one as the wave reaches the far edge.
            Haptics.impact(Haptics.Impact.Soft)
            scope.launch {
                delay(delays.maxOrNull() ?: 0L)
                if (refill === r) Haptics.selection()
            }
        }
    }

    fun pop(s: Sheet, i: Int, wrung: Boolean = false) {
        if (i !in 0 until s.n || s.popped[i]) return
        s.popped[i] = true
        lastPopped[0] = i
        s.pressedAt[i] = -1
        held.entries.removeAll { it.value == i }
        val dull = s.soft[i]
        Haptics.impact(if (wrung || dull) Haptics.Impact.Light else Haptics.Impact.Rigid)
        sound.pop(if (wrung) Random.nextDouble(0.45, 0.85).toFloat() else if (dull) Random.nextDouble(0.5, 0.65).toFloat() else 1f)
        popCb()
        frame++
        report(); save(s)
        if (!refilling && s.popped.isNotEmpty() && s.popped.all { it }) {
            refilling = true
            // Popped to the last bubble: this sheet goes with the others.
            if (BubbleKeepsakes.keep(KeptSheet(s.cols, s.rows, s.seed, System.currentTimeMillis()))) keptCb()
            scope.launch {
                delay(650)
                if (refilling && sheet === s && tube.on) {
                    // Wrung out: open it to show, then fill it again.
                    tube.on = false; tube.from = tube.roll; tube.start = android.os.SystemClock.uptimeMillis(); tube.hold = false
                    rolledCb(false)
                    delay(900)
                }
                if (refilling && sheet === s) refillSheet()
            }
        }
    }

    /** Turns to `t`; only tightening wrings, so letting go and twisting
     *  back the other way squeezes again from flat. */
    fun wring(s: Sheet, t: Float, now: Long) {
        val new = t.coerceIn(-BubbleFilmState.MAX_TWIST, BubbleFilmState.MAX_TWIST)
        val tighter = if ((new >= 0) == (tube.twist >= 0)) max(0f, abs(new) - abs(tube.twist)) else abs(new)
        tube.twist = new
        tube.lastWring = now
        if (!tube.on || tighter <= 0) return
        tube.strain += tighter
        val gave = (0 until s.n).filter { !s.popped[it] && s.limits[it] <= tube.strain && it !in tube.cracking }.shuffled()
        tube.cracking.addAll(gave)
    }

    fun stepTube(s: Sheet, now: Long) {
        val dt = (if (tube.lastFrame > 0) (now - tube.lastFrame).coerceIn(1, 50) else 16) / 1000f
        tube.lastFrame = now
        val target = if (tube.on) 1f else 0f
        if (tube.roll != target) {
            tube.roll = if (reduce) target else {
                val t = min(1f, (now - tube.start) / BubbleFilmState.ROLL_MS)
                if (t >= 1) target else tube.from + (target - tube.from) * ROLL_EASE.transform(t)
            }
            if (tube.roll == 0f) { tube.spin = 0f; tube.twist = 0f }
        }
        if (tube.on) {
            val a = tube.rate
            val live = abs(a) - 0.35f
            if (live > 0) wring(s, tube.twist + live * (if (a > 0) 1 else -1) * 1.4f * dt, now)
            if (!tube.hold && now - tube.lastWring > 400 && tube.twist != 0f) {
                // Let go: it unwinds.
                tube.twist *= exp(-4f * dt)
                if (abs(tube.twist) < 0.005f) tube.twist = 0f
            }
        }
        if (tube.cracking.isNotEmpty() && now >= tube.nextCrack) {
            pop(s, tube.cracking.removeFirst(), wrung = true)
            tube.nextCrack = now + Random.nextLong(12, 46)
        }
    }

    // Frames while any bubble is held or springing back.
    fun animate() {
        if (running) return
        running = true
        scope.launch {
            while (true) {
                val now = withFrameNanos { it } / 1_000_000
                val s = sheet ?: break
                var busy = tube.on || tube.roll > 0 || tube.cracking.isNotEmpty()
                stepTube(s, now)
                for (i in 0 until s.n) {
                    if (s.popped[i]) continue
                    val at = s.pressedAt[i]
                    if (at >= 0) {
                        val t = min(1f, (now - at).toFloat() / s.need[i])
                        val rest = s.rest(i)
                        s.squeeze[i] = rest + (1 - rest) * (1 - (1 - t).pow(4))
                        busy = true
                        if (t >= 1) pop(s, i)
                    } else if (s.squeeze[i] > s.rest(i)) {
                        s.squeeze[i] = max(s.rest(i), s.squeeze[i] - 0.2f)
                        busy = true
                    }
                }
                frame++
                if (!busy) break
            }
            tube.lastFrame = 0
            running = false
        }
    }

    // One finger up or down turns the tube; two, one on each side, moved
    // opposite ways wring it.
    fun turn(s: Sheet, moves: List<Triple<PointerId, Offset, Offset>>, now: Long) {
        if (moves.isEmpty()) return
        val r = tubeRadius(s)
        val dys = moves.map { (_, from, to) -> to.x / density to (to.y - from.y) / density }
        tube.spin += dys.map { it.second }.average().toFloat() / r
        if (dys.size >= 2) {
            val sorted = dys.sortedBy { it.first }
            wring(s, tube.twist + (sorted.last().second - sorted.first().second) / r, now)
        }
        animate()
    }

    // Still filling after a refill: not to be pressed yet.
    fun filling(s: Sheet, i: Int, now: Long) = refill?.let { it.sheet === s && it.filling(i, now) } == true

    fun index(s: Sheet, p: Offset): Int? {
        val x = p.x / density; val y = p.y / density
        val r = BubbleFilmState.RADIUS + 3
        val now = android.os.SystemClock.uptimeMillis()
        for (i in 0 until s.n) if (!s.popped[i] && !filling(s, i, now) && hypot(s.cx[i] - x, s.cy[i] - y) <= r) return i
        return null
    }

    fun take(id: PointerId, p: Offset, now: Long) {
        val s = sheet ?: return
        val i = index(s, p) ?: return
        if (s.pressedAt[i] >= 0) return
        held[id] = i
        nearest[id] = hypot(s.cx[i] - p.x / density, s.cy[i] - p.y / density)
        s.pressedAt[i] = now
        s.need[i] = if (s.soft[i]) BubbleFilmState.softNeed(s.tries[i], Random.nextFloat()) else Random.nextLong(80, 261)
        Haptics.impact(Haptics.Impact.Soft)
        animate()
    }

    fun release(id: PointerId, burst: Boolean, now: Long) {
        nearest.remove(id)
        val s = sheet ?: return
        val i = held.remove(id) ?: return
        if (i >= s.n) return
        val at = s.pressedAt[i]
        if (at < 0) return
        s.pressedAt[i] = -1
        if (s.soft[i]) {
            // Let go too soon: the air slides back, a little less of it.
            if (now - at >= BubbleFilmState.GRAZE) { s.tries[i]++; Haptics.impact(Haptics.Impact.Soft) }
            animate()
        } else if (burst && now - at >= BubbleFilmState.GRAZE) pop(s, i) else animate()
    }

    // A finger moving from `from` to `to` (px).
    fun roll(s: Sheet, id: PointerId, from: Offset, to: Offset, now: Long) {
        val ax = from.x / density; val ay = from.y / density
        val bx = to.x / density; val by = to.y / density
        // How far (cx, cy) is from the segment, and where along it (0..1) it comes nearest.
        fun distance(cx: Float, cy: Float): Pair<Float, Float> {
            val dx = bx - ax; val dy = by - ay; val len2 = dx * dx + dy * dy
            val along = if (len2 > 0) ((cx - ax) * dx + (cy - ay) * dy).div(len2).coerceIn(0f, 1f) else 0f
            return hypot(ax + along * dx - cx, ay + along * dy - cy) to along
        }
        // A quick finger skips past whole bubbles between two events:
        // each one it rolled over bursts, in the order it crossed them.
        val rolled = ArrayList<Pair<Int, Float>>()
        for (i in 0 until s.n) {
            if (s.popped[i] || s.soft[i] || held[id] == i || filling(s, i, now)) continue
            if (hypot(s.cx[i] - bx, s.cy[i] - by) <= BubbleFilmState.RADIUS + 3) continue
            val (d, along) = distance(s.cx[i], s.cy[i])
            if (d <= BubbleFilmState.CORE) rolled += i to along
        }
        for ((i, _) in rolled.sortedBy { it.second }) pop(s, i)

        val under = index(s, to)
        val cur = held[id]
        if (cur != null && cur < s.n) {
            val near = min(nearest[id] ?: Float.MAX_VALUE, distance(s.cx[cur], s.cy[cur]).first)
            nearest[id] = near
            if (under == cur) return
            if (near <= BubbleFilmState.CORE && !s.soft[cur]) {
                // Rolled over its middle: it gives as the finger leaves.
                held.remove(id); nearest.remove(id)
                pop(s, cur)
            } else {
                release(id, burst = false, now = now)
            }
        }
        if (under != null && held[id] == null) take(id, to, now)
    }

    // A size the sheet fits: the saved one if it's the same grid.
    LaunchedEffect(size) {
        val s = sheet
        if (size.width <= 0) return@LaunchedEffect
        val (cols, rows) = BubbleFilmState.grid(size.width / density, size.height / density)
        if (s == null || s.cols != cols || s.rows != rows) {
            refill = null
            // The bubbles queued to give were the old grid's: turning the
            // phone while it's rolled wrings it (the gyroscope), so they
            // were still queued when the turn laid out a new grid, and
            // the next one burst was past its end (Discord: TheSiren).
            tube.cracking.clear()
            tube.strain = 0f
            sheet = make(resume = true)?.also { save(it) }
            held.clear()
            report()
        }
    }
    // Frames while a refill swells, then it's done.
    LaunchedEffect(refill) {
        val r = refill ?: return@LaunchedEffect
        while (true) {
            val now = withFrameNanos { it } / 1_000_000
            frame++
            if (now >= r.end) break
        }
        if (refill === r) refill = null
    }
    // Roll Up / Unroll from the footer.
    LaunchedEffect(rolled) {
        if (rolled == tube.on) return@LaunchedEffect
        tube.on = rolled
        tube.from = tube.roll
        tube.start = android.os.SystemClock.uptimeMillis()
        tube.fingers.clear()
        if (rolled) {
            refill = null
            val now = tube.start
            for (id in held.keys.toList()) release(id, burst = false, now = now)
            tube.spin = 0f; tube.twist = 0f
        } else {
            tube.hold = false
            // Unwinds the shortest way round.
            tube.spin = Math.IEEEremainder(tube.spin.toDouble(), 2 * PI).toFloat()
        }
        animate()
    }
    // The phone turned like a wheel, or tipped about the tube, wrings it.
    DisposableEffect(rolled) {
        val sm = if (rolled) Platform.context.getSystemService(Context.SENSOR_SERVICE) as? SensorManager else null
        val gyro = sm?.getDefaultSensor(Sensor.TYPE_GYROSCOPE)
        val listener = object : SensorEventListener {
            override fun onSensorChanged(e: SensorEvent) {
                val x = e.values[0]; val z = e.values[2]
                tube.rate = if (abs(z) >= abs(x)) z else -x
            }
            override fun onAccuracyChanged(sensor: Sensor?, accuracy: Int) {}
        }
        if (gyro != null) sm.registerListener(listener, gyro, SensorManager.SENSOR_DELAY_GAME)
        onDispose { sm?.unregisterListener(listener); tube.rate = 0f }
    }
    // New Sheet from the header.
    var seenFresh by remember { mutableIntStateOf(fresh) }
    LaunchedEffect(fresh) {
        if (fresh != seenFresh) { seenFresh = fresh; newSheet() }
    }
    // ALMA_DEV_BUBBLES=open,play: some popped and two held part way, for a
    // still; =refill: all but one popped, then that one, so the sheet fills
    // again (=refill,loop: again every few seconds, for a recording).
    LaunchedEffect(sheet != null, art != null) {
        val dev = DevFlags.env("ALMA_DEV_BUBBLES") ?: return@LaunchedEffect
        val s = sheet ?: return@LaunchedEffect
        if (art == null || !(dev.contains("play") || dev.contains("all") || dev.contains("twist") || dev.contains("refill"))) return@LaunchedEffect
        delay(1000)
        if (dev.contains("refill")) {
            do {
                val cur = sheet ?: break
                // The last one low on the left, so the wave has far to go.
                val last = min(cur.n - 1, (cur.rows * 2 / 3) * cur.cols + cur.cols / 4)
                for (i in 0 until cur.n) if (i != last) pop(cur, i)
                frame++
                // Long enough for a test to read the count before it goes.
                delay(if (dev.contains("loop")) 1200 else 4000)
                pop(cur, last)
                delay(3000)
            } while (dev.contains("loop"))
            return@LaunchedEffect
        }
        if (dev.contains("twist")) {
            // ALMA_DEV_BUBBLES=twist: rolled up and wrung, then held twisted for a still.
            rolledCb(true)
            delay(800)
            for (k in 0 until 5) {
                wring(s, if (k % 2 == 0) BubbleFilmState.MAX_TWIST else -BubbleFilmState.MAX_TWIST, android.os.SystemClock.uptimeMillis())
                animate()
                delay(500)
            }
            tube.hold = true
            wring(s, 1.9f, android.os.SystemClock.uptimeMillis())
            return@LaunchedEffect
        }
        val g = SeededRandom(42)
        for (i in 0 until s.n) if (dev.contains("all") || g.next() < 0.35) pop(s, i)
        if (dev.contains("play")) for ((i, sq) in listOf(s.n / 2 to 0.55f, s.n / 2 + 3 to 1f)) {
            if (i < s.n && !s.popped[i]) s.squeeze[i] = sq
        }
        frame++
    }

    Box(
        modifier
            .onSizeChanged { size = it }
            .semantics { contentDescription = "Bubble Wrap" }
            .pointerInput(Unit) {
                awaitPointerEventScope {
                    while (true) {
                        val ev = awaitPointerEvent()
                        val now = android.os.SystemClock.uptimeMillis()
                        if (tube.on) {
                            val moves = ArrayList<Triple<PointerId, Offset, Offset>>()
                            for (c in ev.changes) {
                                if (c.pressed && c.previousPressed) moves += Triple(c.id, c.previousPosition, c.position)
                                c.consume()
                            }
                            val s = sheet
                            if (s != null) turn(s, moves, now)
                            continue
                        }
                        for (c in ev.changes) {
                            when {
                                c.pressed && !c.previousPressed -> take(c.id, c.position, now)
                                c.pressed -> {
                                    val s = sheet
                                    if (s != null) roll(s, c.id, c.previousPosition, c.position, now)
                                }
                                !c.pressed && c.previousPressed -> release(c.id, burst = true, now = now)
                            }
                            // Held on to, so the sheet stays up while a finger rolls.
                            c.consume()
                        }
                    }
                }
            },
    ) {
        Canvas(Modifier.matchParentSize()) {
            frame // redraw on every step
            val a = art
            val h = this.size.height
            val o = old
            val p = slide.value
            val s = sheet
            val f = refill
            if (s != null && tube.roll > 0 && o == null) {
                drawTube(s, a, dark, density, tube)
            } else if (s != null && f != null && f.sheet === s && o == null) {
                drawBacking(a, dark)
                drawRefill(f, a, density, android.os.SystemClock.uptimeMillis())
            } else {
                drawBacking(a, dark)
                if (o != null) translate(top = -h * p) { drawSheet(o, a, density) }
                s?.let { translate(top = if (o != null) h * (1 - p) else 0f) { drawSheet(it, a, density) } }
            }
        }
    }
}

private val ROLL_EASE = CubicBezierEasing(0.77f, 0f, 0.175f, 1f)
private val OUT_EASE = CubicBezierEasing(0.23f, 1f, 0.32f, 1f)

/** A refill as far as it's got: each new bubble comes in flat (the most
 *  pressed picture) and a little small, swells a hair past full and
 *  settles, its picture rounding out on the way, while the popped one
 *  under it fades. Reduced motion: the two sheets crossfade. */
private fun DrawScope.drawRefill(f: Refill, art: BubbleArt?, density: Float, now: Long) {
    art ?: return
    val s = f.sheet; val flat = f.flat
    val box = BubbleArt.BOX * density
    val c = drawContext.canvas.nativeCanvas
    val dst = RectF()
    val paint = Paint(art.paint)
    fun put(bmp: Bitmap?, x: Float, y: Float, k: Float, alpha: Float) {
        if (bmp == null || alpha <= 0f) return
        val half = box / 2 * k
        dst.set(x * density - half, y * density - half, x * density + half, y * density + half)
        paint.alpha = (alpha.coerceIn(0f, 1f) * 255).roundToInt()
        c.drawBitmap(bmp, null, dst, paint)
    }
    fun look(i: Int, q: Float) =
        if (s.popped[i]) art.popped(s.seeds[i]) else art.intact(s.seeds[i], (q * (BubbleFilmState.LEVELS - 1)).roundToInt())
    if (f.reduce) {
        val k = OUT_EASE.transform(((now - f.start) / 200f).coerceIn(0f, 1f))
        for (i in 0 until flat.n) put(art.popped(flat.seeds[i]), flat.cx[i], flat.cy[i], 1f, 1 - k)
        for (i in 0 until s.n) put(look(i, s.squeeze[i]), s.cx[i], s.cy[i], 1f, k)
        return
    }
    for (i in 0 until s.n) {
        val t = (now - f.start - (if (i < f.delays.size) f.delays[i] else 0L)).toFloat()
        if (i < flat.n) put(art.popped(flat.seeds[i]), flat.cx[i], flat.cy[i], 1f, 1 - OUT_EASE.transform((t / 200f).coerceIn(0f, 1f)))
        if (t <= 0f) continue
        if (t >= BubbleFilmState.INFLATE_MS) { put(look(i, s.squeeze[i]), s.cx[i], s.cy[i], 1f, 1f); continue }
        val u = t / BubbleFilmState.INFLATE_MS
        val peak = BubbleFilmState.INFLATE_PEAK
        val k = if (u < peak) {
            BubbleFilmState.INFLATE_FROM + (BubbleFilmState.INFLATE_OVER - BubbleFilmState.INFLATE_FROM) * OUT_EASE.transform(u / peak)
        } else {
            BubbleFilmState.INFLATE_OVER + (1f - BubbleFilmState.INFLATE_OVER) * ROLL_EASE.transform((u - peak) / (1 - peak))
        }
        // Flat to round over the first 60%.
        val rest = s.rest(i)
        val q = rest + (1 - rest) * (1 - min(1f, u / 0.6f))
        put(look(i, q), s.cx[i], s.cy[i], k, OUT_EASE.transform(min(1f, t / 140f)))
    }
}

private fun tubeRadius(s: Sheet): Float =
    max(s.rows, 3) * (2 * BubbleFilmState.RADIUS + BubbleFilmState.GAP) * 0.866f / (2 * PI.toFloat())

/** The film as far as it's rolled: each row bends round a circle as the
 *  curl tightens, so flat is flat and fully rolled is a tube as long as
 *  the sheet is wide. The backing is as tall as the curl reaches, pinched
 *  to a waist where it's wrung. */
private fun DrawScope.drawTube(s: Sheet, art: BubbleArt?, dark: Boolean, density: Float, t: Tube) {
    val c = drawContext.canvas.nativeCanvas
    val w = size.width / density; val hh = size.height / density
    val cy = hh / 2
    val r = tubeRadius(s); val k = t.roll / r
    val turn = t.spin * t.roll * t.roll
    val pinch = 0.16f * abs(t.twist) / BubbleFilmState.MAX_TWIST * t.roll
    fun waist(u: Float) = 1 - pinch * sin(PI.toFloat() * u.coerceIn(0f, 1f))
    val reach = min(PI.toFloat() / 2, s.rows * (2 * BubbleFilmState.RADIUS + BubbleFilmState.GAP) * 0.866f / 2 * k)
    val curled = sin(reach) / k + BubbleFilmState.RADIUS * 0.6f
    val half = curled + (hh / 2 - curled) * (1 - t.roll) * (1 - t.roll)
    val corner = min(14f, half) * t.roll
    val path = android.graphics.Path()
    val steps = 24
    fun edge(i: Int): Pair<Float, Float> {
        val x = w * i / steps
        return x to half * waist((x - s.left) / s.span)
    }
    path.moveTo(corner * density, (cy - edge(0).second) * density)
    for (i in 1..steps) { val (x, e) = edge(i); path.lineTo(min(x, w - corner) * density, (cy - e) * density) }
    val (_, eR) = edge(steps); val (_, eL) = edge(0)
    path.quadTo(w * density, (cy - eR) * density, w * density, (cy - eR + corner) * density)
    path.lineTo(w * density, (cy + eR - corner) * density)
    path.quadTo(w * density, (cy + eR) * density, (w - corner) * density, (cy + eR) * density)
    for (i in steps - 1 downTo 0) { val (x, e) = edge(i); path.lineTo(max(x, corner) * density, (cy + e) * density) }
    path.quadTo(0f, (cy + eL) * density, 0f, (cy + eL - corner) * density)
    path.lineTo(0f, (cy - eL + corner) * density)
    path.quadTo(0f, (cy - eL) * density, corner * density, (cy - eL) * density)
    path.close()
    c.drawPath(path, art?.backing ?: BubbleArt.backingPaint(dark, density))
    art ?: return
    val box = BubbleArt.BOX * density
    val dst = RectF()
    val paint = Paint(art.paint)
    for (i in 0 until s.n) {
        val u = (s.cx[i] - s.left) / s.span
        val phi = (s.cy[i] - cy) * k + (turn + t.twist * (u - 0.5f)) * t.roll
        val facing = cos(phi)
        if (facing < 0.04f) continue
        val bmp = (if (s.popped[i]) art.popped(s.seeds[i]) else art.intact(s.seeds[i], (s.squeeze[i] * (BubbleFilmState.LEVELS - 1)).roundToInt())) ?: continue
        val x = s.cx[i] * density
        val y = (cy + sin(phi) / k * waist(u)) * density
        val sy = max(0.04f, facing) * (0.9f + 0.1f * waist(u))
        dst.set(x - box / 2, y - box / 2 * sy, x + box / 2, y + box / 2 * sy)
        paint.alpha = (min(1f, facing / 0.3f) * 255).roundToInt()
        c.drawBitmap(bmp, null, dst, paint)
    }
}

private fun DrawScope.drawBacking(art: BubbleArt?, dark: Boolean) {
    val c = drawContext.canvas.nativeCanvas
    val paint = art?.backing ?: BubbleArt.backingPaint(dark, drawContext.density.density)
    c.drawRect(0f, 0f, size.width, size.height, paint)
}

private fun DrawScope.drawSheet(s: Sheet, art: BubbleArt?, density: Float) {
    art ?: return
    val box = BubbleArt.BOX * density
    val c = drawContext.canvas.nativeCanvas
    val dst = RectF()
    for (i in 0 until s.n) {
        val bmp = if (s.popped[i]) art.popped(s.seeds[i]) else art.intact(s.seeds[i], (s.squeeze[i] * (BubbleFilmState.LEVELS - 1)).roundToInt())
        bmp ?: continue
        val x = s.cx[i] * density; val y = s.cy[i] * density
        dst.set(x - box / 2, y - box / 2, x + box / 2, y + box / 2)
        c.drawBitmap(bmp, null, dst, art.paint)
    }
}

/**
 * Bubble pictures: photographs of real bubble wrap, intact and popped,
 * keyed out so the film's own backing shows through them in either look.
 * A squeezed bubble is drawn from an intact one, a little wider and
 * fainter, with a dent under the finger. Drawn once per look, off the main
 * thread, and kept.
 */
internal class BubbleArt private constructor(dark: Boolean, val density: Float) {
    /** Per photo, per squeeze level. */
    val intact: List<List<Bitmap>>
    val poppedArt: List<Bitmap>
    val backing: Paint = backingPaint(dark, density)
    val paint = Paint(Paint.FILTER_BITMAP_FLAG or Paint.ANTI_ALIAS_FLAG)

    init {
        val side = ceil(BOX * density).toInt()
        intact = sheet("intact").map { photo -> (0 until BubbleFilmState.LEVELS).map { draw(photo, side, it.toFloat() / (BubbleFilmState.LEVELS - 1)) } }
        poppedArt = sheet("popped").map { draw(it, side, 0f) }
    }

    fun popped(seed: Long): Bitmap? = if (poppedArt.isEmpty()) null else poppedArt[java.lang.Long.remainderUnsigned(seed, poppedArt.size.toLong()).toInt()]

    fun intact(seed: Long, level: Int): Bitmap? {
        if (intact.isEmpty()) return null
        val film = intact[java.lang.Long.remainderUnsigned(seed ushr 9, intact.size.toLong()).toInt()]
        return film[level.coerceIn(0, film.size - 1)]
    }

    companion object {
        /** Sprite cells are 192px with the bubble 75px in radius. */
        const val BOX = BubbleFilmState.RADIUS * 192 / 75
        private val cache = HashMap<String, BubbleArt>()

        @Synchronized
        fun cached(dark: Boolean, density: Float): BubbleArt? = cache["$dark-$density"]

        /** Slow: call off the main thread. */
        fun make(dark: Boolean, density: Float): BubbleArt {
            cached(dark, density)?.let { return it }
            val a = BubbleArt(dark, density)
            synchronized(this) { cache["$dark-$density"] = a }
            return a
        }

        /** The backing seen through the flat film: a printed sheet with a
         *  fine grid of lighter dots. */
        fun backingPaint(dark: Boolean, density: Float): Paint {
            val f = if (dark) floatArrayOf(0.180f, 0.236f, 0.310f) else floatArrayOf(0.409f, 0.551f, 0.676f)
            val g = if (dark) floatArrayOf(0.211f, 0.267f, 0.341f) else floatArrayOf(0.471f, 0.613f, 0.738f)
            val pitch = (10 * density).roundToInt().coerceAtLeast(1)
            val dot = 2.3f * density
            val tile = Bitmap.createBitmap(pitch, pitch, Bitmap.Config.ARGB_8888)
            ACanvas(tile).apply {
                drawColor(android.graphics.Color.rgb(f[0], f[1], f[2]))
                drawCircle(pitch / 2f, pitch / 2f, dot, Paint(Paint.ANTI_ALIAS_FLAG).apply { color = android.graphics.Color.rgb(g[0], g[1], g[2]) })
            }
            return Paint().apply { shader = BitmapShader(tile, Shader.TileMode.REPEAT, Shader.TileMode.REPEAT) }
        }

        /** The cells of a sprite sheet in `assets/AgentGames/`: four across. */
        fun sheet(name: String): List<Bitmap> {
            val image = AgentGameAssets.bitmap(name) ?: return emptyList()
            val cell = image.width / 4
            if (cell <= 0) return emptyList()
            return (0 until 4 * (image.height / cell)).map { k -> Bitmap.createBitmap(image, (k % 4) * cell, (k / 4) * cell, cell, cell) }
        }

        /** A photo at the sprite's size; pressed (0...1) it sinks: a little
         *  wider and fainter, with a soft dent where the finger is. */
        private fun draw(photo: Bitmap, side: Int, p: Float): Bitmap {
            val out = Bitmap.createBitmap(side, side, Bitmap.Config.ARGB_8888)
            val c = ACanvas(out)
            val s = side.toFloat(); val k = 1 + 0.05f * p
            val paint = Paint(Paint.FILTER_BITMAP_FLAG or Paint.ANTI_ALIAS_FLAG).apply { alpha = ((1 - 0.22f * p) * 255).roundToInt() }
            c.drawBitmap(photo, Rect(0, 0, photo.width, photo.height), RectF(s * (1 - k) / 2, s * (1 - k) / 2, s * (1 + k) / 2, s * (1 + k) / 2), paint)
            if (p > 0) {
                val r = s * 75 / 192
                val dent = Paint(Paint.ANTI_ALIAS_FLAG).apply {
                    shader = RadialGradient(s / 2, s / 2, r * 0.75f, android.graphics.Color.argb(0.28f * p, 0f, 0f, 0f), android.graphics.Color.argb(0f, 0f, 0f, 0f), Shader.TileMode.CLAMP)
                    xfermode = PorterDuffXfermode(PorterDuff.Mode.SRC_ATOP)
                }
                c.drawRect(0f, 0f, s, s, dent)
            }
            return out
        }
    }
}
