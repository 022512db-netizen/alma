// 小猫种鱼 (iOS: Agents/FishGarden.swift, kept alike, the same numbers):
// after the old children's story where a kitten watches the farmers plant
// corn and buries a fish to grow more fish. In the story nothing comes up;
// here it does. Tap the soil and the kitten's fish goes in tail up, tap it
// to water it (it also grows on its own while the agent works), and once
// it's a little tree hung with fish, tap to pick them into the basket.

package me.yetone.alma.agents

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableDoubleStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.yetone.alma.design.*
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.L10n
import kotlin.math.abs
import kotlin.math.hypot
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow
import kotlin.math.sin

private fun clamp01(v: Double) = min(max(v, 0.0), 1.0)

/** Close to cubic-bezier(.23, 1, .32, 1): quick, then settling. */
internal fun fishEase(p: Double) = 1 - (1 - clamp01(p)).pow(4)

/**
 * The garden: six plots, each 0 bare soil, 1 a fish planted tail up, 2 a
 * sprout, 3 a young tree, 4 hung with fish. Times are seconds since 1970.
 * [load] and [save] keep it between visits (a string "stage:since,…").
 */
class FishGardenModel(private val load: () -> String? = { null }, private val save: (String) -> Unit = {}) {
    data class Plot(val stage: Int = 0, val since: Double = 0.0)
    /** A stage change being drawn: the growth runs from [from] to [to]. */
    data class Change(val from: Double, val to: Double, val at: Double, val dur: Double)
    sealed interface Tapped {
        data object Planted : Tapped
        data object Watered : Tapped
        data class Picked(val n: Int) : Tapped
        data object Busy : Tapped
    }

    companion object {
        const val PLOTS = 6
        const val KEY = "agentGames.fish.garden"
        const val TOTAL_KEY = "agentGames.fish.total"
        /** A stage a while: the fish grows on its own about every forty seconds. */
        const val GROW = 40.0
        const val FLIGHT = 0.55
        const val STAGGER = 0.08
        /** Each tree bears this many fish. */
        const val CROP = 3

        fun stageName(stage: Int) = when (stage) {
            0 -> "Bare soil"
            1 -> "A fish, planted"
            2 -> "A sprout"
            3 -> "A young fish tree"
            else -> "Fish to pick"
        }
    }

    val plots = Array(PLOTS) { Plot() }
    val changes = HashMap<Int, Change>()
    val drops = HashMap<Int, Double>()
    val picks = HashMap<Int, Double>()
    private var lookPlot = -1
    private var lookAt = 0.0
    private var happyAt = -10.0

    fun restore(now: Double, dev: String? = null) {
        load()?.split(',')?.takeIf { it.size == PLOTS }?.forEachIndexed { i, s ->
            val parts = s.split(':')
            val stage = parts.getOrNull(0)?.toIntOrNull() ?: return@forEachIndexed
            plots[i] = Plot(stage.coerceIn(0, 4), parts.getOrNull(1)?.toDoubleOrNull() ?: now)
        }
        // ALMA_DEV_FISH=ripe|mix|empty: a garden to photograph.
        when (dev) {
            "ripe" -> for (i in 0 until PLOTS) plots[i] = Plot(4, now)
            "mix" -> listOf(0, 1, 2, 3, 4, 4).forEachIndexed { i, s -> plots[i] = Plot(s, now) }
            "empty" -> for (i in 0 until PLOTS) plots[i] = Plot()
        }
        catchUp(now, animate = false)
    }

    fun growth(i: Int, now: Double): Double {
        val s = plots[i].stage.toDouble()
        val c = changes[i] ?: return s
        if (now < c.at) return c.from
        val p = (now - c.at) / c.dur
        if (p >= 1) return s
        return c.from + (c.to - c.from) * fishEase(p)
    }

    fun tap(i: Int, now: Double): Tapped {
        changes[i]?.let { if (now < it.at + it.dur * 0.6) return Tapped.Busy }
        picks[i]?.let { if (now < it + 0.35) return Tapped.Busy }
        lookPlot = i
        lookAt = now
        val g = growth(i, now)
        return when (plots[i].stage) {
            0 -> {
                plots[i] = Plot(1, now)
                changes[i] = Change(0.0, 1.0, now, 0.45)
                persist()
                Tapped.Planted
            }
            in 1..3 -> {
                plots[i] = Plot(plots[i].stage + 1, now)
                drops[i] = now
                // The plant grows once the drops reach it.
                changes[i] = Change(g, plots[i].stage.toDouble(), now + 0.22, 0.5)
                persist()
                Tapped.Watered
            }
            else -> {
                plots[i] = Plot(0, now)
                changes.remove(i)
                picks[i] = now
                happyAt = now + FLIGHT
                persist()
                Tapped.Picked(CROP)
            }
        }
    }

    fun pet(now: Double) { happyAt = now }

    /** Grows what has waited long enough; true when something changed. */
    fun tick(now: Double): Boolean = catchUp(now, animate = true)

    private fun catchUp(now: Double, animate: Boolean): Boolean {
        var changed = false
        for (i in 0 until PLOTS) {
            if (plots[i].stage !in 1..3) continue
            val from = plots[i].stage
            var p = plots[i]
            while (p.stage in 1..3 && now - p.since >= GROW) p = Plot(p.stage + 1, p.since + GROW)
            if (p.stage != from) {
                plots[i] = p
                changed = true
                if (animate) changes[i] = Change(from.toDouble(), p.stage.toDouble(), now, 0.6)
            }
        }
        if (changed) persist()
        return changed
    }

    private fun persist() = save(plots.joinToString(",") { "${it.stage}:${it.since}" })

    /** The fish flying to the basket right now, for the count shown in it. */
    fun inFlight(now: Double): Int = picks.values.sumOf { at -> (0 until CROP).count { k -> now < at + FLIGHT + k * STAGGER } }

    /** 0..<1 through a happy moment, or -1. */
    fun happy(now: Double): Double {
        val d = now - happyAt
        return if (d >= 0 && d < 1.1) d / 1.1 else -1.0
    }

    fun looking(now: Double): Int? = if (lookPlot >= 0 && now - lookAt < 3) lookPlot else null
}

/** Where things are in the yard: two beds of three plots, the kitten at the front left, its basket at the front right. */
internal class FishLayout(val w: Float, val h: Float) {
    val u = min(w * 0.27f, h * 0.21f)
    val horizon = h * 0.24f

    fun plot(i: Int): Pair<Offset, Float> {
        val back = i < 3
        val xs = if (back) floatArrayOf(0.25f, 0.5f, 0.75f) else floatArrayOf(0.19f, 0.5f, 0.81f)
        return Offset(w * xs[i % 3], h * (if (back) 0.45f else 0.66f)) to (if (back) 0.84f else 1f)
    }

    fun hitRect(i: Int): Rect {
        val (p, s) = plot(i)
        val k = u * s
        return Rect(p.x - 0.48f * k, p.y - 1.0f * k, p.x + 0.48f * k, p.y + 0.2f * k)
    }

    val kittenBase = Offset(w * 0.15f, h * 0.975f)
    val kittenH = u * 1.05f
    val kittenRect = Rect(kittenBase.x - kittenH * 0.4f, kittenBase.y - kittenH, kittenBase.x + kittenH * 0.55f, kittenBase.y)
    val basketBase = Offset(w * 0.84f, h * 0.965f)
    val basketH = u * 0.42f

    /** Where the fish hang on a ripe tree, in the yard (their middles), nose up. */
    fun crop(i: Int): List<Offset> {
        val (p, s) = plot(i)
        val k = u * s
        return FishShapes.cropPoints(FishShapes.stemTop(4.0)).map { Offset(p.x + it.x * k, p.y + (it.y + FishShapes.HANG_L / 2) * k) }
    }

    fun landing(k: Int): Offset {
        val xs = floatArrayOf(-0.2f, 0.22f, 0.02f)
        return Offset(basketBase.x + xs[k % 3] * basketH, basketBase.y - basketH * 0.95f)
    }
}

private class FishInk(dark: Boolean, primary: Color) {
    private fun c(light: Long, darkV: Long, d: Boolean) = Color(0xFF000000 or (if (d) darkV else light))
    val sky = primary.copy(alpha = 0.035f)
    val ground = c(0xE2D4BF, 0x40372E, dark)
    val bed = c(0xD6C4AA, 0x4A3F34, dark)
    val mound = c(0xC9B394, 0x564839, dark)
    val hole = c(0x9C8366, 0x2F2721, dark)
    val stem = c(0x7C9A69, 0x6F8B60, dark)
    val leaf = c(0x95B282, 0x7C9A6C, dark)
    val fish = c(0x8FAABF, 0x8199AD, dark)
    val fin = c(0x7090A8, 0x667F95, dark)
    val eye = Color(0xFF2E2A28)
    val drop = c(0x8DB8D6, 0x7EA6C2, dark)
    val fur = c(0xE0A86E, 0xC48E5C, dark)
    val stripe = c(0xC48850, 0x9E6E44, dark)
    val cream = c(0xF6E9D6, 0xDCCBB2, dark)
    val pink = Color(0xFFE3A39A)
    val basket = c(0xCBAA7B, 0x8A7152, dark)
    val weave = c(0xAC8A5C, 0x6C5940, dark)
}

/** The shapes, in a plot's own units (1 = the scene's unit, y up negative, the mound's middle at 0,0). */
internal object FishShapes {
    const val BURIED_L = 0.4f
    const val HANG_L = 0.26f

    fun stemH(g: Double): Float = when {
        g <= 1 -> 0f
        g <= 2 -> 0.28f * (g - 1).toFloat()
        g <= 3 -> 0.28f + 0.32f * (g - 2).toFloat()
        else -> 0.6f + 0.12f * min(g - 3, 1.0).toFloat()
    }

    fun stemTop(g: Double, sway: Float = 0f): Offset {
        val h = stemH(g)
        return Offset(sway * h, -h - 0.04f)
    }

    fun cropPoints(t: Offset) = listOf(Offset(t.x - 0.24f, t.y + 0.02f), Offset(t.x + 0.24f, t.y + 0.02f), Offset(t.x + 0.02f, t.y - 0.14f))

    fun body(l: Float) = Path().apply {
        moveTo(0.5f * l, 0f)
        cubicTo(0.38f * l, -0.3f * l, -0.12f * l, -0.22f * l, -0.3f * l, 0f)
        cubicTo(-0.12f * l, 0.22f * l, 0.38f * l, 0.3f * l, 0.5f * l, 0f)
        close()
    }

    fun tail(l: Float) = Path().apply {
        moveTo(-0.24f * l, 0f)
        lineTo(-0.52f * l, -0.21f * l)
        quadraticTo(-0.45f * l, -0.08f * l, -0.44f * l, 0f)
        quadraticTo(-0.45f * l, 0.08f * l, -0.52f * l, 0.21f * l)
        close()
    }

    fun gill(l: Float) = Path().apply {
        moveTo(0.17f * l, -0.13f * l)
        quadraticTo(0.25f * l, 0f, 0.17f * l, 0.13f * l)
    }

    fun leaf(len: Float) = Path().apply {
        moveTo(0f, 0f)
        cubicTo(len * 0.3f, -len * 0.34f, len * 0.75f, -len * 0.22f, len, 0f)
        cubicTo(len * 0.75f, len * 0.22f, len * 0.3f, len * 0.34f, 0f, 0f)
        close()
    }
}

/** The yard, drawn, with a tap target over each plot and the kitten. */
@Composable
fun FishGardenYard(modifier: Modifier = Modifier, total: Int, onPicked: (Int) -> Unit) {
    val model = remember {
        FishGardenModel({ Defaults.string(FishGardenModel.KEY) }, { Defaults.set(FishGardenModel.KEY, it) })
            .apply { restore(System.currentTimeMillis() / 1000.0, DevFlags.env("ALMA_DEV_FISH")) }
    }
    // Bumped when a plot changes, for what's composed (the hint, the plots' semantics).
    var version by remember { mutableIntStateOf(0) }
    var now by remember { mutableDoubleStateOf(System.currentTimeMillis() / 1000.0) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(Unit) {
        while (true) {
            withFrameNanos { }
            now = System.currentTimeMillis() / 1000.0
        }
    }
    LaunchedEffect(Unit) {
        // Fish grow on their own while the sheet is open, and catch up on
        // what they grew while it was shut.
        while (true) {
            if (model.tick(System.currentTimeMillis() / 1000.0)) version++
            delay(1000)
        }
    }
    val ink = FishInk(LocalDark.current, Theme.Text.primary)
    val density = LocalDensity.current
    BoxWithConstraints(modifier) {
        val wPx = constraints.maxWidth.toFloat()
        val hPx = constraints.maxHeight.toFloat()
        val lay = remember(wPx, hPx) { FishLayout(wPx, hPx) }
        Canvas(Modifier.fillMaxSize()) {
            val shown = (total - model.inFlight(now)).coerceIn(0, 5)
            FishPainter(this, lay, model, ink, now).paint(shown)
        }
        val v = version
        for (i in 0 until FishGardenModel.PLOTS) {
            val r = lay.hitRect(i)
            val stage = model.plots[i].stage
            val name = L10n.tr(FishGardenModel.stageName(stage))
            Box(
                Modifier.offset { IntOffset(r.left.toInt(), r.top.toInt()) }
                    .size(with(density) { r.width.toDp() }, with(density) { r.height.toDp() })
                    .clickable(remember { MutableInteractionSource() }, indication = null, role = Role.Button) {
                        when (val t = model.tap(i, System.currentTimeMillis() / 1000.0)) {
                            FishGardenModel.Tapped.Planted -> Haptics.impact(Haptics.Impact.Light)
                            FishGardenModel.Tapped.Watered -> Haptics.impact(Haptics.Impact.Soft)
                            is FishGardenModel.Tapped.Picked -> {
                                onPicked(t.n)
                                Haptics.impact(Haptics.Impact.Medium)
                                scope.launch {
                                    // One soft tick as each fish lands in the basket.
                                    delay((FishGardenModel.FLIGHT * 1000).toLong())
                                    repeat(t.n) { Haptics.impact(Haptics.Impact.Light); delay((FishGardenModel.STAGGER * 1000).toLong()) }
                                }
                            }
                            FishGardenModel.Tapped.Busy -> {}
                        }
                        version++
                    }
                    .semantics { contentDescription = name; stateDescription = "$stage" }
                    .testTag("fishPlot$i"),
            )
        }
        val k = lay.kittenRect
        Box(
            Modifier.offset { IntOffset(k.left.toInt(), k.top.toInt()) }
                .size(with(density) { k.width.toDp() }, with(density) { k.height.toDp() })
                .clickable(remember { MutableInteractionSource() }, indication = null, role = Role.Button) {
                    Haptics.impact(Haptics.Impact.Soft)
                    model.pet(System.currentTimeMillis() / 1000.0)
                }
                .semantics { contentDescription = L10n.tr("Kitten") }
                .testTag("fishKitten"),
        )
        AnimatedVisibility(
            v >= 0 && model.plots.all { it.stage == 0 },
            Modifier.fillMaxWidth().offset { IntOffset(0, (lay.horizon * 0.5f - with(density) { 9.dp.toPx() }).toInt()) },
            enter = fadeIn(tween(200)), exit = fadeOut(tween(150)),
        ) {
            T(
                "Tap the soil to plant a fish", IosFont.footnote, Theme.Text.tertiary,
                Modifier.fillMaxWidth().testTag("fishHint"), maxLines = 1, align = androidx.compose.ui.text.style.TextAlign.Center,
            )
        }
    }
}

private class FishPainter(val d: DrawScope, val lay: FishLayout, val model: FishGardenModel, val ink: FishInk, val now: Double) {
    fun paint(shown: Int) = with(d) {
        val w = lay.w
        val h = lay.h
        val u = lay.u
        drawRect(ink.sky, Offset.Zero, Size(w, h))
        val ground = Path().apply {
            moveTo(0f, lay.horizon + u * 0.06f)
            quadraticTo(w * 0.55f, lay.horizon - u * 0.1f, w, lay.horizon + u * 0.02f)
            lineTo(w, h)
            lineTo(0f, h)
            close()
        }
        drawPath(ground, ink.ground)
        for (row in 0 until 2) {
            val (p, s) = lay.plot(row * 3)
            val bh = u * s * 0.3f
            drawRoundRect(ink.bed, Offset(w * 0.05f, p.y - bh * 0.5f), Size(w * 0.9f, bh), androidx.compose.ui.geometry.CornerRadius(bh / 2))
        }
        for (i in 0 until FishGardenModel.PLOTS) plot(i)
        kitten()
        basket(shown)
        flights()
    }

    private fun DrawScope.oval(color: Color, x: Float, y: Float, w: Float, h: Float, alpha: Float = 1f) =
        drawOval(color, Offset(x, y), Size(w, h), alpha)

    private fun plot(i: Int) = with(d) {
        val (p, s) = lay.plot(i)
        val k = lay.u * s
        val g = model.growth(i, now)
        val phase = i * 1.7
        val sway = (sin(now * 1.1 + phase) * 0.06).toFloat()
        withTransform({ translate(p.x, p.y); scale(k, k, Offset.Zero) }) {
            // The tree just picked sinks away while the fish fly.
            model.picks[i]?.let { at ->
                if (now - at < 0.32) {
                    val q = clamp01((now - at) / 0.32).toFloat()
                    withTransform({ translate(0f, 0.12f * q); scale(1f, 1 - 0.5f * q, Offset.Zero) }) {
                        plant(3.999, sway, phase, hanging = false, alpha = 1 - q)
                    }
                }
            }
            oval(ink.mound, -0.4f, -0.085f, 0.8f, 0.17f)
            if (g < 1.6) oval(ink.hole, -0.11f, -0.045f, 0.22f, 0.06f, if (g < 1) 1f else (1 - (g - 1) / 0.6).toFloat())

            // The fish planted tail up, until the sprout takes its place.
            if (g > 0 && g < 2) {
                val e = fishEase(min(g, 1.0)).toFloat()
                val a = (if (g <= 1) min(1.0, g * 3) else max(0.0, 1 - (g - 1) * 1.6)).toFloat()
                clipRect(-1f, -3f, 1f, -0.015f) {
                    withTransform({
                        translate(0f, 0.07f - (1 - e) * 0.75f)
                        rotate((90 + sin(now * 2 + phase) * 3).toFloat(), Offset.Zero)
                    }) { fish(FishShapes.BURIED_L, a) }
                }
            }

            if (g > 1) plant(g, sway, phase, hanging = true, alpha = 1f)

            // Water: a few drops falling onto the mound.
            model.drops[i]?.let { at ->
                if (now - at < 0.6) for (n in 0 until 5) {
                    val t = (now - at - n * 0.05) / 0.3
                    if (t <= 0 || t >= 1) continue
                    val x = (n - 2) * 0.09f + ((n * 37) % 7) * 0.008f
                    val y = -0.95f + (t * t).toFloat() * 0.9f
                    drawPath(drop(x, y, 0.028f), ink.drop, alpha = if (t < 0.85) 1f else ((1 - t) / 0.15).toFloat())
                }
            }
        }
    }

    private fun drop(x: Float, y: Float, r: Float) = Path().apply {
        moveTo(x, y - r * 2.2f)
        quadraticTo(x + r * 0.9f, y - r, x + r, y)
        arcTo(Rect(x - r, y - r, x + r, y + r), 0f, 180f, false)
        quadraticTo(x - r * 0.9f, y - r, x, y - r * 2.2f)
        close()
    }

    private fun plant(g: Double, sway: Float, phase: Double, hanging: Boolean, alpha: Float): Unit = with(d) {
        val h = FishShapes.stemH(g)
        val top = FishShapes.stemTop(g, sway)
        val cx = sway * h * 0.2f
        val cy = -0.04f - h * 0.55f
        drawPath(Path().apply { moveTo(0f, -0.03f); quadraticTo(cx, cy, top.x, top.y) }, ink.stem, alpha, Stroke(0.034f, cap = StrokeCap.Round))

        fun leafAt(f: Float, len: Float, angle: Double) {
            if (len <= 0.005f) return
            val x = 2 * (1 - f) * f * cx + f * f * top.x
            val y = (1 - f) * (1 - f) * -0.03f + 2 * (1 - f) * f * cy + f * f * top.y
            withTransform({ translate(x, y); rotate(Math.toDegrees(angle + sway * 1.5).toFloat(), Offset.Zero) }) {
                drawPath(FishShapes.leaf(len), ink.leaf, alpha)
            }
        }
        // The first pair, the sprout's, then a second pair, then the crown.
        val a = fishEase(g - 1).toFloat()
        val pair1At = if (g < 2) 1f else 0.28f / max(h, 0.28f)
        leafAt(pair1At, 0.17f * a, -Math.PI * 0.85)
        leafAt(pair1At, 0.17f * a, -Math.PI * 0.15)
        if (g > 2) {
            val b = fishEase(g - 2).toFloat()
            val pair2At = if (g < 3) 0.97f else 0.6f / h
            leafAt(pair2At, 0.2f * b, -Math.PI * 0.9)
            leafAt(pair2At, 0.2f * b, -Math.PI * 0.1)
        }
        if (g > 3) {
            val f = fishEase(g - 3).toFloat()
            leafAt(1f, 0.16f * f, -Math.PI * 0.7)
            leafAt(1f, 0.16f * f, -Math.PI * 0.3)
            // Twigs and the fish hanging from them, nose up.
            FishShapes.cropPoints(top).forEachIndexed { k, end ->
                val tip = Offset(top.x + (end.x - top.x) * f, top.y + (end.y - top.y) * f)
                val twig = Path().apply { moveTo(top.x, top.y); quadraticTo((top.x + tip.x) / 2, min(top.y, tip.y) - 0.05f * f, tip.x, tip.y) }
                drawPath(twig, ink.stem, alpha, Stroke(0.022f, cap = StrokeCap.Round))
                if (hanging) withTransform({
                    translate(tip.x, tip.y)
                    rotate(Math.toDegrees(sin(now * 1.6 + phase + k * 1.3) * 0.14).toFloat(), Offset.Zero)
                    scale(f, f, Offset.Zero)
                    translate(0f, FishShapes.HANG_L / 2)
                    rotate(-90f, Offset.Zero)
                }) { fish(FishShapes.HANG_L, alpha) }
            }
        }
    }

    private fun fish(l: Float, alpha: Float) = with(d) {
        drawPath(FishShapes.tail(l), ink.fin, alpha)
        drawPath(FishShapes.body(l), ink.fish, alpha)
        drawPath(FishShapes.gill(l), ink.fin, alpha, Stroke(0.03f * l, cap = StrokeCap.Round))
        oval(ink.eye, 0.3f * l - 0.035f * l, -0.06f * l - 0.035f * l, 0.07f * l, 0.07f * l, alpha)
    }

    // The kitten, sitting, in its own units: 1 = its height, 0 at the top.
    private fun kitten() = with(d) {
        val kh = lay.kittenH
        val base = lay.kittenBase
        val happy = model.happy(now)
        val bounce = if (happy >= 0) (sin(happy * Math.PI * 2) * (1 - happy) * 0.05).toFloat() else 0f
        withTransform({ translate(base.x, base.y - kh * (1 + max(bounce, 0f))); scale(kh, kh, Offset.Zero) }) {
            val hair = 1 / kh
            val wag = (if (happy >= 0) sin(now * 6) * 0.09 else sin(now * 1.4) * 0.05).toFloat()
            val tail = Path().apply {
                moveTo(0.2f, 0.9f)
                cubicTo(0.52f, 0.96f, 0.6f + wag, 0.72f, 0.5f + wag * 0.6f, 0.5f + abs(wag) * 0.3f)
            }
            drawPath(tail, ink.fur, style = Stroke(0.085f, cap = StrokeCap.Round))
            oval(ink.fur, -0.29f, 0.37f, 0.58f, 0.62f)
            oval(ink.cream, -0.13f, 0.5f, 0.26f, 0.4f)
            for (sx in floatArrayOf(-1f, 1f)) oval(ink.cream, sx * 0.11f - 0.085f, 0.93f, 0.17f, 0.09f)
            // Ears, then the head over them.
            for (sx in floatArrayOf(-1f, 1f)) {
                drawPath(Path().apply { moveTo(sx * 0.29f, 0.24f); lineTo(sx * 0.25f, -0.02f); lineTo(sx * 0.06f, 0.1f); close() }, ink.fur)
                drawPath(Path().apply { moveTo(sx * 0.24f, 0.18f); lineTo(sx * 0.225f, 0.05f); lineTo(sx * 0.13f, 0.11f); close() }, ink.pink)
            }
            oval(ink.fur, -0.31f, 0.04f, 0.62f, 0.52f)
            for (x in floatArrayOf(-0.075f, 0f, 0.075f)) {
                drawLine(ink.stripe, Offset(x, 0.06f), Offset(x * 0.8f, 0.14f), 0.024f, StrokeCap.Round)
            }
            oval(ink.cream, -0.13f, 0.3f, 0.26f, 0.15f)

            // Eyes: on the plot last tapped, blinking now and then; ^ ^ when happy.
            var ex = 0.012f
            var ey = 0f
            model.looking(now)?.let { i ->
                val p = lay.plot(i).first
                val dx = p.x - base.x
                val dy = p.y - (base.y - kh * 0.7f)
                val dd = max(hypot(dx, dy), 1f)
                ex = dx / dd * 0.025f
                ey = dy / dd * 0.018f
            }
            val blink = happy < 0 && (now % 4.3) < 0.13
            for (sx in floatArrayOf(-1f, 1f)) {
                val cx = sx * 0.12f + ex
                val cy = 0.28f + ey
                if (happy >= 0) {
                    drawPath(Path().apply { moveTo(cx - 0.042f, cy + 0.012f); quadraticTo(cx, cy - 0.05f, cx + 0.042f, cy + 0.012f) }, ink.eye, style = Stroke(0.02f, cap = StrokeCap.Round))
                } else {
                    val ry = if (blink) 0.006f else 0.046f
                    oval(ink.eye, cx - 0.033f, cy - ry, 0.066f, ry * 2)
                }
            }
            drawPath(Path().apply { moveTo(-0.022f, 0.345f); lineTo(0.022f, 0.345f); lineTo(0f, 0.37f); close() }, ink.pink)
            val mouth = Path()
            val whiskers = Path()
            for (sx in floatArrayOf(-1f, 1f)) {
                mouth.moveTo(0f, 0.368f); mouth.quadraticTo(sx * 0.008f, 0.398f, sx * 0.042f, 0.388f)
                whiskers.moveTo(sx * 0.14f, 0.355f); whiskers.lineTo(sx * 0.37f, 0.33f)
                whiskers.moveTo(sx * 0.14f, 0.375f); whiskers.lineTo(sx * 0.37f, 0.39f)
            }
            drawPath(mouth, ink.eye, 0.7f, Stroke(max(hair, 0.01f), cap = StrokeCap.Round))
            drawPath(whiskers, ink.eye, 0.45f, Stroke(max(hair, 0.008f), cap = StrokeCap.Round))
        }
    }

    // The basket: in its own units, 1 = its height, 0 at its foot.
    private fun basket(shown: Int) = with(d) {
        val bh = lay.basketH
        withTransform({ translate(lay.basketBase.x, lay.basketBase.y); scale(bh, bh, Offset.Zero) }) {
            val hair = 1 / bh
            oval(ink.weave, -0.7f, -0.92f, 1.4f, 0.24f)
            val slots = listOf(-0.25f to -100f, 0.22f to -72f, -0.02f to -88f, 0.42f to -58f, -0.44f to -120f)
            for (k in 0 until shown) withTransform({
                translate(slots[k].first, -0.86f)
                rotate(slots[k].second, Offset.Zero)
                translate(0.18f, 0f)
            }) { fish(0.62f, 1f) }
            val front = Path().apply {
                moveTo(-0.7f, -0.8f)
                quadraticTo(0f, -0.62f, 0.7f, -0.8f)
                lineTo(0.54f, -0.08f)
                quadraticTo(0f, 0.04f, -0.54f, -0.08f)
                close()
            }
            drawPath(front, ink.basket)
            val weave = Path()
            for (y in floatArrayOf(-0.56f, -0.34f)) {
                val x = 0.7f - (y + 0.8f) * 0.16f / 0.72f - 0.02f
                weave.moveTo(-x, y); weave.quadraticTo(0f, y + 0.13f, x, y)
            }
            for (x in floatArrayOf(-0.36f, 0f, 0.36f)) { weave.moveTo(x, -0.7f); weave.lineTo(x * 0.82f, -0.06f) }
            drawPath(weave, ink.weave, style = Stroke(max(hair, 0.03f)))
            drawPath(Path().apply { moveTo(-0.7f, -0.8f); quadraticTo(0f, -0.62f, 0.7f, -0.8f) }, ink.weave, style = Stroke(0.08f, cap = StrokeCap.Round))
        }
    }

    /** Picked fish on their way to the basket: an arc, turning over once. */
    private fun flights() = with(d) {
        for ((i, at) in model.picks) {
            val starts = lay.crop(i)
            val s = lay.plot(i).second
            for (k in 0 until FishGardenModel.CROP) {
                val t = (now - at - k * FishGardenModel.STAGGER) / FishGardenModel.FLIGHT
                if (t >= 1) continue
                val q = clamp01(t).toFloat()
                val a = starts[k]
                val b = lay.landing(k)
                val mid = Offset((a.x + b.x) / 2, min(a.y, b.y) - lay.u * 0.9f)
                val x = (1 - q) * (1 - q) * a.x + 2 * (1 - q) * q * mid.x + q * q * b.x
                val y = (1 - q) * (1 - q) * a.y + 2 * (1 - q) * q * mid.y + q * q * b.y
                val l = lay.u * (FishShapes.HANG_L * s + (0.62f * lay.basketH / lay.u - FishShapes.HANG_L * s) * q)
                withTransform({ translate(x, y); rotate(-90f + q * 360f + k * 12f, Offset.Zero) }) { fish(l, 1f) }
            }
        }
    }
}
