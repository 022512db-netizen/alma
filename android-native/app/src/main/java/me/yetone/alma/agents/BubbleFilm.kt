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
import androidx.compose.runtime.Composable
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
    const val SAVED_KEY = "agentGames.bubbles.sheet"
    const val TOTAL_KEY = "bubbleWrap.total"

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
        }
    }

    val poppedCount get() = popped.count { it }
}

/**
 * The film: a bubble pressed in sinks for a moment, a little longer for
 * some than others, and bursts; let go too soon and it springs back. A
 * finger rolled across pops one after another, and the film holds on to
 * the drag so the sheet doesn't come down with it. When every bubble is
 * gone, a new sheet slides in.
 */
@Composable
internal fun BubbleFilm(fresh: Int, sound: PopSound, onCount: (Int, Int) -> Unit, onPop: () -> Unit, modifier: Modifier) {
    val density = LocalDensity.current.density
    val dark = LocalDark.current
    val reduce = LocalReduceMotion.current
    val scope = rememberCoroutineScope()
    val count by rememberUpdatedState(onCount)
    val popCb by rememberUpdatedState(onPop)
    var size by remember { mutableStateOf(IntSize.Zero) }
    var sheet by remember { mutableStateOf<Sheet?>(null) }
    var old by remember { mutableStateOf<Sheet?>(null) }
    val slide = remember { Animatable(1f) }
    var frame by remember { mutableIntStateOf(0) }
    var art by remember { mutableStateOf(BubbleArt.cached(dark, density)) }
    var running by remember { mutableStateOf(false) }
    var refilling by remember { mutableStateOf(false) }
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
        held.clear()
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

    fun pop(s: Sheet, i: Int) {
        if (s.popped[i]) return
        s.popped[i] = true
        s.pressedAt[i] = -1
        held.entries.removeAll { it.value == i }
        Haptics.impact(Haptics.Impact.Rigid)
        sound.pop()
        popCb()
        frame++
        report(); save(s)
        if (!refilling && s.popped.all { it }) {
            refilling = true
            scope.launch {
                delay(650)
                if (refilling && sheet === s) { newSheet(); Haptics.selection() }
            }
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
                var busy = false
                for (i in 0 until s.n) {
                    if (s.popped[i]) continue
                    val at = s.pressedAt[i]
                    if (at >= 0) {
                        val t = min(1f, (now - at).toFloat() / s.need[i])
                        s.squeeze[i] = 1 - (1 - t).pow(4)
                        busy = true
                        if (t >= 1) pop(s, i)
                    } else if (s.squeeze[i] > 0) {
                        s.squeeze[i] = max(0f, s.squeeze[i] - 0.2f)
                        busy = true
                    }
                }
                frame++
                if (!busy) break
            }
            running = false
        }
    }

    fun index(s: Sheet, p: Offset): Int? {
        val x = p.x / density; val y = p.y / density
        val r = BubbleFilmState.RADIUS + 3
        for (i in 0 until s.n) if (!s.popped[i] && hypot(s.cx[i] - x, s.cy[i] - y) <= r) return i
        return null
    }

    fun take(id: PointerId, p: Offset, now: Long) {
        val s = sheet ?: return
        val i = index(s, p) ?: return
        if (s.pressedAt[i] >= 0) return
        held[id] = i
        nearest[id] = hypot(s.cx[i] - p.x / density, s.cy[i] - p.y / density)
        s.pressedAt[i] = now
        s.need[i] = Random.nextLong(80, 261)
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
        if (burst && now - at >= BubbleFilmState.GRAZE) pop(s, i) else animate()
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
            if (s.popped[i] || held[id] == i) continue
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
            if (near <= BubbleFilmState.CORE) {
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
            sheet = make(resume = true)?.also { save(it) }
            held.clear()
            report()
        }
    }
    // New Sheet from the header.
    var seenFresh by remember { mutableIntStateOf(fresh) }
    LaunchedEffect(fresh) {
        if (fresh != seenFresh) { seenFresh = fresh; newSheet() }
    }
    // ALMA_DEV_BUBBLES=open,play: some popped and two held part way, for a still.
    LaunchedEffect(sheet != null, art != null) {
        val dev = DevFlags.env("ALMA_DEV_BUBBLES") ?: return@LaunchedEffect
        val s = sheet ?: return@LaunchedEffect
        if (art == null || !(dev.contains("play") || dev.contains("all"))) return@LaunchedEffect
        delay(1000)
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
            drawBacking(a, dark)
            val h = this.size.height
            val o = old
            val p = slide.value
            if (o != null) translate(top = -h * p) { drawSheet(o, a, density) }
            sheet?.let { s -> translate(top = if (o != null) h * (1 - p) else 0f) { drawSheet(s, a, density) } }
        }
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
