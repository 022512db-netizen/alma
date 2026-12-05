// Firewood (iOS: Agents/Firewood.swift): rounds to split on the chopping
// block while an agent works. The wood is real geometry, seen through a
// camera fitted to the block's photo: each piece a prism wrapped in its
// end grain, bark and split-face photographs (`assets/AgentGames/fw-*`), lit
// by the sun and shadowing the block, drawn as textured triangles on the
// GPU. Dragging sideways turns the wood; a tap sends the axe straight down
// through everything under the blade, front to back. The pieces stay
// standing a slot apart, so cuts lie side by side and, once the wood is
// turned, cross. Pieces too thin or small to stand topple off sideways and
// stay in the yard; once the block is bare the next round is set up.

package me.yetone.alma.agents

import android.graphics.Bitmap
import android.graphics.BitmapShader
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.Path
import android.graphics.RadialGradient
import android.graphics.RectF
import android.graphics.Shader
import android.os.Build
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.Easing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.CircleShape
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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalUriHandler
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
import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.exp
import kotlin.math.floor
import kotlin.math.hypot
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow
import kotlin.math.sin
import kotlin.math.sqrt
import kotlin.random.Random

/** The photographs, decoded once, on first use (the tip warms them off the
 *  main thread while the game is only offered). */
internal object FirewoodArt {
    val woods = listOf("oak", "birch", "pine", "ash")

    private fun mip(name: String) = AgentGameAssets.bitmap(name)?.apply { setHasMipMap(true) }

    val ground by lazy { AgentGameAssets.bitmap("fw-ground") }
    val block by lazy { AgentGameAssets.bitmap("fw-block") }
    /** A round's sawn end, seen square on, bark ring and all. */
    val ends by lazy { woods.map { mip("fw-end-$it") } }
    /** Its bark, laid flat; the strip repeats, mirrored, so it wraps. */
    val barks by lazy { woods.map { mip("fw-bark-$it") } }
    /** A face split along the grain, fibres running up and down. */
    val split by lazy { mip("fw-split") }

    /** Touches them all, so the first swing doesn't wait on the disk. */
    fun warm() { ground; block; ends; barks; split }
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

    /** The middle of its corners, offset not included. */
    val cx get() = xs.average()
    val cy get() = ys.average()

    /** Its narrowest width, across any of its edges. */
    val width: Double get() {
        var best = Double.MAX_VALUE
        for (i in 0 until n) {
            val j = (i + 1) % n
            val ex = xs[j] - xs[i]; val ey = ys[j] - ys[i]
            val l = hypot(ex, ey)
            if (l < 1e-6) continue
            var far = 0.0
            for (k in 0 until n) far = max(far, abs(ex * (ys[k] - ys[i]) - ey * (xs[k] - xs[i])) / l)
            best = min(best, far)
        }
        return best
    }

    /** Whether it's firewood: too small or thin to stand on its end. */
    val falls get() = area <= Wood.DONE * wholeArea || width < Wood.THIN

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
        fun round(sides: Int = 64) = WoodPiece(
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

internal object Wood {
    const val SAVED_KEY = "agentGames.firewood.pile"
    /** The count from before the wood could be turned. */
    const val OLD_KEY = "agentGames.firewood.state"
    /** What the fresh split face of each looks like over the photo. */
    val tints = intArrayOf(
        android.graphics.Color.rgb(242, 204, 158),
        android.graphics.Color.rgb(255, 247, 230),
        android.graphics.Color.rgb(255, 230, 179),
        android.graphics.Color.rgb(250, 240, 217),
    )
    /** A round's height, in its radii. */
    const val TALL = 1.8
    /** A piece this small (of a whole round), or this thin, can't stand
     *  and topples off: firewood. */
    const val DONE = 0.06
    const val THIN = 0.2
    /** A cut that would take off less than this doesn't bite. */
    const val SLIVER = 0.03
    /** How far a cut pushes each side away from the blade, in radii. */
    const val GAP = 0.045
    /** The most split wood left lying in the yard. */
    const val KEEP = 16

    /** The block's photo: its height for its width, and where the middle
     *  of its top is, as a fraction of the width. */
    const val BLOCK_ASPECT = 773f / 900f
    const val BLOCK_MID = 0.360f
    /** The block's top, in round radii, and how tall its side is. */
    const val BLOCK_RADIUS = 1 / 0.62
    const val BLOCK_HEIGHT = 0.62
    /** How far the camera looks down: a circle on the block's top is
     *  squashed to this, as in the photo. */
    const val TILT = 0.723
    const val DISTANCE = 16.0
    /** The axe: its haft, and how high the head is drawn back. */
    const val HAFT = 3.4
    const val RAISED = 0.55f
    const val GRAVITY = 26.0

    /** Sun from the left, high and a little in front; and the sky. */
    private val sunLen = sqrt(7.0 * 7 + 11.0 * 11 + 5.0 * 5)
    val LX = -7 / sunLen
    val LY = 11 / sunLen
    val LZ = 5 / sunLen

    val easeOut = CubicBezierEasing(0.23f, 1f, 0.32f, 1f)
    val fall = Easing { it * it }
}

/** The wood on the block as it was left, and the count. */
private class Pile(
    var wood: Int,
    var turn: Double,
    val pieces: MutableList<WoodPiece>,
    var split: Int,
    var taught: Boolean,
) {
    fun json() = JSONObject().put("wood", wood).put("turn", turn).put("split", split).put("taught", taught)
        .put("pieces", JSONArray(pieces.map { it.json() }))

    companion object {
        fun load(): Pile {
            Defaults.string(Wood.SAVED_KEY)?.let { text ->
                runCatching {
                    val o = JSONObject(text)
                    val arr = o.getJSONArray("pieces")
                    val pieces = (0 until arr.length()).mapNotNull { WoodPiece.from(arr.getJSONObject(it)) }.toMutableList()
                    val pile = Pile(
                        o.optInt("wood", 0).coerceIn(0, FirewoodArt.woods.size - 1), o.optDouble("turn", 0.0),
                        if (pieces.isEmpty()) mutableListOf(WoodPiece.round()) else pieces,
                        max(o.optInt("split", 0), 0), o.optBoolean("taught", false),
                    )
                    // ALMA_DEV_FIREWOOD=fresh: a whole round of pine, square
                    // on, the count kept — for a test that aims at the middle.
                    if (DevFlags.env("ALMA_DEV_FIREWOOD")?.contains("fresh") == true) {
                        pile.wood = 2; pile.turn = 0.0; pile.pieces.clear(); pile.pieces += WoodPiece.round()
                    }
                    return pile
                }
            }
            // Rounds split before the wood could be turned still count.
            val old = Defaults.json(Wood.OLD_KEY)?.get("split")?.int ?: 0
            return Pile(
                Random.nextInt(FirewoodArt.woods.size), Random.nextDouble(0.0, 2 * PI),
                mutableListOf(WoodPiece.round()), max(old, 0), false,
            )
        }
    }
}

/** The yard for a size: the block's photo, and a camera fitted to it so
 *  the block's middle lands on its top in the photo and a round radius is
 *  `radius` pixels across there (iOS's off-centre projection). */
private class Cam(val w: Float, val h: Float) {
    val block: RectF
    val blockShadow: RectF
    val mx: Double
    val my: Double
    val radius: Double
    private val k: Double
    /** The block's top on screen. */
    val top = Path()

    init {
        // The block stands on the ground near the bottom.
        val bw = min(w * 0.94f, h * 0.5f / Wood.BLOCK_ASPECT); val bh = bw * Wood.BLOCK_ASPECT
        block = RectF((w - bw) / 2, h - bh - h * 0.03f, (w + bw) / 2, h - h * 0.03f)
        blockShadow = RectF(block.left - bw * 0.05f, block.bottom - bh * 0.24f, block.left - bw * 0.05f + bw * 1.1f, block.bottom - bh * 0.24f + bh * 0.36f)
        mx = w / 2.0
        my = block.top + bw * Wood.BLOCK_MID.toDouble()
        radius = bw / 2.0 / Wood.BLOCK_RADIUS
        k = Wood.DISTANCE * radius
        for (i in 0 until 72) {
            val a = i * 2 * PI / 72
            val x = cos(a) * Wood.BLOCK_RADIUS; val z = sin(a) * Wood.BLOCK_RADIUS
            val d = depth(0.0, z)
            if (i == 0) top.moveTo(sx(x, d), sy(0.0, z, d)) else top.lineTo(sx(x, d), sy(0.0, z, d))
        }
        top.close()
    }

    fun depth(y: Double, z: Double) = Wood.DISTANCE - y * S - z * C
    fun sx(x: Double, d: Double) = (mx + k * x / d).toFloat()
    fun sy(y: Double, z: Double, d: Double) = (my - k * (y * C - z * S) / d).toFloat()

    /** Where the ray through (px, py) meets the level y, as world (x, z). */
    fun onLevel(px: Float, py: Float, level: Double): Pair<Double, Double>? {
        val a = (px - mx) / k; val b = (my - py) / k
        // Right, up and forward of the camera, a unit deep.
        val dx = a; val dy = b * C - S; val dz = -b * S - C
        if (abs(dy) < 1e-6) return null
        val t = (level - EYE_Y) / dy
        return dx * t to EYE_Z + dz * t
    }

    companion object {
        const val S = Wood.TILT
        val C = sqrt(1 - S * S)
        val EYE_Y = Wood.DISTANCE * S
        val EYE_Z = Wood.DISTANCE * C
    }
}

private enum class Skin { END, BARK, SPLIT, PLAIN }

/** Triangles sharing one picture: positions and normals in the mesh's own
 *  frame, texture coordinates in the picture's pixels, wound to face out. */
private class Part(
    val skin: Skin, val tint: Int, val shiny: Boolean,
    val pos: FloatArray, val nor: FloatArray, val uv: FloatArray, val tris: ShortArray,
) {
    val n = pos.size / 3
    val wx = FloatArray(n); val wy = FloatArray(n); val wz = FloatArray(n)
    val scr = FloatArray(n * 2)
    val col = IntArray(n)
    val out = ShortArray(tris.size)
    var outN = 0
}

private class Mesh(val parts: List<Part>)

private class PartBuilder(val skin: Skin, val tint: Int = android.graphics.Color.WHITE, val shiny: Boolean = false) {
    private val pos = ArrayList<Float>()
    private val nor = ArrayList<Float>()
    private val uv = ArrayList<Float>()
    private val tris = ArrayList<Short>()

    fun vert(x: Double, y: Double, z: Double, nx: Double, ny: Double, nz: Double, u: Double, v: Double): Int {
        pos += x.toFloat(); pos += y.toFloat(); pos += z.toFloat()
        nor += nx.toFloat(); nor += ny.toFloat(); nor += nz.toFloat()
        uv += u.toFloat(); uv += v.toFloat()
        return pos.size / 3 - 1
    }

    /** A triangle, wound so it faces along (ox, oy, oz). */
    fun tri(a: Int, b: Int, c: Int, ox: Double, oy: Double, oz: Double) {
        val ux = pos[b * 3] - pos[a * 3]; val uy = pos[b * 3 + 1] - pos[a * 3 + 1]; val uz = pos[b * 3 + 2] - pos[a * 3 + 2]
        val vx = pos[c * 3] - pos[a * 3]; val vy = pos[c * 3 + 1] - pos[a * 3 + 1]; val vz = pos[c * 3 + 2] - pos[a * 3 + 2]
        val cx = uy * vz - uz * vy; val cy = uz * vx - ux * vz; val cz = ux * vy - uy * vx
        val keep = cx * ox + cy * oy + cz * oz >= 0
        tris += a.toShort(); tris += (if (keep) b else c).toShort(); tris += (if (keep) c else b).toShort()
    }

    fun build(): Part? = if (tris.isEmpty()) null else
        Part(skin, tint, shiny, pos.toFloatArray(), nor.toFloatArray(), uv.toFloatArray(), tris.toShortArray())
}

/** Rows each side is cut into, so the pictures hold their perspective. */
private const val ROWS = 4

/** A piece as a prism the height of the round, its corners about its own
 *  middle (so it tumbles about it). */
private fun pieceMesh(p: WoodPiece, wood: Int): Mesh {
    val h = Wood.TALL; val mx = p.cx; val mz = p.cy; val n = p.n
    val endImg = FirewoodArt.ends[wood]; val barkImg = FirewoodArt.barks[wood]; val splitImg = FirewoodArt.split
    val ew = (endImg?.width ?: 1024).toDouble(); val eh = (endImg?.height ?: 1024).toDouble()
    val bw = (barkImg?.width ?: 1024).toDouble()
    val sh = (splitImg?.height ?: 512).toDouble()
    val ends = PartBuilder(Skin.END)
    val barks = PartBuilder(Skin.BARK)
    val splits = PartBuilder(Skin.SPLIT, Wood.tints[wood])
    // The sawn ends, top and bottom, fanned from the middle.
    for ((y, ny) in listOf(h / 2 to 1.0, -h / 2 to -1.0)) {
        val c = ends.vert(0.0, y, 0.0, 0.0, ny, 0.0, (mx + 1) / 2 * ew, (mz + 1) / 2 * eh)
        val idx = IntArray(n) { ends.vert(p.xs[it] - mx, y, p.ys[it] - mz, 0.0, ny, 0.0, (p.xs[it] + 1) / 2 * ew, (p.ys[it] + 1) / 2 * eh) }
        for (i in 0 until n) ends.tri(c, idx[i], idx[(i + 1) % n], 0.0, ny, 0.0)
    }
    // The sides: bark round the outside, split faces where it was cut.
    for (i in 0 until n) {
        val j = (i + 1) % n
        val ax = p.xs[i]; val az = p.ys[i]; val bx = p.xs[j]; val bz = p.ys[j]
        val ex = bx - ax; val ez = bz - az; val len = hypot(ex, ez)
        if (len < 1e-6) continue
        var fx = ez / len; var fz = -ex / len
        if (((ax + bx) / 2 - mx) * fx + ((az + bz) / 2 - mz) * fz < 0) { fx = -fx; fz = -fz }
        val part: PartBuilder
        val u0: Double; val u1: Double; val vh: Double
        if (p.bark[i]) {
            // The strip covers half the way round; v runs down the side.
            part = barks
            val ta = atan2(az, ax)
            var dt = atan2(bz, bx) - ta
            if (dt > PI) dt -= 2 * PI else if (dt < -PI) dt += 2 * PI
            u0 = (ta + PI) / PI * bw; u1 = u0 + dt / PI * bw
            vh = h * bw / PI
        } else {
            // Fibres up and down; along the face from where the line
            // crosses the middle, so neighbours line up.
            part = splits
            val along = (ax * ex + az * ez) / len
            u0 = (along + 2) * sh / h; u1 = u0 + len * sh / h
            vh = sh
        }
        val bark = p.bark[i]
        fun nrm(x: Double, z: Double): Pair<Double, Double> {
            if (!bark) return fx to fz
            val l = max(hypot(x, z), 1e-6)
            return x / l to z / l
        }
        val (nax, naz) = nrm(ax, az); val (nbx, nbz) = nrm(bx, bz)
        val col = IntArray((ROWS + 1) * 2)
        for (r in 0..ROWS) {
            val y = h / 2 - h * r / ROWS; val v = vh * r / ROWS
            col[r * 2] = part.vert(ax - mx, y, az - mz, nax, 0.0, naz, u0, v)
            col[r * 2 + 1] = part.vert(bx - mx, y, bz - mz, nbx, 0.0, nbz, u1, v)
        }
        for (r in 0 until ROWS) {
            val a = col[r * 2]; val b = col[r * 2 + 1]; val c = col[r * 2 + 3]; val d = col[r * 2 + 2]
            part.tri(a, b, c, fx, 0.0, fz)
            part.tri(a, c, d, fx, 0.0, fz)
        }
    }
    return Mesh(listOfNotNull(ends.build(), barks.build(), splits.build()))
}

/** An axe from primitives: an ash haft and a forged head, its edge along
 *  the haft. Its frame is the hands; the head is out along -z. */
private fun axeMesh(): Mesh {
    val len = Wood.HAFT
    val sh = (FirewoodArt.split?.height ?: 512).toDouble()
    val haft = PartBuilder(Skin.SPLIT, android.graphics.Color.rgb(92, 64, 43))
    val sides = 10; val r = 0.055
    for (i in 0 until sides) {
        val a0 = i * 2 * PI / sides; val a1 = (i + 1) * 2 * PI / sides
        val am = (a0 + a1) / 2
        val q = intArrayOf(
            haft.vert(cos(a0) * r, sin(a0) * r, 0.0, cos(a0), sin(a0), 0.0, i * 40.0, 0.0),
            haft.vert(cos(a1) * r, sin(a1) * r, 0.0, cos(a1), sin(a1), 0.0, (i + 1) * 40.0, 0.0),
            haft.vert(cos(a1) * r, sin(a1) * r, -len, cos(a1), sin(a1), 0.0, (i + 1) * 40.0, sh * 2),
            haft.vert(cos(a0) * r, sin(a0) * r, -len, cos(a0), sin(a0), 0.0, i * 40.0, sh * 2),
        )
        haft.tri(q[0], q[1], q[2], cos(am), sin(am), 0.0)
        haft.tri(q[0], q[2], q[3], cos(am), sin(am), 0.0)
    }
    // The head's profile: the eye round the haft, the bit flaring down to a
    // curved edge. Profile x runs out along the haft, its depth across.
    val px = ArrayList<Double>(); val py = ArrayList<Double>()
    fun line(x: Double, y: Double) { px += x; py += y }
    fun quad(cx: Double, cy: Double, x: Double, y: Double) {
        val sx = px.last(); val sy = py.last()
        for (s in 1..8) {
            val t = s / 8.0
            line((1 - t) * (1 - t) * sx + 2 * (1 - t) * t * cx + t * t * x, (1 - t) * (1 - t) * sy + 2 * (1 - t) * t * cy + t * t * y)
        }
    }
    line(-0.17, 0.15); line(0.17, 0.15); line(0.14, -0.14)
    quad(0.16, -0.4, 0.33, -0.6)
    quad(0.04, -0.7, -0.25, -0.6)
    quad(-0.13, -0.36, -0.13, -0.14)
    val head = PartBuilder(Skin.PLAIN, android.graphics.Color.rgb(52, 52, 54), shiny = true)
    val depth = 0.055; val base = -len + 0.12
    // Profile (x, y) at depth d → the hands' frame.
    fun at(x: Double, y: Double, d: Double) = Triple(d, y, -x + base)
    val m = px.size
    for (d in listOf(depth, -depth)) {
        val nx = if (d > 0) 1.0 else -1.0
        val (cx0, cy0, cz0) = at(0.0, -0.25, d)
        val c = head.vert(cx0, cy0, cz0, nx, 0.0, 0.0, 0.0, 0.0)
        val idx = IntArray(m) { val (x, y, z) = at(px[it], py[it], d); head.vert(x, y, z, nx, 0.0, 0.0, 0.0, 0.0) }
        for (i in 0 until m) head.tri(c, idx[i], idx[(i + 1) % m], nx, 0.0, 0.0)
    }
    var turning = 0.0
    for (i in 0 until m) { val j = (i + 1) % m; turning += px[i] * py[j] - px[j] * py[i] }
    val out = if (turning > 0) 1.0 else -1.0
    for (i in 0 until m) {
        val j = (i + 1) % m
        val ex = px[j] - px[i]; val ey = py[j] - py[i]; val l = hypot(ex, ey)
        if (l < 1e-6) continue
        // Outward, whichever way round the profile runs.
        val nx = ey / l * out; val ny = -ex / l * out
        // The profile's normal (nx, ny) in the hands' frame.
        val ox = 0.0; val oy = ny; val oz = -nx
        val q = listOf(at(px[i], py[i], depth), at(px[j], py[j], depth), at(px[j], py[j], -depth), at(px[i], py[i], -depth))
            .map { (x, y, z) -> head.vert(x, y, z, ox, oy, oz, 0.0, 0.0) }
        head.tri(q[0], q[1], q[2], ox, oy, oz)
        head.tri(q[0], q[2], q[3], ox, oy, oz)
    }
    return Mesh(listOfNotNull(haft.build(), head.build()))
}

/** Places meshes in the world and draws them, lit by the sun. */
private class Painter {
    private val paint = Paint(Paint.FILTER_BITMAP_FLAG or Paint.ANTI_ALIAS_FLAG)
    private val flat = Paint(Paint.ANTI_ALIAS_FLAG)
    private val shaders = HashMap<Bitmap, BitmapShader>()
    private val tri = Path()

    private fun shader(b: Bitmap, mode: Shader.TileMode): BitmapShader = shaders.getOrPut(b) {
        BitmapShader(b, mode, mode)
    }

    /** World = m·v + t, m a rotation as rows. */
    fun place(mesh: Mesh, m: DoubleArray, tx: Double, ty: Double, tz: Double) {
        for (p in mesh.parts) for (i in 0 until p.n) {
            val x = p.pos[i * 3].toDouble(); val y = p.pos[i * 3 + 1].toDouble(); val z = p.pos[i * 3 + 2].toDouble()
            p.wx[i] = (m[0] * x + m[1] * y + m[2] * z + tx).toFloat()
            p.wy[i] = (m[3] * x + m[4] * y + m[5] * z + ty).toFloat()
            p.wz[i] = (m[6] * x + m[7] * y + m[8] * z + tz).toFloat()
        }
    }

    /** Draws a placed mesh: the faces toward the camera, each vertex lit by
     *  the sun and the sky. A convex mesh's front faces never overlap. */
    fun draw(c: Canvas, cam: Cam, mesh: Mesh, m: DoubleArray, wood: Int, alpha: Float) {
        if (alpha <= 0f) return
        for (p in mesh.parts) {
            for (i in 0 until p.n) {
                val wx = p.wx[i].toDouble(); val wy = p.wy[i].toDouble(); val wz = p.wz[i].toDouble()
                val d = cam.depth(wy, wz)
                p.scr[i * 2] = cam.sx(wx, d); p.scr[i * 2 + 1] = cam.sy(wy, wz, d)
                val x = p.nor[i * 3].toDouble(); val y = p.nor[i * 3 + 1].toDouble(); val z = p.nor[i * 3 + 2].toDouble()
                val nx = m[0] * x + m[1] * y + m[2] * z
                val ny = m[3] * x + m[4] * y + m[5] * z
                val nz = m[6] * x + m[7] * y + m[8] * z
                val lit = max(0.0, nx * Wood.LX + ny * Wood.LY + nz * Wood.LZ)
                var r = 0.396 + 0.72 * lit; var g = 0.409 + 0.69 * lit; var b = 0.43 + 0.65 * lit
                val t = p.tint
                r *= android.graphics.Color.red(t) / 255.0; g *= android.graphics.Color.green(t) / 255.0; b *= android.graphics.Color.blue(t) / 255.0
                if (p.shiny) {
                    // Blinn: the sun glinting off the steel.
                    var vx = -wx; var vy = Cam.EYE_Y - wy; var vz = Cam.EYE_Z - wz
                    val vl = sqrt(vx * vx + vy * vy + vz * vz); vx /= vl; vy /= vl; vz /= vl
                    var hx = vx + Wood.LX; var hy = vy + Wood.LY; var hz = vz + Wood.LZ
                    val hl = sqrt(hx * hx + hy * hy + hz * hz); hx /= hl; hy /= hl; hz /= hl
                    val s = 0.85 * max(0.0, nx * hx + ny * hy + nz * hz).pow(40.0)
                    r += s; g += s; b += s
                }
                p.col[i] = android.graphics.Color.rgb((r.coerceIn(0.0, 1.0) * 255).toInt(), (g.coerceIn(0.0, 1.0) * 255).toInt(), (b.coerceIn(0.0, 1.0) * 255).toInt())
            }
            // Only the faces turned toward the camera.
            p.outN = 0
            var k = 0
            while (k < p.tris.size) {
                val a = p.tris[k].toInt(); val b = p.tris[k + 1].toInt(); val cc = p.tris[k + 2].toInt()
                val ux = p.wx[b] - p.wx[a]; val uy = p.wy[b] - p.wy[a]; val uz = p.wz[b] - p.wz[a]
                val vx = p.wx[cc] - p.wx[a]; val vy = p.wy[cc] - p.wy[a]; val vz = p.wz[cc] - p.wz[a]
                val nx = uy * vz - uz * vy; val ny = uz * vx - ux * vz; val nz = ux * vy - uy * vx
                val ex = -p.wx[a]; val ey = Cam.EYE_Y.toFloat() - p.wy[a]; val ez = Cam.EYE_Z.toFloat() - p.wz[a]
                if (nx * ex + ny * ey + nz * ez > 0) {
                    p.out[p.outN] = p.tris[k]; p.out[p.outN + 1] = p.tris[k + 1]; p.out[p.outN + 2] = p.tris[k + 2]
                    p.outN += 3
                }
                k += 3
            }
            if (p.outN == 0) continue
            val img = when (p.skin) {
                Skin.END -> FirewoodArt.ends[wood]
                Skin.BARK -> FirewoodArt.barks[wood]
                Skin.SPLIT -> FirewoodArt.split
                Skin.PLAIN -> null
            }
            if (Build.VERSION.SDK_INT < 29) {
                // No textured vertices before Android 10: flat, lit colour.
                flat.alpha = 255
                for (q in 0 until p.outN step 3) {
                    val a = p.out[q].toInt(); val b = p.out[q + 1].toInt(); val cc = p.out[q + 2].toInt()
                    tri.reset()
                    tri.moveTo(p.scr[a * 2], p.scr[a * 2 + 1]); tri.lineTo(p.scr[b * 2], p.scr[b * 2 + 1]); tri.lineTo(p.scr[cc * 2], p.scr[cc * 2 + 1]); tri.close()
                    val base = if (img == null) p.col[a] else android.graphics.Color.rgb(
                        android.graphics.Color.red(p.col[a]) * 3 / 5, android.graphics.Color.green(p.col[a]) * 9 / 20, android.graphics.Color.blue(p.col[a]) * 3 / 10,
                    )
                    flat.color = base
                    flat.alpha = (alpha * 255).toInt()
                    c.drawPath(tri, flat)
                }
                continue
            }
            paint.shader = img?.let {
                shader(it, when (p.skin) { Skin.END -> Shader.TileMode.CLAMP; Skin.BARK -> Shader.TileMode.MIRROR; else -> Shader.TileMode.REPEAT })
            }
            paint.alpha = (alpha.coerceIn(0f, 1f) * 255).toInt()
            c.drawVertices(
                Canvas.VertexMode.TRIANGLES, p.n * 2, p.scr, 0, if (img != null) p.uv else null, 0,
                p.col, 0, p.out, 0, p.outN, paint,
            )
            paint.shader = null
        }
    }
}

/** The convex hull of points (x, z), anticlockwise. */
private fun hull(xs: DoubleArray, zs: DoubleArray, n: Int): IntArray {
    if (n < 3) return IntArray(n) { it }
    val idx = (0 until n).sortedWith(compareBy({ xs[it] }, { zs[it] }))
    fun cross(o: Int, a: Int, b: Int) = (xs[a] - xs[o]) * (zs[b] - zs[o]) - (zs[a] - zs[o]) * (xs[b] - xs[o])
    val h = IntArray(2 * n); var k = 0
    for (i in idx) { while (k >= 2 && cross(h[k - 2], h[k - 1], i) <= 0) k--; h[k++] = i }
    val lower = k + 1
    for (i in idx.reversed()) { while (k >= lower && cross(h[k - 2], h[k - 1], i) <= 0) k--; h[k++] = i }
    return h.copyOf(max(k - 1, 0))
}

/** Rotations as rows. */
private fun turnMatrix(t: Double): DoubleArray {
    val c = cos(t); val s = sin(t)
    return doubleArrayOf(c, 0.0, -s, 0.0, 1.0, 0.0, s, 0.0, c)
}

private fun mul(a: DoubleArray, b: DoubleArray) = DoubleArray(9) { val r = it / 3; val c = it % 3; a[r * 3] * b[c] + a[r * 3 + 1] * b[3 + c] + a[r * 3 + 2] * b[6 + c] }
private fun rotY(a: Double): DoubleArray { val c = cos(a); val s = sin(a); return doubleArrayOf(c, 0.0, s, 0.0, 1.0, 0.0, -s, 0.0, c) }
private fun rotZ(a: Double): DoubleArray { val c = cos(a); val s = sin(a); return doubleArrayOf(c, -s, 0.0, s, c, 0.0, 0.0, 0.0, 1.0) }
private fun rotX(a: Double): DoubleArray { val c = cos(a); val s = sin(a); return doubleArrayOf(1.0, 0.0, 0.0, 0.0, c, -s, 0.0, s, c) }

/** A piece of firewood off the block: it topples outward, top first, and
 *  falls into the yard round the back of the block, where it stays. */
private class Thrown(
    val mesh: Mesh, val wood: Int, val turn: Double,
    val x0: Double, val y0: Double, val z0: Double,
    val x1: Double, val y1: Double, val z1: Double,
    val vy: Double, val fly: Double, val roll: Double, val yaw: Double, val start: Double,
) {
    val m = DoubleArray(9)
    var tx = x0; var ty = y0; var tz = z0
    var alpha = 1f
    var fadeFrom = -1.0
    var landed = false
    var level = 0

    /** Where it is at `now`; whether it's still moving. */
    fun pose(now: Double): Boolean {
        val t = (now - start).coerceAtLeast(0.0)
        val f = (t / fly).coerceAtMost(1.0)
        tx = x0 + (x1 - x0) * f; tz = z0 + (z1 - z0) * f
        val tt = f * fly
        ty = y0 + vy * tt - Wood.GRAVITY / 2 * tt * tt
        var tip = roll * f.pow(1.25)
        if (t > fly) {
            // One low bounce where it lands.
            val u = ((t - fly) / 0.18).coerceAtMost(1.0)
            ty = y1 + 0.07 * sin(PI * u) * (1 - u)
            tip = roll * (1 - 0.03 * sin(PI * u) * (1 - u))
        }
        mul(rotY(yaw * f), mul(rotZ(tip), turnMatrix(turn))).copyInto(m)
        return t < fly + 0.18
    }
}

/** A splinter in the air, or lying where it fell. */
private class Chip(
    val color: Int, val pw: Float, val ph: Float,
    var x: Float, var y: Float, var vx: Float, var vy: Float,
    var spin: Float, var angle: Float, val floor: Float,
) {
    var landed = -1.0
    var alpha = 1f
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
    val meshes = remember { pile.pieces.map { pieceMesh(it, pile.wood) }.toMutableList() }
    val thrown = remember { ArrayList<Thrown>() }
    val chips = remember { ArrayList<Chip>() }
    val painter = remember { Painter() }
    val axeMesh = remember { axeMesh() }
    var taught by remember { mutableStateOf(pile.taught) }
    var turned by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { count(pile.split) }
    val axeAngle = remember { Animatable(Wood.RAISED) }
    val axeAlpha = remember { Animatable(0f) }
    var strike by remember { mutableStateOf(doubleArrayOf(0.0, Wood.TALL, 0.0)) }
    val woodY = remember { Animatable(0f) }
    val woodAlpha = remember { Animatable(1f) }
    var frame by remember { mutableIntStateOf(0) }
    var running by remember { mutableStateOf(false) }
    var busyUntil by remember { mutableStateOf(0.0) }
    var swinging by remember { mutableStateOf(false) }
    var queued by remember { mutableStateOf<Pair<Float, Float>?>(null) }
    var settingUp by remember { mutableStateOf(false) }
    // Spin left in the wood after a flick, radians a second.
    var spin by remember { mutableStateOf(0.0) }
    var notch by remember { mutableIntStateOf(0) }
    var lastNotch by remember { mutableStateOf(0L) }
    var lastClatter by remember { mutableStateOf(0L) }

    fun cam(): Cam? = if (size.width > 0 && size.height > 0) Cam(size.width.toFloat(), size.height.toFloat()) else null
    fun save() = Defaults.set(Wood.SAVED_KEY, pile.json().toString())
    fun clock() = System.nanoTime() / 1e9

    DisposableEffect(Unit) {
        onDispose {
            spin = 0.0
            for (i in shown.indices) if (i < pile.pieces.size) { shown[i][0] = pile.pieces[i].ox; shown[i][1] = pile.pieces[i].oy }
            save()
        }
    }

    /** Keeps frames coming for a while at least. */
    fun wake(forSeconds: Double = 0.0) {
        busyUntil = max(busyUntil, clock() + forSeconds)
        if (running) return
        running = true
        scope.launch {
            var last = withFrameNanos { it }
            while (true) {
                val nowN = withFrameNanos { it }
                val dt = min((nowN - last) / 1e9, 1.0 / 30)
                last = nowN
                val now = clock()
                var busy = now < busyUntil
                if (spin != 0.0) {
                    pile.turn = Math.IEEEremainder(pile.turn + spin * dt, 2 * PI)
                    spin *= exp(-4.5 * dt)
                    if (abs(spin) < 0.08) { spin = 0.0; save() }
                    busy = true
                }
                // The halves of a split part a little.
                for (i in shown.indices) {
                    if (i >= pile.pieces.size) break
                    val p = pile.pieces[i]
                    val dx = p.ox - shown[i][0]; val dy = p.oy - shown[i][1]
                    if (dx == 0.0 && dy == 0.0) continue
                    if (abs(dx) + abs(dy) > 0.0005) {
                        val f = min(1.0, dt * 22)
                        shown[i][0] += dx * f; shown[i][1] += dy * f
                    } else {
                        shown[i][0] = p.ox; shown[i][1] = p.oy
                    }
                    busy = true
                }
                val it = thrown.iterator()
                while (it.hasNext()) {
                    val t = it.next()
                    if (t.pose(now)) busy = true
                    if (!t.landed && now - t.start >= t.fly) {
                        t.landed = true
                        val ms = System.currentTimeMillis()
                        if (ms - lastClatter > 70) { lastClatter = ms; sound.clatter() }
                    }
                    if (t.fadeFrom >= 0) {
                        t.alpha = (1 - (now - t.fadeFrom) / (if (still) 0.25 else 0.4)).toFloat()
                        if (t.alpha <= 0) it.remove() else busy = true
                    }
                }
                val w = size.width.toFloat(); val h = size.height.toFloat()
                val ci = chips.listIterator()
                while (ci.hasNext()) {
                    val p = ci.next()
                    val fdt = dt.toFloat()
                    if (p.landed >= 0) {
                        if (now - p.landed > 1.1) p.alpha -= fdt * 3
                    } else {
                        p.vy += 2100 * density * fdt
                        p.x += p.vx * fdt
                        p.y += p.vy * fdt
                        p.angle += p.spin * fdt
                        if (p.y >= p.floor) {
                            p.y = p.floor
                            if (p.vy > 260 * density) {
                                p.vy *= -0.22f; p.vx *= 0.45f; p.spin *= 0.3f
                            } else {
                                p.vx = 0f; p.vy = 0f
                                p.landed = now
                            }
                        }
                    }
                    if (p.alpha <= 0 || p.y > h + 20 || p.x < -20 || p.x > w + 20) ci.remove()
                }
                if (chips.isNotEmpty()) busy = true
                frame++
                if (!busy) break
            }
            running = false
        }
    }

    fun turnBy(a: Double) {
        pile.turn = Math.IEEEremainder(pile.turn + a, 2 * PI)
        val nn = floor(pile.turn / (PI / 6)).toInt()
        if (nn != notch) {
            notch = nn
            val ms = System.currentTimeMillis()
            if (ms - lastNotch > 60) { lastNotch = ms; Haptics.selection() }
        }
        frame++
    }

    fun teach() {
        if (taught || !turned || pile.split == 0) return
        taught = true
        pile.taught = true
    }

    /** A point in the round's frame, as the wood is turned (world x, z). */
    fun turnedX(x: Double, y: Double) = x * cos(pile.turn) - y * sin(pile.turn)
    fun turnedZ(x: Double, y: Double) = x * sin(pile.turn) + y * cos(pile.turn)

    /** Splinters off the blow. */
    fun chipsAt(cam: Cam, wx: Double, wy: Double, wz: Double, n: Int, tint: Int = Wood.tints[pile.wood]) {
        if (still) return
        val d = cam.depth(wy, wz)
        val x = cam.sx(wx, d); val y = cam.sy(wy, wz, d)
        val r = android.graphics.Color.red(tint) / 255f; val g = android.graphics.Color.green(tint) / 255f; val b = android.graphics.Color.blue(tint) / 255f
        repeat(n) {
            val tone = Random.nextDouble(0.78, 0.95).toFloat()
            val dir = if (Random.nextBoolean()) 1 else -1
            chips += Chip(
                android.graphics.Color.rgb(r * tone, g * tone * 0.95f, b * tone * 0.9f),
                Random.nextDouble(2.0, 5.0).toFloat() * density, Random.nextDouble(5.0, 11.0).toFloat() * density,
                x + Random.nextDouble(-8.0, 8.0).toFloat() * density, y + density,
                dir * Random.nextDouble(60.0, 220.0).toFloat() * density, -Random.nextDouble(160.0, 420.0).toFloat() * density,
                Random.nextDouble(-14.0, 14.0).toFloat(), Random.nextDouble(0.0, 6.0).toFloat(),
                cam.block.bottom + Random.nextDouble(-10.0, 22.0).toFloat() * density,
            )
        }
        wake()
    }

    /** Off the side of the block it was cut away to, round the back, so the
     *  yard fills round the block, not in front of it. */
    fun tumble(p: WoodPiece, mesh: Mesh, offX: Double, offY: Double, side: Double) {
        val now = clock()
        val cx = p.cx + offX; val cz = p.cy + offY
        val x0 = turnedX(cx, cz); val z0 = turnedZ(cx, cz); val y0 = Wood.TALL / 2
        if (still) {
            val t = Thrown(mesh, pile.wood, pile.turn, x0, y0, z0, x0, y0, z0, 0.0, 1e-3, 0.0, 0.0, now)
            t.landed = true
            t.fadeFrom = now
            thrown += t
            wake()
            return
        }
        // How far it reaches out on the side it tips to: lying down, that's
        // how high its middle sits.
        var half = 0.0
        for (i in 0 until p.n) {
            val wx = turnedX(p.xs[i] + offX, p.ys[i] + offY)
            half = max(half, (wx - x0) * side)
        }
        half = half.coerceIn(0.03, 1.0)
        val phi = if (side > 0) Random.nextDouble(-1.6, -0.25) else Random.nextDouble(-2.9, -1.55)
        val reach = Random.nextDouble(1.8, 2.1) + Wood.TALL / 2
        val x1 = cos(phi) * reach; val z1 = sin(phi) * reach
        // Lands on whatever already lies there.
        val level = thrown.count { it.fadeFrom < 0 && hypot(it.x1 - x1, it.z1 - z1) < 0.7 }
        val y1 = -Wood.BLOCK_HEIGHT + half + level * 0.16
        val up = Random.nextDouble(3.4, 4.4)
        val drop = y0 - y1
        val fly = (up + sqrt(up * up + 2 * Wood.GRAVITY * drop)) / Wood.GRAVITY
        // Tipped onto its side, then turned to lie out from the block.
        val roll = -side * PI / 2
        var yaw = if (side > 0) -phi else PI - phi
        yaw = Math.IEEEremainder(yaw, 2 * PI)
        val vy = (y1 - y0 + Wood.GRAVITY / 2 * fly * fly) / fly
        val t = Thrown(mesh, pile.wood, pile.turn, x0, y0, z0, x1, y1, z1, vy, fly, roll, yaw, now)
        t.level = level
        thrown += t
        val live = thrown.filter { it.fadeFrom < 0 }
        if (live.size > Wood.KEEP) live.take(live.size - Wood.KEEP).forEach { it.fadeFrom = now }
        wake()
    }

    lateinit var swing: (Float, Float) -> Unit

    /** Back up and out of sight after the blow. */
    suspend fun lift(after: Long) {
        delay(after)
        scope.launch { axeAngle.animateTo(0.3f, tween(200, easing = Wood.easeOut)) }
        scope.launch { axeAlpha.animateTo(0f, tween(180, easing = LinearEasing)) }
        delay(140)
        swinging = false
        if (!settingUp) queued?.let { queued = null; swing(it.first, it.second) }
    }

    /** The next round is put on the block: it drops on and settles. */
    suspend fun setUp() {
        var next = Random.nextInt(FirewoodArt.woods.size - 1)
        if (next >= pile.wood) next += 1
        pile.wood = next
        pile.pieces.clear(); pile.pieces += WoodPiece.round()
        shown.clear(); shown += doubleArrayOf(0.0, 0.0)
        meshes.clear(); meshes += pieceMesh(pile.pieces[0], pile.wood)
        save()
        wake(1.0)
        if (still) {
            woodAlpha.snapTo(0f)
            woodAlpha.animateTo(1f, tween(200))
            settingUp = false
            return
        }
        woodY.snapTo(2.6f)
        woodY.animateTo(0f, tween(200, easing = Wood.fall))
        sound.knock()
        Haptics.impact(Haptics.Impact.Light)
        settingUp = false
        if (!swinging) queued?.let { queued = null; swing(it.first, it.second) }
        woodY.animateTo(0.07f, tween(60))
        woodY.animateTo(0f, tween(70))
    }

    suspend fun blow(cam: Cam, x: Double, sx: Double, sy: Double, sz: Double, cuts: List<Triple<Int, WoodPiece, WoodPiece>>, glances: Boolean) {
        if (cuts.isEmpty()) {
            if (glances) {
                // Too near the edge to bite: the blade skims off.
                sound.glance()
                Haptics.impact(Haptics.Impact.Light)
                chipsAt(cam, sx, sy, sz, 3)
            } else {
                // Into the bare block.
                sound.knock()
                Haptics.impact(Haptics.Impact.Medium)
                chipsAt(cam, sx, sy, sz, 4, android.graphics.Color.rgb(115, 102, 87))
            }
            lift(140)
            return
        }
        sound.split()
        Haptics.impact(Haptics.Impact.Heavy)
        chipsAt(cam, sx, sy, sz, 9)
        val nx = cos(pile.turn); val ny = -sin(pile.turn)
        val cutAt = cuts.associate { it.first to (it.second to it.third) }
        val pieces = ArrayList<WoodPiece>(); val offs = ArrayList<DoubleArray>(); val ms = ArrayList<Mesh>()
        val going = ArrayList<Triple<WoodPiece, DoubleArray, Double>>()
        for (i in pile.pieces.indices) {
            val ab = cutAt[i]
            if (ab == null) { pieces += pile.pieces[i]; offs += shown[i]; ms += meshes[i]; continue }
            for ((half, sign) in listOf(ab.first to -1.0, ab.second to 1.0)) {
                half.ox += nx * Wood.GAP * sign; half.oy += ny * Wood.GAP * sign
                if (half.falls) {
                    going += Triple(half, shown[i].copyOf(), sign)
                } else {
                    pieces += half; offs += shown[i].copyOf(); ms += pieceMesh(half, pile.wood)
                }
            }
        }
        pile.pieces.clear(); pile.pieces += pieces
        shown.clear(); shown += offs
        meshes.clear(); meshes += ms
        pile.split += 1
        for ((p, off, sign) in going) tumble(p, pieceMesh(p, pile.wood), off[0], off[1], sign)
        teach()
        save()
        count(pile.split)
        wake(1.0)
        // The blade carries on into the cut.
        if (still) axeAngle.snapTo(-0.1f) else scope.launch { axeAngle.animateTo(-0.1f, tween(60, easing = Wood.easeOut)) }
        settingUp = pile.pieces.isEmpty()
        if (settingUp) scope.launch { delay(if (still) 250 else 700); setUp() }
        lift(200)
    }

    swing = swing@{ px, py ->
        val cam = cam() ?: return@swing
        if (swinging || settingUp) { queued = px to py; return@swing }
        swinging = true
        spin = 0.0
        // What the blow goes through: the blade's plane is world x = const.
        val top = Wood.TALL
        val x = cam.onLevel(px, py, top)?.first ?: 0.0
        val nx = cos(pile.turn); val ny = -sin(pile.turn)
        val cuts = ArrayList<Triple<Int, WoodPiece, WoodPiece>>()
        var near = -Double.MAX_VALUE; var far = Double.MAX_VALUE; var any = false
        for ((i, piece) in pile.pieces.withIndex()) {
            // Where the blade's plane crosses it, front to back.
            var z0 = Double.MAX_VALUE; var z1 = -Double.MAX_VALUE
            for (k in 0 until piece.n) {
                val l = (k + 1) % piece.n
                val ax = turnedX(piece.xs[k] + piece.ox, piece.ys[k] + piece.oy); val az = turnedZ(piece.xs[k] + piece.ox, piece.ys[k] + piece.oy)
                val bx = turnedX(piece.xs[l] + piece.ox, piece.ys[l] + piece.oy); val bz = turnedZ(piece.xs[l] + piece.ox, piece.ys[l] + piece.oy)
                if ((ax - x) * (bx - x) < 0) {
                    val z = az + (bz - az) * (x - ax) / (bx - ax)
                    z0 = min(z0, z); z1 = max(z1, z)
                }
            }
            if (z0 == Double.MAX_VALUE) continue
            any = true
            near = max(near, z1); far = min(far, z0)
            val c = x - (nx * piece.ox + ny * piece.oy)
            val parts = piece.cut(nx, ny, c)
            if (parts != null && min(parts.first.area, parts.second.area) >= Wood.SLIVER * WoodPiece.wholeArea) cuts += Triple(i, parts.first, parts.second)
        }
        var sx = x; var sy = top; var sz = 0.0
        if (any) {
            // The edge bites in the middle of what it crosses.
            sz = if (near > -Double.MAX_VALUE && far < Double.MAX_VALUE) (near + far) / 2 else 0.0
        } else {
            // Nothing there: the axe goes into the block.
            val q = cam.onLevel(px, py, 0.0) ?: (x to 0.0)
            val r = hypot(q.first, q.second); val lim = Wood.BLOCK_RADIUS * 0.85
            sx = if (r > lim) q.first / r * lim else q.first
            sz = if (r > lim) q.second / r * lim else q.second
            sy = 0.0
        }
        strike = doubleArrayOf(sx, sy, sz)
        val duration = if (still) 80 else 150
        scope.launch {
            axeAngle.snapTo(Wood.RAISED)
            axeAlpha.snapTo(0f)
            launch { axeAlpha.animateTo(1f, tween(duration / 2, easing = LinearEasing)) }
            if (!still) sound.swish()
            wake(2.0)
            // Coming down from over your head, onto the wood ever faster.
            axeAngle.animateTo(0f, tween(duration, easing = Wood.fall))
            blow(cam, x, sx, sy, sz, cuts, any && cuts.isEmpty())
        }
    }

    // ALMA_DEV_FIREWOOD=swing: one blow a little after it opens, for a
    // still; =loop: three cuts side by side, then a turn to cross them, over
    // and over, for a recording; =turn: the wood turned a quarter, no blow.
    LaunchedEffect(Unit) {
        val dev = DevFlags.env("ALMA_DEV_FIREWOOD") ?: return@LaunchedEffect
        delay(1500)
        if (dev.contains("turn")) turnBy(PI / 2)
        if (!dev.contains("swing") && !dev.contains("loop")) return@LaunchedEffect
        val g = SeededRandom(5)
        do {
            for (k in 0 until 3) {
                val cam = cam() ?: return@LaunchedEffect
                swing((cam.mx + cam.radius * ((k - 1) + (g.next() - 0.5) * 0.3) * 0.55).toFloat(), (cam.my - cam.radius * 1.3).toFloat())
                delay(700)
                if (!dev.contains("loop")) return@LaunchedEffect
            }
            repeat(24) { turnBy(0.065); delay(16) }
        } while (dev.contains("loop"))
    }

    val bitmapPaint = remember { Paint(Paint.FILTER_BITMAP_FLAG or Paint.ANTI_ALIAS_FLAG) }
    val shadowPaint = remember {
        Paint(Paint.ANTI_ALIAS_FLAG).apply {
            shader = RadialGradient(0f, 0f, 1f, android.graphics.Color.argb(0.55f, 0f, 0f, 0f), android.graphics.Color.argb(0f, 0f, 0f, 0f), Shader.TileMode.CLAMP)
        }
    }
    val castPaint = remember { Paint(Paint.ANTI_ALIAS_FLAG).apply { color = android.graphics.Color.argb(92, 12, 8, 4) } }
    val fill = remember { Paint(Paint.ANTI_ALIAS_FLAG) }
    val cast = remember { Path().apply { fillType = Path.FillType.WINDING } }
    val velocity = remember { VelocityTracker() }
    val perf = remember { DevFlags.env("ALMA_DEV_FIREWOOD")?.contains("perf") == true }
    val perfStat = remember { LongArray(2) }
    val hx = remember { DoubleArray(512) }
    val hz = remember { DoubleArray(512) }

    Box(modifier) {
        androidx.compose.foundation.Canvas(
            Modifier.fillMaxSize()
                .onSizeChanged { size = it }
                .semantics {
                    contentDescription = "Firewood"
                    onClick { cam()?.let { swing((it.mx + it.radius * 0.1).toFloat(), (it.my - it.radius).toFloat()) }; true }
                }
                .pointerInput(Unit) { detectTapGestures { swing(it.x, it.y) } }
                .pointerInput(Unit) {
                    detectHorizontalDragGestures(
                        onDragStart = { spin = 0.0; velocity.resetTracking() },
                        onDragEnd = {
                            val cam = cam()
                            val v = velocity.calculateVelocity().x
                            if (cam != null && !still) {
                                spin = (-v / cam.radius).coerceIn(-14.0, 14.0)
                                if (abs(spin) > 0.3) wake() else spin = 0.0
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
                        cam()?.let { turnBy(-dx / it.radius) }
                    }
                },
        ) {
            frame
            val began = System.nanoTime()
            val cam = cam() ?: return@Canvas
            val c = drawContext.canvas.nativeCanvas
            // The yard, filling the frame.
            FirewoodArt.ground?.let { y ->
                val k = max(cam.w / y.width, cam.h / y.height)
                val dw = y.width * k; val dh = y.height * k
                c.drawBitmap(y, null, RectF((cam.w - dw) / 2, (cam.h - dh) / 2, (cam.w + dw) / 2, (cam.h + dh) / 2), bitmapPaint)
            }
            c.drawColor(android.graphics.Color.argb(if (dark) 0.45f else 0.06f, 0f, 0f, 0f))
            val r = cam.blockShadow
            c.save()
            c.translate(r.centerX(), r.centerY())
            c.scale(r.width() / 2, r.height() / 2)
            c.drawCircle(0f, 0f, 1f, shadowPaint)
            c.restore()

            // Split wood in the yard: shadows on the ground, then what lies
            // behind the block.
            val now = clock()
            for (t in thrown) { t.pose(now); painter.place(t.mesh, t.m, t.tx, t.ty, t.tz) }
            fun castOnto(parts: List<Part>, level: Double, path: Path) {
                var n = 0
                for (p in parts) for (i in 0 until p.n) {
                    if (n >= hx.size) break
                    val up = p.wy[i] - level
                    hx[n] = p.wx[i] - Wood.LX / Wood.LY * up; hz[n] = p.wz[i] - Wood.LZ / Wood.LY * up; n++
                }
                val hl = hull(hx, hz, n)
                if (hl.size < 3) return
                for ((j, i) in hl.withIndex()) {
                    val d = cam.depth(level, hz[i])
                    if (j == 0) path.moveTo(cam.sx(hx[i], d), cam.sy(level, hz[i], d)) else path.lineTo(cam.sx(hx[i], d), cam.sy(level, hz[i], d))
                }
                path.close()
            }
            cast.rewind()
            for (t in thrown) if (t.alpha > 0.5f) castOnto(t.mesh.parts.filter { it.skin == Skin.END }, -Wood.BLOCK_HEIGHT, cast)
            c.drawPath(cast, castPaint)
            val behind = thrown.filter { it.ty < -0.05 }.sortedWith(compareBy({ it.level }, { -cam.depth(it.ty, it.tz) }))
            for (t in behind) painter.draw(c, cam, t.mesh, t.m, t.wood, t.alpha)
            FirewoodArt.block?.let { c.drawBitmap(it, null, cam.block, bitmapPaint) }

            // The wood on the block, placed, its shadow cast on the block's
            // top, then drawn back to front.
            val wa = woodAlpha.value
            val lift = woodY.value.toDouble()
            val m = turnMatrix(pile.turn)
            val n = min(pile.pieces.size, min(meshes.size, shown.size))
            for (i in 0 until n) {
                val p = pile.pieces[i]
                val cx = p.cx + shown[i][0]; val cz = p.cy + shown[i][1]
                painter.place(meshes[i], m, turnedX(cx, cz), Wood.TALL / 2 + lift, turnedZ(cx, cz))
            }
            if (lift < 0.01 && wa > 0.5f) {
                cast.rewind()
                for (i in 0 until n) castOnto(meshes[i].parts.filter { it.skin == Skin.END }, 0.0, cast)
                c.save()
                c.clipPath(cam.top)
                c.drawPath(cast, castPaint)
                c.restore()
            }
            // Back to front: a piece goes after another when the camera is on
            // its side of a line between them (they're convex and apart).
            val fx = Array(n) { i -> val p = pile.pieces[i]; DoubleArray(p.n) { turnedX(p.xs[it] + shown[i][0], p.ys[it] + shown[i][1]) } }
            val fz = Array(n) { i -> val p = pile.pieces[i]; DoubleArray(p.n) { turnedZ(p.xs[it] + shown[i][0], p.ys[it] + shown[i][1]) } }
            fun behindOf(a: Int, b: Int): Boolean? {
                // Some edge of a with all of b outside it: which side the eye is.
                for ((s, o) in listOf(a to b, b to a)) {
                    val xs = fx[s]; val zs = fz[s]; val k = xs.size
                    var area = 0.0
                    for (i in 0 until k) { val j = (i + 1) % k; area += xs[i] * zs[j] - xs[j] * zs[i] }
                    val sign = if (area > 0) 1.0 else -1.0
                    for (i in 0 until k) {
                        val j = (i + 1) % k
                        // Outward normal of edge i.
                        val ex = xs[j] - xs[i]; val ez = zs[j] - zs[i]
                        val ox = ez * sign; val oz = -ex * sign
                        var out = true
                        for (q in fx[o].indices) if ((fx[o][q] - xs[i]) * ox + (fz[o][q] - zs[i]) * oz < -1e-9) { out = false; break }
                        if (!out) continue
                        val eye = (0 - xs[i]) * ox + (Cam.EYE_Z - zs[i]) * oz
                        // Eye outside s's edge → s is behind o.
                        return if (s == a) eye > 0 else eye <= 0
                    }
                }
                return null
            }
            val behindAll = Array(n) { a -> BooleanArray(n) { b -> a != b && behindOf(a, b) == true } }
            val left = (0 until n).toMutableList()
            val order = ArrayList<Int>(n)
            val depthOf = DoubleArray(n) { i -> cam.depth(0.0, fz[i].average()) }
            while (left.isNotEmpty()) {
                // The one nothing else is behind; the farthest when unsure.
                val pick = left.firstOrNull { a -> left.none { b -> behindAll[b][a] } }
                    ?: left.maxBy { depthOf[it] }
                order += pick
                left.remove(pick)
            }
            if (wa > 0f) for (i in order) painter.draw(c, cam, meshes[i], m, pile.wood, wa)

            // Firewood on its way down, then splinters.
            val flying = thrown.filter { it.ty >= -0.05 }.sortedBy { -cam.depth(it.ty, it.tz) }
            for (t in flying) painter.draw(c, cam, t.mesh, t.m, t.wood, t.alpha)
            for (p in chips) {
                c.save()
                c.translate(p.x, p.y)
                c.rotate(Math.toDegrees(p.angle.toDouble()).toFloat())
                fill.color = p.color
                fill.alpha = (p.alpha.coerceIn(0f, 1f) * 255).toInt()
                c.drawRoundRect(RectF(-p.pw / 2, -p.ph / 2, p.pw / 2, p.ph / 2), density, density, fill)
                c.restore()
            }
            // The axe, from the hands at the bottom of the frame.
            val aa = axeAlpha.value
            if (aa > 0f) {
                val am = rotX(axeAngle.value.toDouble())
                val s = strike
                painter.place(axeMesh, am, s[0], s[1] + 0.6, s[2] + Wood.HAFT - 0.12)
                painter.draw(c, cam, axeMesh, am, pile.wood, aa)
            }
            // ALMA_DEV_FIREWOOD=…perf: what a frame costs to draw, in the log.
            if (perf) {
                perfStat[0] += System.nanoTime() - began; perfStat[1]++
                if (perfStat[1] == 120L) {
                    android.util.Log.i("AlmaFirewood", "draw %.2f ms/frame, %d pieces, %d thrown".format(perfStat[0] / 120 / 1e6, pile.pieces.size, thrown.size))
                    perfStat[0] = 0; perfStat[1] = 0
                }
            }
        }
        // The game this one follows, credited in the corner.
        val links = LocalUriHandler.current
        T(
            L10n.tr("Inspired by Firewood by shapiro500"), IosFont.caption2, Color.White.copy(alpha = 0.78f),
            Modifier.align(Alignment.BottomStart).padding(10.dp).clip(CircleShape)
                .background(Color.Black.copy(alpha = 0.3f))
                .clickable { runCatching { links.openUri("https://screen.toys/firewood/") } }
                .padding(horizontal = 9.dp, vertical = 4.dp),
        )
        if (!taught) {
            T(
                L10n.tr("Drag to turn the wood · Tap where to split"), IosFont.footnote, Color.White.copy(alpha = 0.92f),
                Modifier.align(Alignment.TopCenter).padding(top = 14.dp).clip(CircleShape)
                    .background(Color.Black.copy(alpha = 0.38f)).padding(horizontal = 12.dp, vertical = 6.dp),
            )
        }
    }
}
