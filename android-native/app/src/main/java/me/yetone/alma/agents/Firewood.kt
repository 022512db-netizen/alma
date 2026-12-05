// Firewood (iOS: Agents/Firewood.swift): rounds to split on the chopping
// block while an agent works. The block is seen from in front and above.
// Dragging sideways turns the wood on the block; a tap sends the axe down
// where it lands, and the blade parts whatever piece it falls on along its
// own edge — a line straight across the screen — so turning the wood picks
// the way it splits. A whole round of tough wood wants a second blow on the
// same line; a blow that would only shave a sliver off glances away. Pieces
// down to firewood size tumble off the block, and once it is bare the next
// round is set up. Every piece is drawn from photographs of its wood (end
// grain, bark, a split face, `assets/AgentGames/fw-*`) fitted to its shape,
// so any cut looks like cut wood.

package me.yetone.alma.agents

import android.graphics.Bitmap
import android.graphics.BitmapShader
import android.graphics.BlurMaskFilter
import android.graphics.LightingColorFilter
import android.graphics.Matrix
import android.graphics.Paint
import android.graphics.Path
import android.graphics.PointF
import android.graphics.RadialGradient
import android.graphics.Rect
import android.graphics.RectF
import android.graphics.Shader
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.CircleShape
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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.LocalReduceMotion
import me.yetone.alma.design.T
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.L10n
import org.json.JSONArray
import org.json.JSONObject
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.asin
import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.exp
import kotlin.math.floor
import kotlin.math.hypot
import kotlin.math.max
import kotlin.math.min
import kotlin.math.sin
import kotlin.math.sqrt
import kotlin.random.Random

/** The photographs, decoded once, on first use (the tip warms them off the
 *  main thread while the game is only offered). */
internal object FirewoodArt {
    val woods = listOf("oak", "birch", "pine", "ash")

    val ground by lazy { AgentGameAssets.bitmap("fw-ground") }
    val block by lazy { AgentGameAssets.bitmap("fw-block") }
    val axe by lazy { AgentGameAssets.bitmap("axe") }
    /** A round's sawn end, seen square on, bark ring and all. */
    val ends by lazy { woods.map { AgentGameAssets.bitmap("fw-end-$it") } }
    /** Its bark, laid flat; the strip repeats, mirrored, so it wraps. */
    val barks by lazy { woods.map { AgentGameAssets.bitmap("fw-bark-$it") } }
    /** A face split along the grain, fibres running up and down. */
    val split by lazy { AgentGameAssets.bitmap("fw-split") }

    /** Touches them all, so the first swing doesn't wait on the disk. */
    fun warm() { ground; block; axe; ends; barks; split }
}

/** A piece of a round in the round's own frame: radius 1, x to the right
 *  and y toward the viewer before the wood is turned. Always convex. */
internal class WoodPiece(
    /** Corners in order; edge i runs from corner i to the next. */
    val xs: DoubleArray, val ys: DoubleArray,
    /** Whether edge i is the round's bark, or else a split face. */
    val bark: BooleanArray,
    /** How far it has been knocked from where it grew. */
    var ox: Double = 0.0, var oy: Double = 0.0,
) {
    val n get() = xs.size

    val area: Double get() {
        var s = 0.0
        for (i in 0 until n) { val j = (i + 1) % n; s += xs[i] * ys[j] - xs[j] * ys[i] }
        return abs(s) / 2
    }

    /** Its middle, offset included. */
    val mx get() = xs.average() + ox
    val my get() = ys.average() + oy

    /** Whether (x, y), offset included, is on it. */
    fun contains(x: Double, y: Double): Boolean {
        val qx = x - ox; val qy = y - oy
        var sign = 0.0
        for (i in 0 until n) {
            val j = (i + 1) % n
            val cr = (xs[j] - xs[i]) * (qy - ys[i]) - (ys[j] - ys[i]) * (qx - xs[i])
            if (cr == 0.0) continue
            if (sign == 0.0) sign = cr else if ((cr > 0) != (sign > 0)) return false
        }
        return true
    }

    /** The two pieces either side of the line n·p = c (offset not
     *  included), the new edges split faces; null when the line misses. */
    fun cut(nx: Double, ny: Double, c: Double): Pair<WoodPiece, WoodPiece>? {
        val ax = ArrayList<Double>(); val ay = ArrayList<Double>(); val ab = ArrayList<Boolean>()
        val bx = ArrayList<Double>(); val by = ArrayList<Double>(); val bb = ArrayList<Boolean>()
        val d = DoubleArray(n) { val v = nx * xs[it] + ny * ys[it] - c; if (abs(v) < 1e-7) 1e-7 else v }
        for (i in 0 until n) {
            val j = (i + 1) % n
            val f = bark[i]
            if (d[i] < 0) { ax += xs[i]; ay += ys[i]; ab += f } else { bx += xs[i]; by += ys[i]; bb += f }
            if ((d[i] < 0) != (d[j] < 0)) {
                val t = d[i] / (d[i] - d[j])
                val x = xs[i] + (xs[j] - xs[i]) * t; val y = ys[i] + (ys[j] - ys[i]) * t
                if (d[i] < 0) {
                    ax += x; ay += y; ab += false; bx += x; by += y; bb += f
                } else {
                    bx += x; by += y; bb += false; ax += x; ay += y; ab += f
                }
            }
        }
        if (ax.size < 3 || bx.size < 3) return null
        return WoodPiece(ax.toDoubleArray(), ay.toDoubleArray(), ab.toBooleanArray(), ox, oy) to
            WoodPiece(bx.toDoubleArray(), by.toDoubleArray(), bb.toBooleanArray(), ox, oy)
    }

    fun json(): JSONObject = JSONObject()
        .put("x", JSONArray(xs.toList())).put("y", JSONArray(ys.toList()))
        .put("bark", JSONArray(bark.toList())).put("ox", ox).put("oy", oy)

    companion object {
        fun round(sides: Int = 96) = WoodPiece(
            DoubleArray(sides) { cos(it * 2 * PI / sides) },
            DoubleArray(sides) { sin(it * 2 * PI / sides) },
            BooleanArray(sides) { true },
        )

        val wholeArea = round().area

        fun from(o: JSONObject): WoodPiece? = runCatching {
            val x = o.getJSONArray("x"); val y = o.getJSONArray("y"); val b = o.getJSONArray("bark")
            if (x.length() < 3 || x.length() != y.length() || x.length() != b.length()) return null
            WoodPiece(
                DoubleArray(x.length()) { x.getDouble(it) }, DoubleArray(y.length()) { y.getDouble(it) },
                BooleanArray(b.length()) { b.getBoolean(it) }, o.optDouble("ox", 0.0), o.optDouble("oy", 0.0),
            )
        }.getOrNull()
    }
}

private object Wood {
    const val SAVED_KEY = "agentGames.firewood.pile"
    /** The count from before the wood could be turned. */
    const val OLD_KEY = "agentGames.firewood.state"
    /** Blows a whole round takes along one line: oak, birch, pine, ash. */
    val toughness = intArrayOf(2, 1, 1, 2)
    /** What the fresh split face of each looks like over the photo. */
    val tints = intArrayOf(
        android.graphics.Color.rgb(224, 179, 128),
        android.graphics.Color.rgb(255, 247, 230),
        android.graphics.Color.rgb(255, 219, 158),
        android.graphics.Color.rgb(247, 235, 209),
    )
    /** A round's height, in its radii. */
    const val TALL = 0.85
    /** Pieces this small (of a whole round) are firewood and go. */
    const val DONE = 0.27
    /** A blow that would cut off less than this glances. */
    const val SLIVER = 0.03
    /** How far a split pushes the halves apart, in radii. */
    const val GAP = 0.075
    /** The block's photo: its height for its width, where the middle of its
     *  top is and the top's half-height, as fractions of the width. */
    const val BLOCK_ASPECT = 773f / 900f
    const val BLOCK_MID = 0.360f
    const val BLOCK_RY = 0.360f
    /** How far the camera looks down: the top of a round is a circle
     *  squashed to this. */
    const val TILT = 0.723

    /** The axe's photo: where its edge and its grip are, as fractions. */
    const val BLADE_X = 0.118f; const val BLADE_Y = 0.979f
    const val GRIP_X = 0.969f; const val GRIP_Y = 0.392f
    /** Raised and ready; drawn back (radians, clockwise). */
    const val REST = 0.62f
    const val WIND_UP = 1.02f

    val easeOut = CubicBezierEasing(0.23f, 1f, 0.32f, 1f)
    val fall = CubicBezierEasing(0.55f, 0f, 0.9f, 0.6f)
    val inOut = CubicBezierEasing(0.77f, 0f, 0.175f, 1f)
}

/** The wood on the block as it was left, and the count. */
private class Pile(
    var wood: Int,
    var turn: Double,
    val pieces: MutableList<WoodPiece>,
    /** A blow that didn't get through yet: its line, and how many it had. */
    var crack: DoubleArray?,
    var split: Int,
    var taught: Boolean,
) {
    fun json() = JSONObject().put("wood", wood).put("turn", turn).put("split", split).put("taught", taught)
        .put("pieces", JSONArray(pieces.map { it.json() }))
        .put("crack", crack?.let { JSONArray(it.toList()) } ?: JSONObject.NULL)

    companion object {
        fun load(): Pile {
            Defaults.string(Wood.SAVED_KEY)?.let { text ->
                runCatching {
                    val o = JSONObject(text)
                    val arr = o.getJSONArray("pieces")
                    val pieces = (0 until arr.length()).mapNotNull { WoodPiece.from(arr.getJSONObject(it)) }.toMutableList()
                    val crack = o.optJSONArray("crack")?.let { a -> DoubleArray(a.length()) { a.getDouble(it) } }?.takeIf { it.size == 4 }
                    return Pile(
                        o.optInt("wood", 0).coerceIn(0, FirewoodArt.woods.size - 1), o.optDouble("turn", 0.0),
                        if (pieces.isEmpty()) mutableListOf(WoodPiece.round()) else pieces,
                        if (pieces.isEmpty()) null else crack, max(o.optInt("split", 0), 0), o.optBoolean("taught", false),
                    )
                }
            }
            // Rounds split before the wood could be turned still count.
            val old = Defaults.json(Wood.OLD_KEY)?.get("split")?.int ?: 0
            return Pile(
                Random.nextInt(FirewoodArt.woods.size), Random.nextDouble(0.0, 2 * PI),
                mutableListOf(WoodPiece.round()), null, max(old, 0), false,
            )
        }
    }
}

/** Where things stand in the yard, for a size. */
private class Scene(val w: Float, val h: Float) {
    val block: RectF
    val blockShadow: RectF
    val blockMidX: Float
    val blockMidY: Float
    val blockRX: Float
    val blockRY: Float
    /** The middle of a round's top, its radius, the height of its side. */
    val cx: Float
    val topY: Float
    val radius: Float
    val wall: Float
    val aw: Float
    val ah: Float

    init {
        // The block stands on the ground near the bottom.
        val bw = min(w * 0.94f, h * 0.58f / Wood.BLOCK_ASPECT); val bh = bw * Wood.BLOCK_ASPECT
        block = RectF((w - bw) / 2, h - bh - h * 0.03f, (w + bw) / 2, h - h * 0.03f)
        blockShadow = RectF(block.left - bw * 0.05f, block.bottom - bh * 0.24f, block.left - bw * 0.05f + bw * 1.1f, block.bottom - bh * 0.24f + bh * 0.36f)
        blockMidX = w / 2; blockMidY = block.top + bw * Wood.BLOCK_MID
        blockRX = bw / 2; blockRY = bw * Wood.BLOCK_RY
        // The round stands in the middle of the block's top.
        radius = bw / 2 * 0.62f
        wall = (Wood.TALL * radius * sqrt(1 - Wood.TILT * Wood.TILT)).toFloat()
        cx = w / 2
        topY = blockMidY - wall
        aw = w * 0.74f; ah = aw * 328 / 976
    }

    /** Where the axe's grip goes for its edge to be at (x, y). */
    fun gripX(x: Float) = x + (Wood.GRIP_X - Wood.BLADE_X) * aw
    fun gripY(y: Float) = y + (Wood.GRIP_Y - Wood.BLADE_Y) * ah
}

/** A piece of firewood or a splinter in the air, or lying where it fell. */
private class Flyer(
    val image: Bitmap?, val color: Int,
    val pw: Float, val ph: Float,
    var x: Float, var y: Float,
    var vx: Float, var vy: Float,
    var spin: Float, var angle: Float,
    val floor: Float, val loud: Boolean,
) {
    var landed = -1.0
    var alpha = 1f
}

/** Draws pieces of wood, fitted from the photographs. */
private class WoodPainter {
    private val tex = Paint(Paint.FILTER_BITMAP_FLAG or Paint.ANTI_ALIAS_FLAG)
    private val fill = Paint(Paint.ANTI_ALIAS_FLAG)
    private val line = Paint(Paint.ANTI_ALIAS_FLAG).apply { style = Paint.Style.STROKE; strokeJoin = Paint.Join.ROUND; strokeCap = Paint.Cap.ROUND }
    private val m = Matrix()
    private val path = Path()
    private val shaders = HashMap<Bitmap, BitmapShader>()

    private fun shader(b: Bitmap, repeat: Boolean): BitmapShader = shaders.getOrPut(b) {
        val mode = if (repeat) Shader.TileMode.REPEAT else Shader.TileMode.CLAMP
        BitmapShader(b, mode, mode)
    }

    /** The round's frame → the canvas, as (a, b, c, d, tx, ty): x' = a·x + c·y + tx. */
    fun place(s: Scene, turn: Double, ox: Double, oy: Double): DoubleArray {
        val c = cos(turn); val sn = sin(turn); val r = s.radius.toDouble(); val k = Wood.TILT
        return doubleArrayOf(r * c, r * k * sn, -r * sn, r * k * c, s.cx + r * (c * ox - sn * oy), s.topY + r * k * (sn * ox + c * oy))
    }

    private fun DoubleArray.x(x: Double, y: Double) = (this[0] * x + this[2] * y + this[4]).toFloat()
    private fun DoubleArray.y(x: Double, y: Double) = (this[1] * x + this[3] * y + this[5]).toFloat()

    private fun poly(xs: FloatArray, ys: FloatArray): Path {
        path.reset()
        path.moveTo(xs[0], ys[0])
        for (i in 1 until xs.size) path.lineTo(xs[i], ys[i])
        path.close()
        return path
    }

    /** Where each piece meets the block. */
    fun contact(c: android.graphics.Canvas, p: WoodPiece, t: DoubleArray, wall: Float, density: Float) {
        fill.color = android.graphics.Color.argb(140, 0, 0, 0)
        fill.maskFilter = BlurMaskFilter(7 * density, BlurMaskFilter.Blur.NORMAL)
        val xs = FloatArray(p.n) { t.x(p.xs[it], p.ys[it]) }
        val ys = FloatArray(p.n) { t.y(p.xs[it], p.ys[it]) + wall + 2 * density }
        c.drawPath(poly(xs, ys), fill)
        fill.maskFilter = null
    }

    /** One piece: the sides that face the viewer, bark or split face, lit by
     *  which way they face; then the top, the round's end grain. */
    fun draw(c: android.graphics.Canvas, s: Scene, turn: Double, wood: Int, p: WoodPiece, t: DoubleArray, crack: DoubleArray?, crackSeed: Long, density: Float) {
        val n = p.n
        val tx = FloatArray(n) { t.x(p.xs[it], p.ys[it]) }
        val ty = FloatArray(n) { t.y(p.xs[it], p.ys[it]) }
        val wall = s.wall
        val cr = cos(turn); val sr = sin(turn)
        val lx = -0.4; val ly = 0.92
        for (i in 0 until n) {
            val j = (i + 1) % n
            val dx = p.xs[j] - p.xs[i]; val dy = p.ys[j] - p.ys[i]
            val ex = dx * cr - dy * sr; val ey = dx * sr + dy * cr
            val len = hypot(ex, ey)
            if (len < 1e-6) continue
            val nx = ey / len; val ny = -ex / len
            if (ny <= 0.002) continue
            val ax = tx[i]; val ay = ty[i]; val bx = tx[j]; val by = ty[j]
            // Each strip reaches a hair into the next, so no seam shows.
            val al = max(hypot(bx - ax, by - ay), 0.001f)
            val px = (bx - ax) / al * 0.6f; val py = (by - ay) / al * 0.6f
            val img: Bitmap?
            val u0: Double; var u1: Double; val vh: Double
            if (p.bark[i]) {
                img = FirewoodArt.barks[wood]
                val w = (img?.width ?: 1024).toDouble()
                // The strip goes round twice, so a radius is this many pixels.
                val perR = w * 2 / (2 * PI)
                val ta = atan2(p.ys[i], p.xs[i])
                var dt = atan2(p.ys[j], p.xs[j]) - ta
                if (dt > PI) dt -= 2 * PI else if (dt < -PI) dt += 2 * PI
                u0 = (ta + PI) * perR
                u1 = u0 + dt * perR
                vh = Wood.TALL * perR
            } else {
                img = FirewoodArt.split
                val h = (img?.height ?: 512).toDouble()
                val perR = h / Wood.TALL
                val dl = max(hypot(dx, dy), 1e-6)
                // Along the face, from where the line crosses the middle.
                val along = (p.xs[i] * dx + p.ys[i] * dy) / dl
                u0 = (along + 2) * perR
                u1 = u0 + dl * perR
                vh = h
            }
            if (abs(u1 - u0) < 0.01) u1 = u0 + 0.01
            val quad = poly(floatArrayOf(ax - px, bx + px, bx + px, ax - px), floatArrayOf(ay - py, by + py, by + py + wall, ay - py + wall))
            if (img != null) {
                val du = (u1 - u0).toFloat()
                val a = (bx - ax) / du; val b = (by - ay) / du; val d = (wall / vh).toFloat()
                m.setValues(floatArrayOf(a, 0f, ax - u0.toFloat() * a, b, d, ay - u0.toFloat() * b, 0f, 0f, 1f))
                val sh = shader(img, true)
                sh.setLocalMatrix(m)
                tex.shader = sh
                tex.colorFilter = if (p.bark[i]) null else LightingColorFilter(Wood.tints[wood], 0)
                c.drawPath(quad, tex)
                tex.shader = null
                tex.colorFilter = null
            }
            val lit = max(0.0, nx * lx + ny * ly)
            fill.color = android.graphics.Color.argb((((if (p.bark[i]) 0.6 else 0.72) - 0.46 * lit) * 255).toInt().coerceIn(0, 255), 0, 0, 0)
            c.drawPath(poly(floatArrayOf(ax, bx, bx, ax), floatArrayOf(ay, by, by + wall, ay + wall)), fill)
        }

        val face = poly(tx, ty)
        FirewoodArt.ends[wood]?.let { end ->
            val e = end.width.toFloat()
            m.setValues(floatArrayOf(t[0].toFloat(), t[2].toFloat(), t[4].toFloat(), t[1].toFloat(), t[3].toFloat(), t[5].toFloat(), 0f, 0f, 1f))
            m.preConcat(Matrix().apply { setValues(floatArrayOf(2 / e, 0f, -1f, 0f, 2 / e, -1f, 0f, 0f, 1f)) })
            val sh = shader(end, false)
            sh.setLocalMatrix(m)
            tex.shader = sh
            c.drawPath(face, tex)
            tex.shader = null
        }

        // Where the top meets a split face, a fine dark line.
        line.color = android.graphics.Color.argb(90, 46, 28, 15)
        line.strokeWidth = 0.7f * density
        for (i in 0 until n) if (!p.bark[i]) {
            val j = (i + 1) % n
            c.drawLine(tx[i], ty[i], tx[j], ty[j], line)
        }

        if (crack != null) {
            // The first blow's split across a tough round, as far as it got.
            val cnx = crack[0]; val cny = crack[1]; val cc = crack[2]; val hits = crack[3]
            val half = sqrt(max(0.0, 1 - cc * cc))
            val mx = cnx * cc; val my = cny * cc; val dx = -cny; val dy = cnx
            val reach = half * (0.55 + 0.35 * hits / max(Wood.toughness[wood], 1))
            val g = SeededRandom(crackSeed)
            val cp = Path()
            val steps = 22
            for (k in 0..steps) {
                val along = -reach + 2 * reach * k / steps
                val jig = (g.next() - 0.5) * 0.035
                val qx = mx + dx * along + cnx * jig; val qy = my + dy * along + cny * jig
                if (k == 0) cp.moveTo(t.x(qx, qy), t.y(qx, qy)) else cp.lineTo(t.x(qx, qy), t.y(qx, qy))
            }
            c.save()
            c.clipPath(poly(tx, ty))
            line.color = android.graphics.Color.argb(217, 31, 18, 10)
            line.strokeWidth = 1.8f * density
            c.drawPath(cp, line)
            c.restore()
        }
    }
}

@Composable
internal fun FirewoodYard(sound: PopSound, onCount: (Int) -> Unit, modifier: Modifier) {
    val density = LocalDensity.current.density
    val dark = LocalDark.current
    val still = LocalReduceMotion.current
    val scope = rememberCoroutineScope()
    val count by rememberUpdatedState(onCount)
    var size by remember { mutableStateOf(IntSize.Zero) }
    val pile = remember { Pile.load() }
    // Offsets the pieces are drawn at, easing to where they were knocked.
    val shown = remember { pile.pieces.map { doubleArrayOf(it.ox, it.oy) }.toMutableList() }
    var taught by remember { mutableStateOf(pile.taught) }
    var turned by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { count(pile.split) }
    val axe = remember { Animatable(Wood.REST) }
    val axeX = remember { Animatable(Float.NaN) }
    val axeY = remember { Animatable(Float.NaN) }
    val woodDy = remember { Animatable(0f) }
    val woodAlpha = remember { Animatable(1f) }
    val flyers = remember { ArrayList<Flyer>() }
    val painter = remember { WoodPainter() }
    var frame by remember { mutableIntStateOf(0) }
    var running by remember { mutableStateOf(false) }
    var swinging by remember { mutableStateOf(false) }
    var queued by remember { mutableStateOf<Pair<Float, Float>?>(null) }
    var settingUp by remember { mutableStateOf(false) }
    // Spin left in the wood after a flick, radians a second.
    var spin by remember { mutableStateOf(0.0) }
    var notch by remember { mutableIntStateOf(0) }

    fun scene(): Scene? = if (size.width > 0 && size.height > 0) Scene(size.width.toFloat(), size.height.toFloat()) else null

    fun save() = Defaults.set(Wood.SAVED_KEY, pile.json().toString())

    fun turnBy(a: Double) {
        pile.turn = Math.IEEEremainder(pile.turn + a, 2 * PI)
        val nn = floor(pile.turn / (PI / 6)).toInt()
        if (nn != notch) { notch = nn; Haptics.selection() }
        frame++
    }

    /** A direction in the round's frame, turned as the wood is; its y is how
     *  far toward the viewer. */
    fun frontness(i: Int): Double {
        val p = pile.pieces[i]
        val x = p.xs.average() + shown[i][0]; val y = p.ys.average() + shown[i][1]
        return x * sin(pile.turn) + y * cos(pile.turn)
    }

    fun teach() {
        if (taught || !turned || pile.split == 0) return
        taught = true
        pile.taught = true
    }

    fun run() {
        if (running) return
        running = true
        scope.launch {
            var last = withFrameNanos { it }
            while (true) {
                val nowN = withFrameNanos { it }
                val dt = min((nowN - last) / 1e9f, 1f / 30)
                last = nowN
                val now = nowN / 1e9
                var busy = false
                if (spin != 0.0) {
                    turnBy(spin * dt)
                    spin *= exp(-4.5 * dt)
                    if (abs(spin) < 0.08) { spin = 0.0; save() }
                    busy = true
                }
                // The halves of a split part a little.
                for (i in shown.indices) {
                    if (i >= pile.pieces.size) break
                    val p = pile.pieces[i]
                    val dx = p.ox - shown[i][0]; val dy = p.oy - shown[i][1]
                    if (abs(dx) + abs(dy) > 0.0005) {
                        val f = min(1.0, dt * 18.0)
                        shown[i][0] += dx * f; shown[i][1] += dy * f
                        busy = true
                    } else if (dx != 0.0 || dy != 0.0) {
                        shown[i][0] = p.ox; shown[i][1] = p.oy
                        busy = true
                    }
                }
                val w = size.width.toFloat(); val h = size.height.toFloat()
                val it = flyers.listIterator()
                while (it.hasNext()) {
                    val p = it.next()
                    if (still) {
                        p.alpha -= dt * 4
                    } else if (p.landed >= 0) {
                        if (now - p.landed > 1.1) p.alpha -= dt * 3
                    } else {
                        p.vy += 2100 * density * dt
                        p.x += p.vx * dt
                        p.y += p.vy * dt
                        p.angle += p.spin * dt
                        if (p.y >= p.floor) {
                            p.y = p.floor
                            if (p.vy > 260 * density) {
                                if (p.loud) sound.clatter()
                                // One low bounce, most of the spin lost to the ground.
                                p.vy *= -0.22f; p.vx *= 0.45f; p.spin *= 0.3f
                            } else {
                                p.vx = 0f; p.vy = 0f
                                p.landed = now
                            }
                        }
                    }
                    val r = max(p.pw, p.ph)
                    if (p.alpha <= 0 || p.y - r > h || p.x + r < 0 || p.x - r > w) it.remove()
                }
                if (flyers.isNotEmpty()) busy = true
                frame++
                if (!busy) break
            }
            running = false
        }
    }

    /** Splinters off the blow. */
    fun chips(s: Scene, x: Float, y: Float, n: Int, tint: Int = Wood.tints[pile.wood]) {
        if (still) return
        val r = android.graphics.Color.red(tint) / 255f; val g = android.graphics.Color.green(tint) / 255f; val b = android.graphics.Color.blue(tint) / 255f
        repeat(n) {
            val tone = Random.nextDouble(0.78, 0.95).toFloat()
            val dir = if (Random.nextBoolean()) 1 else -1
            flyers += Flyer(
                null, android.graphics.Color.rgb(r * tone, g * tone * 0.95f, b * tone * 0.9f),
                Random.nextDouble(2.0, 5.0).toFloat() * density, Random.nextDouble(5.0, 11.0).toFloat() * density,
                x + Random.nextDouble(-8.0, 8.0).toFloat() * density, y + density,
                dir * Random.nextDouble(60.0, 220.0).toFloat() * density, -Random.nextDouble(160.0, 420.0).toFloat() * density,
                Random.nextDouble(-14.0, 14.0).toFloat(), Random.nextDouble(0.0, 6.0).toFloat(),
                s.block.bottom + Random.nextDouble(-10.0, 22.0).toFloat() * density, false,
            )
        }
        run()
    }

    /** A piece of firewood off the block: drawn once as it is, then thrown
     *  clear to its own side. */
    fun tumble(s: Scene, p: WoodPiece) {
        val t = painter.place(s, pile.turn, p.ox, p.oy)
        var l = Float.MAX_VALUE; var tp = Float.MAX_VALUE; var rt = -Float.MAX_VALUE; var bt = -Float.MAX_VALUE
        for (i in 0 until p.n) {
            val x = (t[0] * p.xs[i] + t[2] * p.ys[i] + t[4]).toFloat(); val y = (t[1] * p.xs[i] + t[3] * p.ys[i] + t[5]).toFloat()
            l = min(l, x); rt = max(rt, x); tp = min(tp, y); bt = max(bt, y)
        }
        bt += s.wall
        val pad = 4 * density
        val bw = (rt - l + 2 * pad).toInt().coerceAtLeast(1); val bh = (bt - tp + 2 * pad).toInt().coerceAtLeast(1)
        val bmp = Bitmap.createBitmap(bw, bh, Bitmap.Config.ARGB_8888)
        val bc = android.graphics.Canvas(bmp)
        bc.translate(-(l - pad), -(tp - pad))
        painter.draw(bc, s, pile.turn, pile.wood, p, t, null, 0, density)
        val front = p.mx * sin(pile.turn) + p.my * cos(pile.turn)
        val across = p.mx * cos(pile.turn) - p.my * sin(pile.turn)
        val side = if (abs(across) < 0.05) (if (Random.nextBoolean()) 1f else -1f) else if (across > 0) 1f else -1f
        flyers += Flyer(
            bmp, 0, bw.toFloat(), bh.toFloat(), l - pad + bw / 2f, tp - pad + bh / 2f,
            if (still) 0f else side * Random.nextDouble(190.0, 280.0).toFloat() * density,
            if (still) 0f else (-Random.nextDouble(360.0, 460.0) + front * 60).toFloat() * density,
            if (still) 0f else side * Random.nextDouble(2.4, 4.2).toFloat(), 0f,
            s.block.bottom - s.block.height() * 0.05f + Random.nextDouble(-6.0, 14.0).toFloat() * density, true,
        )
    }

    lateinit var swing: (Float, Float) -> Unit

    /** Back up to rest after the blow. */
    suspend fun lift(after: Long, from: Float) {
        axe.snapTo(from)
        delay(after)
        axe.animateTo(Wood.REST, tween(300, easing = Wood.inOut))
        swinging = false
        if (!settingUp) queued?.let { queued = null; swing(it.first, it.second) }
    }

    /** The next round is put on the block: it drops on, rocks and settles. */
    suspend fun setUp(s: Scene) {
        var next = Random.nextInt(FirewoodArt.woods.size - 1)
        if (next >= pile.wood) next += 1
        pile.wood = next
        pile.pieces.clear(); pile.pieces += WoodPiece.round()
        shown.clear(); shown += doubleArrayOf(0.0, 0.0)
        pile.crack = null
        save()
        frame++
        if (still) {
            woodAlpha.snapTo(0f)
            woodAlpha.animateTo(1f, tween(200))
            settingUp = false
            return
        }
        woodDy.snapTo(-s.radius * 1.2f)
        woodAlpha.snapTo(0f)
        scope.launch { woodAlpha.animateTo(1f, tween(80, easing = LinearEasing)) }
        scope.launch { woodDy.animateTo(0f, spring(dampingRatio = 18f / (2 * sqrt(520f)), stiffness = 520f)) }
        delay(150)
        sound.knock()
        Haptics.impact(Haptics.Impact.Light)
        settingUp = false
        if (!swinging) queued?.let { queued = null; swing(it.first, it.second) }
    }

    /** What a tap at (x, y) sends the axe onto: the strike point, the piece
     *  and the line across the screen it falls along (in the turned frame). */
    fun aim(s: Scene, x: Float, y: Float): Triple<Float, Int, Double> {
        val k = Wood.TILT
        val order = pile.pieces.indices.sortedByDescending { frontness(it) }
        var dy = 0f
        while (dy <= s.wall + 0.5f) {
            val qy = y - dy
            val wx = (x - s.cx) / s.radius.toDouble(); val wy = (qy - s.topY) / (s.radius * k)
            val c = cos(-pile.turn); val sn = sin(-pile.turn)
            val ux = wx * c - wy * sn; val uy = wx * sn + wy * c
            // Frontmost first: its side hides what's behind.
            val hit = order.firstOrNull { pile.pieces[it].contains(ux, uy) }
            if (hit != null) return Triple(qy, hit, wy)
            dy += 3 * density
        }
        return Triple(y, -1, 0.0)
    }

    suspend fun blow(s: Scene, sx: Float, sy: Float, i: Int, line: Double) {
        if (i < 0 || i >= pile.pieces.size) {
            // Into the bare block.
            sound.knock()
            Haptics.impact(Haptics.Impact.Medium)
            chips(s, sx, sy, 4, android.graphics.Color.rgb(115, 102, 87))
            lift(180, 0f)
            return
        }
        val piece = pile.pieces[i]
        val nx = sin(pile.turn); val ny = cos(pile.turn)
        val c = line - (nx * piece.ox + ny * piece.oy)
        val whole = WoodPiece.wholeArea
        val parts = piece.cut(nx, ny, c)
        if (parts == null || min(parts.first.area, parts.second.area) < Wood.SLIVER * whole) {
            // Too near the edge to bite: the blade skims off.
            sound.glance()
            Haptics.impact(Haptics.Impact.Light)
            chips(s, sx, sy, 3)
            lift(120, 0f)
            return
        }
        // A whole round of tough wood holds through the first blow.
        val need = if (piece.area > 0.6 * whole && abs(c) < 0.6) Wood.toughness[pile.wood] else 1
        if (need > 1) {
            var hits = 1
            pile.crack?.let { cr ->
                val dot = nx * cr[0] + ny * cr[1]
                if (abs(dot) > cos(0.14) && abs(c * (if (dot < 0) -1 else 1) - cr[2]) < 0.1) hits = cr[3].toInt() + 1
            }
            if (hits < need) {
                pile.crack = doubleArrayOf(nx, ny, c, hits.toDouble())
                sound.chop()
                Haptics.impact(Haptics.Impact.Heavy)
                chips(s, sx, sy, 5)
                scope.launch {
                    woodDy.animateTo(2.5f * density, tween(70, easing = LinearEasing))
                    woodDy.animateTo(0f, tween(70, easing = LinearEasing))
                }
                save()
                frame++
                lift(160, 0f)
                return
            }
        }
        pile.crack = null
        sound.split()
        Haptics.impact(Haptics.Impact.Heavy)
        chips(s, sx, sy, 9)
        val (a, b) = parts
        a.ox -= nx * Wood.GAP; a.oy -= ny * Wood.GAP
        b.ox += nx * Wood.GAP; b.oy += ny * Wood.GAP
        val was = shown[i]
        pile.pieces.removeAt(i)
        shown.removeAt(i)
        pile.split += 1
        for (p in listOf(a, b)) {
            if (p.area <= Wood.DONE * whole) {
                tumble(s, p)
            } else {
                pile.pieces += p
                shown += was.copyOf()
            }
        }
        teach()
        save()
        count(pile.split)
        frame++
        run()
        // Nothing left to stop it: the blade carries on into the block.
        val empty = pile.pieces.isEmpty()
        settingUp = empty
        val reach = s.aw * (Wood.GRIP_X - Wood.BLADE_X)
        val through = -asin(min(0.9f, s.wall * 0.8f / max(reach, 1f)))
        if (empty) scope.launch { delay(if (still) 250 else 560); setUp(s) }
        if (still) axe.snapTo(through) else axe.animateTo(through, tween(70, easing = Wood.easeOut))
        lift(if (still) 240 else 170, through)
    }

    swing = swing@{ x, y ->
        val s = scene() ?: return@swing
        if (swinging || settingUp) { queued = x to y; return@swing }
        swinging = true
        spin = 0.0
        val (sy, i, line) = aim(s, x, y)
        var sx = x
        var strikeY = sy
        if (i < 0) {
            // Nothing there: the axe goes into the block.
            val rx = s.blockRX * 0.88f; val ry = s.blockRY * 0.88f
            var dx = (x - s.blockMidX) / rx; var dy = (y - s.blockMidY) / ry
            val m = hypot(dx, dy)
            if (m > 1) { dx /= m; dy /= m }
            sx = s.blockMidX + dx * rx; strikeY = s.blockMidY + dy * ry
        }
        scope.launch {
            if (axeX.value.isNaN()) { axeX.snapTo(s.gripX(s.cx + s.radius * 0.15f)); axeY.snapTo(s.gripY(s.topY)) }
            // Drawn back easing out while it moves over the spot, then falling
            // onto the wood ever faster.
            if (still) {
                axeX.snapTo(s.gripX(sx)); axeY.snapTo(s.gripY(strikeY))
                axe.animateTo(0f, tween(120))
            } else {
                launch { axeX.animateTo(s.gripX(sx), tween(113, easing = Wood.easeOut)) }
                launch { axeY.animateTo(s.gripY(strikeY), tween(113, easing = Wood.easeOut)) }
                axe.animateTo(Wood.WIND_UP, tween(113, easing = Wood.easeOut))
                sound.swish()
                axe.animateTo(0f, tween(157, easing = Wood.fall))
            }
            blow(s, sx, strikeY, i, line)
        }
    }

    // ALMA_DEV_FIREWOOD=swing: one blow a little after it opens, for a
    // still; =loop: blows and turns by turns, for a recording; =turn: the
    // wood turned a quarter, no blow.
    LaunchedEffect(Unit) {
        val dev = DevFlags.env("ALMA_DEV_FIREWOOD") ?: return@LaunchedEffect
        delay(1500)
        if (dev.contains("turn")) turnBy(PI / 2)
        if (!dev.contains("swing") && !dev.contains("loop")) return@LaunchedEffect
        val g = SeededRandom(5)
        do {
            val s = scene() ?: return@LaunchedEffect
            // Twice on one spot, as a tough round wants, then turn it.
            val x = s.cx + s.radius * ((g.next() - 0.5) * 0.7).toFloat()
            val y = s.topY + s.radius * (Wood.TILT * (g.next() - 0.5) * 0.5).toFloat()
            repeat(2) { swing(x, y); delay(750) }
            if (dev.contains("loop")) repeat(24) { turnBy(0.05); delay(16) }
        } while (dev.contains("loop"))
    }

    val paint = remember { Paint(Paint.FILTER_BITMAP_FLAG or Paint.ANTI_ALIAS_FLAG) }
    val shadowPaint = remember {
        Paint(Paint.ANTI_ALIAS_FLAG).apply {
            shader = RadialGradient(0f, 0f, 1f, android.graphics.Color.argb(0.55f, 0f, 0f, 0f), android.graphics.Color.argb(0f, 0f, 0f, 0f), Shader.TileMode.CLAMP)
        }
    }
    val fill = remember { Paint(Paint.ANTI_ALIAS_FLAG) }
    val velocity = remember { VelocityTracker() }

    Box(modifier) {
        Canvas(
            Modifier.fillMaxSize()
                .onSizeChanged { size = it }
                .semantics {
                    contentDescription = "Firewood"
                    onClick { scene()?.let { swing(it.cx, it.topY + it.radius * 0.07f) }; true }
                }
                .pointerInput(Unit) { detectTapGestures { swing(it.x, it.y) } }
                .pointerInput(Unit) {
                    detectHorizontalDragGestures(
                        onDragStart = { spin = 0.0; velocity.resetTracking() },
                        onDragEnd = {
                            val s = scene()
                            val v = velocity.calculateVelocity().x
                            if (s != null && !still) {
                                spin = (-v / s.radius).toDouble().coerceIn(-14.0, 14.0)
                                if (abs(spin) > 0.3) run() else spin = 0.0
                            }
                            turned = true
                            teach()
                            save()
                        },
                        onDragCancel = { save() },
                    ) { change, dx ->
                        change.consume()
                        velocity.addPosition(change.uptimeMillis, change.position)
                        // The front of the wood follows the finger.
                        scene()?.let { turnBy(-dx / it.radius.toDouble()) }
                    }
                },
        ) {
            frame
            val s = scene() ?: return@Canvas
            val c = drawContext.canvas.nativeCanvas
            // The yard, filling the frame.
            FirewoodArt.ground?.let { y ->
                val k = max(s.w / y.width, s.h / y.height)
                val dw = y.width * k; val dh = y.height * k
                c.drawBitmap(y, null, RectF((s.w - dw) / 2, (s.h - dh) / 2, (s.w + dw) / 2, (s.h + dh) / 2), paint)
            }
            c.drawColor(android.graphics.Color.argb(if (dark) 0.45f else 0.06f, 0f, 0f, 0f))
            val r = s.blockShadow
            c.save()
            c.translate(r.centerX(), r.centerY())
            c.scale(r.width() / 2, r.height() / 2)
            c.drawCircle(0f, 0f, 1f, shadowPaint)
            c.restore()
            FirewoodArt.block?.let { c.drawBitmap(it, null, s.block, paint) }

            val wa = woodAlpha.value
            if (wa > 0 && pile.pieces.isNotEmpty()) {
                if (wa < 1) c.saveLayerAlpha(0f, 0f, s.w, s.h, (wa * 255).toInt()) else c.save()
                c.translate(0f, woodDy.value)
                val order = pile.pieces.indices.sortedBy { frontness(it) }
                for (i in order) painter.contact(c, pile.pieces[i], painter.place(s, pile.turn, shown[i][0], shown[i][1]), s.wall, density)
                for (i in order) {
                    painter.draw(
                        c, s, pile.turn, pile.wood, pile.pieces[i], painter.place(s, pile.turn, shown[i][0], shown[i][1]),
                        if (pile.pieces.size == 1) pile.crack else null, (pile.split * 31 + (pile.crack?.get(3)?.toInt() ?: 0) + 7).toLong(), density,
                    )
                }
                c.restore()
            }
            // Firewood and splinters, under the axe.
            for (p in flyers) {
                c.save()
                c.translate(p.x, p.y)
                c.rotate(Math.toDegrees(p.angle.toDouble()).toFloat())
                val a = (p.alpha.coerceIn(0f, 1f) * 255).toInt()
                if (p.image != null) {
                    paint.alpha = a
                    c.drawBitmap(p.image, null, RectF(-p.pw / 2, -p.ph / 2, p.pw / 2, p.ph / 2), paint)
                    paint.alpha = 255
                } else {
                    fill.color = p.color
                    fill.alpha = a
                    c.drawRoundRect(RectF(-p.pw / 2, -p.ph / 2, p.pw / 2, p.ph / 2), density, density, fill)
                }
                c.restore()
            }
            // The axe, turning about its grip.
            FirewoodArt.axe?.let { img ->
                val gx = if (axeX.value.isNaN()) s.gripX(s.cx + s.radius * 0.15f) else axeX.value
                val gy = if (axeY.value.isNaN()) s.gripY(s.topY) else axeY.value
                c.save()
                c.translate(gx, gy)
                c.rotate(Math.toDegrees(axe.value.toDouble()).toFloat())
                c.drawBitmap(img, Rect(0, 0, img.width, img.height), RectF(-Wood.GRIP_X * s.aw, -Wood.GRIP_Y * s.ah, (1 - Wood.GRIP_X) * s.aw, (1 - Wood.GRIP_Y) * s.ah), paint)
                c.restore()
            }
        }
        if (!taught) {
            T(
                L10n.tr("Drag to turn the wood · Tap where to split"), IosFont.footnote, Color.White.copy(alpha = 0.92f),
                Modifier.align(Alignment.TopCenter).padding(top = 14.dp).clip(CircleShape)
                    .background(Color.Black.copy(alpha = 0.38f)).padding(horizontal = 12.dp, vertical = 6.dp),
            )
        }
    }
}
