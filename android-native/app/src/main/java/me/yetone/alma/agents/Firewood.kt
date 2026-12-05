// Firewood (iOS: Agents/Firewood.swift): rounds to split on the chopping
// block while an agent works. A tap swings the axe; a round takes one to
// three blows, by its wood and its knots, then falls apart in two and the
// next one is set up. The yard, the block, the axe, the rounds and their
// halves are photographs keyed out of a flat green (`assets/AgentGames/`).

package me.yetone.alma.agents

import android.graphics.Bitmap
import android.graphics.Paint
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
import androidx.compose.foundation.gestures.detectTapGestures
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
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.LocalReduceMotion
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.JsonValue
import kotlin.math.PI
import kotlin.math.asin
import kotlin.math.max
import kotlin.math.min
import kotlin.random.Random

/** The photographs, decoded once, on first use (the tip warms them off the
 *  main thread while the game is only offered). */
internal object FirewoodArt {
    const val ROUNDS = 8

    val yard by lazy { AgentGameAssets.bitmap("yard") }
    val stump by lazy { AgentGameAssets.bitmap("stump") }
    val axe by lazy { AgentGameAssets.bitmap("axe") }
    val logs by lazy { (0 until ROUNDS).map { AgentGameAssets.bitmap("log$it") } }
    /** Left and right half of each round. */
    val halves by lazy { (0 until ROUNDS).map { AgentGameAssets.bitmap("half${2 * it}") to AgentGameAssets.bitmap("half${2 * it + 1}") } }

    /** Touches them all, so the first swing doesn't wait on the disk. */
    fun warm() { yard; stump; axe; logs; halves }
}

private object Wood {
    const val SAVED_KEY = "agentGames.firewood.state"
    /** Blows each round takes: oak, birch, pine, beech, ash, birch,
     *  resinous pine, knotted oak. */
    val toughness = intArrayOf(2, 1, 1, 1, 2, 1, 2, 3)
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

/** Where things stand in the yard, for a size and a round. */
private class Scene(val w: Float, val h: Float, log: Int) {
    val stump: RectF
    val logRect: RectF
    val logShadow: RectF
    val stumpShadow: RectF
    val strikeX: Float
    val strikeY: Float
    val aw: Float
    val ah: Float
    val axeX: Float
    val axeY: Float

    init {
        // The block stands on the ground near the bottom.
        val sw = min(w * 0.64f, h * 0.36f * 720 / 628); val sh = sw * 628 / 720
        stump = RectF((w - sw) / 2, h - sh - h * 0.05f, (w + sw) / 2, h - h * 0.05f)
        stumpShadow = RectF(stump.left - sw * 0.06f, stump.bottom - sh * 0.16f, stump.left - sw * 0.06f + sw * 1.12f, stump.bottom - sh * 0.16f + sh * 0.3f)
        // The round sits in the middle of the block's top.
        val face = stump.top + sh * 0.18f
        val lw = sw * 0.54f
        val img = FirewoodArt.logs[log]
        val lh = if (img != null) lw * img.height / img.width else lw * 1.2f
        logRect = RectF((w - lw) / 2, face - lh * 0.87f, (w + lw) / 2, face - lh * 0.87f + lh)
        logShadow = RectF(logRect.centerX() - lw * 0.62f, face - lw * 0.13f, logRect.centerX() + lw * 0.62f, face - lw * 0.13f + lw * 0.34f)
        strikeX = logRect.centerX(); strikeY = logRect.top + lh * 0.12f
        // The axe: its grip off the right edge, its edge on the round's top.
        aw = w * 0.82f; ah = aw * 328 / 976
        axeX = strikeX + (Wood.GRIP_X - Wood.BLADE_X) * aw
        axeY = strikeY + (Wood.GRIP_Y - Wood.BLADE_Y) * ah
    }
}

/** A half or a splinter in the air, or lying where it fell. */
private class Piece(
    val image: Bitmap?, val color: Int,
    val pw: Float, val ph: Float,
    /** The point it turns about, as fractions of its size. */
    val ax: Float, val ay: Float,
    var x: Float, var y: Float,
    var vx: Float, var vy: Float,
    var spin: Float, var angle: Float,
    /** The ground it lands on, and the angle it comes to lie at. */
    val floor: Float, val lie: Float,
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
    // Where the pile is: the round on the block, how many blows it has had,
    // and how many have been split.
    var log by remember { mutableIntStateOf(0) }
    var hits by remember { mutableIntStateOf(0) }
    var split by remember { mutableIntStateOf(0) }
    remember {
        val saved = Defaults.json(Wood.SAVED_KEY)
        log = saved?.get("log")?.int?.coerceIn(0, FirewoodArt.ROUNDS - 1) ?: Random.nextInt(FirewoodArt.ROUNDS)
        hits = max(saved?.get("hits")?.int ?: 0, 0)
        split = max(saved?.get("split")?.int ?: 0, 0)
        0
    }
    LaunchedEffect(Unit) { count(split) }
    // The round in view: during a split it's the old one, gone.
    var shown by remember { mutableIntStateOf(log) }
    val axe = remember { Animatable(Wood.REST) }
    val logDy = remember { Animatable(0f) }
    val logAlpha = remember { Animatable(1f) }
    var logShadow by remember { mutableStateOf(true) }
    val pieces = remember { ArrayList<Piece>() }
    var frame by remember { mutableIntStateOf(0) }
    var running by remember { mutableStateOf(false) }
    var swinging by remember { mutableStateOf(false) }
    var queued by remember { mutableStateOf(false) }
    var settingUp by remember { mutableStateOf(false) }

    fun scene(): Scene? = if (size.width > 0 && size.height > 0) Scene(size.width.toFloat(), size.height.toFloat(), shown) else null

    fun save() = Defaults.setJson(Wood.SAVED_KEY, JsonValue.of("log" to log, "hits" to hits, "split" to split))

    fun run() {
        if (running) return
        running = true
        scope.launch {
            var last = withFrameNanos { it }
            while (pieces.isNotEmpty()) {
                val nowN = withFrameNanos { it }
                val dt = min((nowN - last) / 1e9f, 1f / 30)
                last = nowN
                val now = nowN / 1e9
                val w = size.width.toFloat(); val h = size.height.toFloat()
                val it = pieces.listIterator()
                while (it.hasNext()) {
                    val p = it.next()
                    if (still) {
                        p.alpha -= dt * 4
                    } else if (p.landed >= 0) {
                        // Rocks over onto its resting side, lies a moment, goes.
                        p.angle += (p.lie - p.angle) * min(1f, dt * 14)
                        if (now - p.landed > 0.9) p.alpha -= dt * 3
                    } else {
                        p.vy += 2100 * density * dt
                        p.x += p.vx * dt
                        p.y += p.vy * dt
                        p.angle += p.spin * dt
                        if (p.y >= p.floor) {
                            p.y = p.floor
                            if (p.vy > 260 * density) {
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
                frame++
            }
            running = false
        }
    }

    /** Splinters off the blow. */
    fun chips(s: Scene, n: Int) {
        if (still) return
        repeat(n) {
            val tone = Random.nextDouble(0.72, 0.92).toFloat()
            val angle = Random.nextDouble(0.0, 6.0).toFloat()
            val dir = if (Random.nextBoolean()) 1 else -1
            pieces += Piece(
                null, android.graphics.Color.rgb(tone, tone * 0.82f, tone * 0.6f),
                Random.nextDouble(2.0, 5.0).toFloat() * density, Random.nextDouble(5.0, 11.0).toFloat() * density, 0.5f, 0.5f,
                s.strikeX + Random.nextDouble(-6.0, 6.0).toFloat() * density, s.strikeY + 2 * density,
                dir * Random.nextDouble(60.0, 220.0).toFloat() * density, -Random.nextDouble(160.0, 420.0).toFloat() * density,
                Random.nextDouble(-14.0, 14.0).toFloat(), angle,
                s.stump.bottom + Random.nextDouble(-6.0, 26.0).toFloat() * density, angle,
            )
        }
        run()
    }

    lateinit var swing: () -> Unit

    /** Back up to rest after the blow. */
    suspend fun lift(after: Long, from: Float) {
        axe.snapTo(from)
        delay(after)
        axe.animateTo(Wood.REST, tween(300, easing = Wood.inOut))
        swinging = false
        if (queued) { queued = false; swing() }
    }

    /** The next round is put on the block: it drops on, rocks and settles. */
    suspend fun setUp(s: Scene) {
        shown = log
        logShadow = true
        if (still) {
            logDy.snapTo(0f)
            logAlpha.snapTo(0f)
            logAlpha.animateTo(1f, tween(200))
            settingUp = false
            return
        }
        logDy.snapTo(-s.logRect.height() * 0.9f)
        logAlpha.snapTo(0f)
        scope.launch { logAlpha.animateTo(1f, tween(80, easing = LinearEasing)) }
        scope.launch { logDy.animateTo(0f, spring(dampingRatio = 18f / (2 * kotlin.math.sqrt(520f)), stiffness = 520f)) }
        delay(150)
        sound.knock()
        Haptics.impact(Haptics.Impact.Light)
        settingUp = false
        if (queued && !swinging) { queued = false; swing() }
    }

    suspend fun splitIt(s: Scene) {
        sound.split()
        Haptics.impact(Haptics.Impact.Heavy)
        val (left, right) = FirewoodArt.halves[log]
        val k = s.logRect.width() / (FirewoodArt.logs[log]?.width ?: 352)
        for ((img, side) in listOf(left to -1f, right to 1f)) {
            img ?: continue
            val pw = img.width * k; val ph = img.height * k
            val x = if (side < 0) s.logRect.left else s.logRect.right - pw
            // Turn about the foot, so a half topples off the block.
            val ax = if (side < 0) 0.2f else 0.8f
            pieces += Piece(
                img, 0, pw, ph, ax, 0.95f,
                x + pw * ax, s.logRect.bottom - ph * 0.05f,
                if (still) 0f else side * Random.nextDouble(270.0, 320.0).toFloat() * density,
                if (still) 0f else -Random.nextDouble(470.0, 540.0).toFloat() * density,
                if (still) 0f else side * Random.nextDouble(3.2, 4.6).toFloat(), 0f,
                // Tossed off the block and out of the yard to either side; the
                // ground is only there if one falls short.
                s.stump.bottom - s.stump.height() * 0.04f + Random.nextDouble(-4.0, 8.0).toFloat() * density,
                side * (PI / 2).toFloat() * Random.nextDouble(0.92, 1.0).toFloat(),
            )
        }
        logAlpha.snapTo(0f)
        logShadow = false
        split += 1
        hits = 0
        var next = Random.nextInt(FirewoodArt.ROUNDS - 1)
        if (next >= log) next += 1
        log = next
        save()
        count(split)
        run()
        settingUp = true
        // Nothing left to stop it: the blade carries on into the block.
        val reach = s.aw * (Wood.GRIP_X - Wood.BLADE_X)
        val drop = s.stump.top + s.stump.height() * 0.1f - s.strikeY
        val through = -asin(min(0.9f, max(0f, drop) / max(reach, 1f)))
        scope.launch { delay(if (still) 250 else 520); setUp(s) }
        if (still) axe.snapTo(through) else axe.animateTo(through, tween(70, easing = Wood.easeOut))
        lift(if (still) 240 else 170, through)
    }

    suspend fun blow(s: Scene) {
        hits += 1
        val need = Wood.toughness[log]
        chips(s, if (hits >= need) 9 else 5)
        if (hits >= need) {
            splitIt(s)
        } else {
            sound.chop()
            Haptics.impact(Haptics.Impact.Heavy)
            // The round shudders on the block.
            scope.launch {
                logDy.animateTo(2.5f * density, tween(70, easing = LinearEasing))
                logDy.animateTo(0f, tween(70, easing = LinearEasing))
            }
            save()
            lift(160, 0f)
        }
    }

    swing = swing@{
        val s = scene() ?: return@swing
        if (swinging || settingUp) { queued = true; return@swing }
        swinging = true
        scope.launch {
            // Drawn back easing out, then falling onto the wood ever faster.
            if (still) {
                axe.animateTo(0f, tween(120))
            } else {
                axe.animateTo(Wood.WIND_UP, tween(113, easing = Wood.easeOut))
                axe.animateTo(0f, tween(157, easing = Wood.fall))
            }
            blow(s)
        }
    }

    // ALMA_DEV_FIREWOOD=swing: one blow a little after it opens, for a
    // still; =loop: a blow every second, for a recording.
    LaunchedEffect(Unit) {
        val dev = DevFlags.env("ALMA_DEV_FIREWOOD") ?: return@LaunchedEffect
        if (!dev.contains("swing") && !dev.contains("loop")) return@LaunchedEffect
        delay(1500)
        do { swing(); delay(1000) } while (dev.contains("loop"))
    }

    val paint = remember { Paint(Paint.FILTER_BITMAP_FLAG or Paint.ANTI_ALIAS_FLAG) }
    val crackPaint = remember {
        Paint(Paint.ANTI_ALIAS_FLAG).apply {
            style = Paint.Style.STROKE
            color = android.graphics.Color.argb(0.85f, 0.16f, 0.10f, 0.06f)
            strokeJoin = Paint.Join.ROUND
            strokeCap = Paint.Cap.ROUND
        }
    }
    val shadowPaint = remember {
        Paint(Paint.ANTI_ALIAS_FLAG).apply {
            shader = RadialGradient(0f, 0f, 1f, android.graphics.Color.argb(0.5f, 0f, 0f, 0f), android.graphics.Color.argb(0f, 0f, 0f, 0f), Shader.TileMode.CLAMP)
        }
    }
    val fill = remember { Paint(Paint.ANTI_ALIAS_FLAG) }

    Canvas(
        modifier
            .onSizeChanged { size = it }
            .semantics { contentDescription = "Firewood"; onClick { swing(); true } }
            .pointerInput(Unit) { detectTapGestures { swing() } },
    ) {
        frame
        val s = scene() ?: return@Canvas
        val c = drawContext.canvas.nativeCanvas
        // The yard, filling the frame.
        FirewoodArt.yard?.let { y ->
            val k = max(s.w / y.width, s.h / y.height)
            val dw = y.width * k; val dh = y.height * k
            c.drawBitmap(y, null, RectF((s.w - dw) / 2, (s.h - dh) / 2, (s.w + dw) / 2, (s.h + dh) / 2), paint)
        }
        c.drawColor(android.graphics.Color.argb(if (dark) 0.5f else 0.08f, 0f, 0f, 0f))
        fun shadow(r: RectF, alpha: Float) {
            if (alpha <= 0) return
            c.save()
            c.translate(r.centerX(), r.centerY())
            c.scale(r.width() / 2, r.height() / 2)
            shadowPaint.alpha = (alpha * 255).toInt()
            c.drawCircle(0f, 0f, 1f, shadowPaint)
            c.restore()
        }
        shadow(s.stumpShadow, 1f)
        FirewoodArt.stump?.let { c.drawBitmap(it, null, s.stump, paint) }
        if (logShadow) shadow(s.logShadow, logAlpha.value)
        val la = logAlpha.value
        if (la > 0) FirewoodArt.logs[shown]?.let { img ->
            c.save()
            c.translate(0f, logDy.value)
            paint.alpha = (la * 255).toInt()
            c.drawBitmap(img, null, s.logRect, paint)
            paint.alpha = 255
            // The split running down from the top, longer with each blow.
            val need = Wood.toughness[shown]
            if (shown == log && hits in 1 until need) {
                val w = s.logRect.width(); val h = s.logRect.height()
                val reach = h * (0.12f + 0.5f * hits / need)
                val g = SeededRandom((log * 31 + split * 7 + 1).toLong())
                val path = android.graphics.Path()
                var y = h * 0.12f
                path.moveTo(s.logRect.left + w / 2, s.logRect.top + y)
                while (y < reach) {
                    y += h * 0.035f
                    val x = w / 2 + (g.next().toFloat() - 0.5f) * w * 0.05f
                    path.lineTo(s.logRect.left + x, s.logRect.top + min(y, reach))
                }
                crackPaint.strokeWidth = 1.6f * density
                c.drawPath(path, crackPaint)
            }
            c.restore()
        }
        // Halves and splinters, under the axe.
        for (p in pieces) {
            c.save()
            c.translate(p.x, p.y)
            c.rotate(Math.toDegrees(p.angle.toDouble()).toFloat())
            val a = (p.alpha.coerceIn(0f, 1f) * 255).toInt()
            if (p.image != null) {
                paint.alpha = a
                c.drawBitmap(p.image, null, RectF(-p.ax * p.pw, -p.ay * p.ph, (1 - p.ax) * p.pw, (1 - p.ay) * p.ph), paint)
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
            c.save()
            c.translate(s.axeX, s.axeY)
            c.rotate(Math.toDegrees(axe.value.toDouble()).toFloat())
            c.drawBitmap(img, Rect(0, 0, img.width, img.height), RectF(-Wood.GRIP_X * s.aw, -Wood.GRIP_Y * s.ah, (1 - Wood.GRIP_X) * s.aw, (1 - Wood.GRIP_Y) * s.ah), paint)
            c.restore()
        }
    }
}
