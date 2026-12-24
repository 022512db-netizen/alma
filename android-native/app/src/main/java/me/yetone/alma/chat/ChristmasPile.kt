// The snow that settles along a composer's top edge while it snows over the
// chat: the desktop's piling-rounded snow (cvSnowAccumulation), with its
// shapes and colours, as iOS's Chat/ChristmasPile.swift. It lies still, laid
// out once for a width.

package me.yetone.alma.chat

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.unit.Dp
import kotlin.math.abs
import kotlin.math.ceil
import kotlin.math.exp
import kotlin.math.max
import kotlin.math.min
import kotlin.random.Random
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.Motion

/** The snow on a composer with corners of [radius]. It goes before the
 *  card's glass, which would clip it. [found]: as for [ChristmasSnow]. */
internal fun Modifier.christmasPile(radius: Dp, found: () -> Boolean): Modifier = composed {
    val falls = christmasFalls(found)
    val shown by animateFloatAsState(if (falls) 1f else 0f, tween(if (falls) 250 else 160, easing = Motion.enter), label = "snow-pile")
    val dark = LocalDark.current
    val pile = remember { SnowPile() }
    drawWithContent {
        drawContent()
        if (shown > 0f) pile.draw(this, radius.toPx(), dark, shown)
    }
}

/** How high the snow lies and how far its front hangs, a dp at a time:
 *  cvSnowDrifts, laid out once for the widest composer. A composer shows as
 *  much as it is wide, so one that turns or narrows keeps its drifts. */
internal class SnowDrifts(r: Random = Random(System.nanoTime())) {
    private class Bump(val c: Float, val w: Float, val h: Float)

    /** A glint: where along, and where between the top and the front. */
    class Glint(val x: Float, val y: Float, val radius: Float)

    private val heights: FloatArray
    private val fronts: FloatArray
    val glints: List<Glint>

    init {
        fun each(step: Int, bump: () -> Bump) = (0 until REACH step step).map { at -> bump().let { Bump(at + it.c * step, it.w, it.h) } }
        // Drifts of different sizes, one to each stretch of 65.
        val drifts = each(65) { Bump(r.nextFloat(), 28 + r.nextFloat() * 72, 1.5f + r.nextFloat() * 4.5f) }
        // Lumps: narrow, of uneven size and spacing, some in clusters.
        val lumps = ArrayList<Bump>()
        var x = r.nextFloat() * 12
        while (x < REACH) {
            lumps.add(Bump(x, 2.5f + r.nextFloat() * 4, 0.3f + r.nextFloat() * 0.9f))
            x += 5 + r.nextFloat() * r.nextFloat() * 30
        }
        val drips = each(75) { Bump(r.nextFloat(), 6 + r.nextFloat() * 10, 0.5f + r.nextFloat() * 0.7f) }
        // Value noise: random heights on a lattice, eased in between.
        fun noise(step: Int): (Float) -> Float {
            val v = FloatArray(REACH / step + 3) { r.nextFloat() * 2 - 1 }
            return { at ->
                val f = at / step
                val i = f.toInt()
                val t = ease(f - i)
                v[i] * (1 - t) + v[i + 1] * t
            }
        }
        fun List<Bump>.sum(at: Float): Float {
            var s = 0f
            for (b in this) {
                val u = (at - b.c) / b.w
                if (abs(u) < 3) s += b.h * exp(-u * u)
            }
            return s
        }
        val coarse = noise(16)
        val front = noise(8)
        heights = FloatArray(REACH + 1) { 2.6f + 0.6f * coarse(it.toFloat()) + drifts.sum(it.toFloat()) + lumps.sum(it.toFloat()) }
        // The front just covers the edge; where the snow lies thick ([lip])
        // it bulges a little over it, or it reads as sliding off.
        fronts = FloatArray(REACH + 1) { drips.sum(it.toFloat()) + 0.1f * front(it.toFloat()) }
        glints = (0 until REACH step 32).map { Glint(it + r.nextFloat() * 32, r.nextFloat(), 0.3f + r.nextFloat() * 0.25f) }
    }

    /** The snow's height at [x] of an edge [span] long: 2 thick at both
     *  ends, where it rolls on over the corners. */
    fun top(x: Float, span: Float): Float {
        val v = 2 + (max(read(heights, x), 1.2f) - 2) * ends(x, span)
        // Past 7 a drift eases toward 10 instead of being sheared flat.
        return if (v > 7) 7 + 3 * (1 - exp(-(v - 7) / 3)) else v
    }

    /** How far its front hangs over the edge there. */
    fun lip(x: Float, span: Float): Float {
        val thick = ((top(x, span) - 3) / 4).coerceIn(0f, 1f)
        return (0.3f + read(fronts, x) * thick) * ends(x, span)
    }

    private fun ends(x: Float, span: Float) = ease((min(x, span - x) / 56).coerceIn(0f, 1f))

    private fun ease(t: Float) = t * t * (3 - 2 * t)

    private fun read(a: FloatArray, x: Float): Float {
        val f = x.coerceIn(0f, REACH.toFloat())
        val i = f.toInt().coerceAtMost(REACH - 1)
        return a[i] + (a[i + 1] - a[i]) * (f - i)
    }

    companion object {
        const val REACH = 1200

        /** Every composer's, so another chat's looks the same. */
        val shared by lazy { SnowDrifts() }
    }
}

/** The snow on one composer, laid out again only when its width changes. */
private class SnowPile {
    private var width = -1f
    private var radius = -1f
    private var density = -1f
    private val body = Path()
    private val rim = Path()
    private val shade = Path()
    private val drapes = Path()
    private val drapesRim = Path()
    private var bodyBox = Rect.Zero
    private var shadeBox = Rect.Zero
    private var drapesBox = Rect.Zero
    private val dots = Path()

    fun draw(scope: DrawScope, r: Float, dark: Boolean, alpha: Float) = with(scope) {
        if (size.width != width || r != radius || density != this@SnowPile.density) build(size.width, r, density)
        val look = if (dark) Look.Dark else Look.Light
        translate(0f, density) { drawPath(body, Under, alpha) }
        drawPath(rim, look.shadow, alpha)
        drawPath(drapesRim, look.shadow, alpha)
        drawPath(body, look.body(bodyBox), alpha)
        drawPath(drapes, look.body(drapesBox), alpha)
        drawPath(shade, look.shade(shadeBox), alpha)
        drawPath(dots, Color.White, 0.9f * alpha)
    }

    /** The card's top edge is y 0; [d] pixels to a dp. */
    private fun build(w: Float, r: Float, d: Float) {
        width = w
        radius = r
        density = d
        for (p in arrayOf(body, rim, shade, drapes, drapesRim, dots)) p.reset()
        val br = min(r, w / 2)
        val span = w - 2 * br
        if (span < 40 * d) return
        val drifts = SnowDrifts.shared
        val n = ceil(span / d / 2).toInt()
        fun x(i: Int) = br + span * i / n
        val top = FloatArray(n + 1) { drifts.top(span / d * it / n, span / d) * d }
        val lip = FloatArray(n + 1) { drifts.lip(span / d * it / n, span / d) * d }
        /** Between two lines along the edge, both softened. */
        fun band(p: Path, upper: (Int) -> Float, lower: (Int) -> Float) {
            p.moveTo(x(0), upper(0))
            for (i in 1 until n) p.quadraticTo(x(i), upper(i), (x(i) + x(i + 1)) / 2, (upper(i) + upper(i + 1)) / 2)
            p.lineTo(x(n), upper(n))
            p.lineTo(x(n), lower(n))
            for (i in n - 1 downTo 1) p.quadraticTo(x(i), lower(i), (x(i) + x(i - 1)) / 2, (lower(i) + lower(i - 1)) / 2)
            p.lineTo(x(0), lower(0))
            p.close()
        }
        band(body, { -top[it] }, { lip[it] })
        // The body a hair taller (its rim, which keeps white snow visible on
        // a light page) and a little lower (its shadow on the card).
        band(rim, { -top[it] - 0.5f * d }, { lip[it] + 0.7f * d })
        // Lit from above: a third of the way down, the snow curves away into
        // a cool shade, thinning to nothing at the ends.
        val ease = FloatArray(n + 1) {
            val e = (min(it, n - it) * span / n / (28 * d)).coerceIn(0f, 1f)
            e * e * (3 - 2 * e)
        }
        band(shade, { lip[it] - (lip[it] + top[it] * 0.65f) * ease[it] }, { lip[it] })
        // Over each corner it rolls down as a crescent, 2 thick at the top
        // and nothing at the side; its rim is a hair more.
        fun crescents(p: Path, by: Float) {
            fun round(cx: Float, cy: Float, r: Float) = Rect(cx - r, cy - r, cx + r, cy + r)
            for (side in intArrayOf(1, -1)) {
                val c = if (side > 0) br else w - br
                val up = if (side > 0) 270f else -90f
                val end = if (side > 0) 180f else 0f
                p.moveTo(c + side * by, -2 * by)
                p.arcTo(round(c + side * by, br - by, br + by), up, end - up, false)
                p.arcTo(round(c, br, br), end, up - end, false)
                p.close()
            }
        }
        crescents(drapes, d)
        crescents(drapesRim, 1.25f * d)
        // White points in the shaded front, where it shows.
        for (g in drifts.glints) {
            if (g.x >= span / d) break
            val t = drifts.top(g.x, span / d)
            if (t < 3) continue
            val y = -t * 0.45f + (drifts.lip(g.x, span / d) + t * 0.45f) * g.y * 0.6f
            dots.addOval(Rect(Offset(br + g.x * d, y * d), g.radius * d))
        }
        bodyBox = body.getBounds()
        shadeBox = shade.getBounds()
        drapesBox = drapes.getBounds()
    }
}

private val Under = Color(180, 200, 220, 64)

private class Look(val shadow: Color, private val body: Array<Pair<Float, Color>>, private val shade: Array<Pair<Float, Color>>) {
    fun body(box: Rect) = Brush.verticalGradient(*body, startY = box.top, endY = box.bottom)
    fun shade(box: Rect) = Brush.verticalGradient(*shade, startY = box.top, endY = box.bottom)

    companion object {
        val Dark = Look(
            Color(0, 0, 0, 77),
            arrayOf(0f to Color(250, 252, 255), 0.5f to Color(246, 249, 253), 0.85f to Color(240, 245, 251), 1f to Color(236, 242, 250)),
            arrayOf(0f to Color(196, 210, 232, 0), 1f to Color(178, 196, 226)),
        )
        val Light = Look(
            Color(128, 150, 186, 51),
            arrayOf(0f to Color(255, 255, 255), 0.5f to Color(255, 255, 255), 0.85f to Color(251, 252, 255), 1f to Color(247, 250, 254)),
            arrayOf(0f to Color(214, 225, 241, 0), 1f to Color(200, 214, 236)),
        )
    }
}
