package me.yetone.alma.design

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapShader
import android.graphics.RenderEffect
import android.graphics.RuntimeShader
import android.graphics.Shader
import android.os.Build
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.asComposeRenderEffect
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import me.yetone.alma.R
import java.nio.ByteBuffer
import kotlin.math.exp
import kotlin.math.hypot
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow
import kotlin.math.sqrt

/**
 * The wake a finger leaves as it slides over the chat, as on iOS
 * (TouchRipple.swift): the list lies under a thin sheet of water and the
 * finger drags through it. Every few dp of its path sends out a ring; swept
 * from point to point the rings make a V behind the finger, its arms
 * carrying a few crests that are born at the back and run out to the front,
 * and once the finger lifts the V rounds into rings that spread and settle.
 * A ring rides with the finger itself, leaning the way it goes, so the water
 * answers where the finger is, not where it was. The shader works it all out
 * per pixel from the path: the rows bend with the swell of the wake, little
 * with each crest, and the crests shade the page faintly. The finger is only
 * watched (never consumed), so the scroll is exactly as it was.
 *
 * A fingertip that touches the list without sliding (a tap, or a hold) dips
 * into still water instead, and the water answers as real water does: the
 * dent springs back and sends out a train of rings, short quick ripples
 * running ahead of longer, slower swells, so the train widens and the middle
 * calms as it goes. That is the exact linear solution for water (gravity and
 * surface tension, damped by viscosity), worked out ahead of time into a
 * table of the surface's slope by distance and age (res/raw/
 * touch_ripple_table.bin, the same as iOS's); the rows bend through each
 * ring, and each ring catches the light on one side and shades on the
 * other. Needs Android 13's RuntimeShader; before that, and with Reduce
 * Motion, none of it.
 */
@Stable
internal class TouchRipples {
    private class Point(
        val x: Float,
        val y: Float,
        val born: Long,
        /** dp/s its ring spreads: a third of the finger's speed, which opens
         *  the V to the angle of a real wake. */
        val spread: Float,
        val strength: Float,
        var linked: Boolean,
    )

    private class Drop(val x: Float, val y: Float, val born: Long, val strength: Float)

    private val path = ArrayList<Point>()
    private val dropList = ArrayList<Drop>()
    /** Where the finger is (dp), while it is down. */
    private var finger: Offset? = null
    /** dp/s. */
    private var velocity = Offset.Zero
    private var collar = 0f
    private var lastNanos = 0L

    /** The shader's uniforms, refreshed on every [frame]. */
    val wake = FloatArray(SLOTS * 4)
    var count = 0
        private set
    val box = FloatArray(4)
    val head = FloatArray(4)
    val heading = FloatArray(2)
    /** x, y, strength, row of the slope table, per touch. */
    val drops = FloatArray(MAX_DROPS * 4)
    var dropCount = 0
        private set

    /** Bumped whenever the water changes; the layer redraws on it. */
    var frame by mutableIntStateOf(0)
    /** Bumped when the finger stirs still water, to start the clock again. */
    var wakes by mutableIntStateOf(0)
    var moving = false
        private set

    fun down(at: Offset) {
        finger = at
        velocity = Offset.Zero
        // The touch itself: a small ring where the finger went in.
        path += Point(at.x, at.y, System.nanoTime(), 60f, 0.4f, false)
        trim()
        start()
        publish()
    }

    fun slide(to: Offset, v: Offset) {
        if (finger == null) return down(to)
        finger = to
        velocity = v
        val now = System.nanoTime()
        val last = path.lastOrNull()
        if (last != null && now - last.born >= INTERVAL_NANOS) {
            val gone = hypot(to.x - last.x, to.y - last.y)
            if (gone >= SPACING) {
                path += point(to, now, gone / ((now - last.born) / 1e9f), linked = true)
                trim()
            }
        }
        start()
        publish()
    }

    fun lift(at: Offset?) {
        val f = finger ?: return
        val end = at ?: f
        // Where the finger left the water, so the V closes there and rounds out.
        val now = System.nanoTime()
        val speed = path.lastOrNull()?.let { hypot(end.x - it.x, end.y - it.y) / max(0.008f, (now - it.born) / 1e9f) }
        path += point(end, now, speed ?: 0f, linked = path.isNotEmpty())
        trim()
        finger = null
        publish()
    }

    /** A fingertip dips into the water at [at] (dp). */
    fun touch(at: Offset) {
        dropList += Drop(at.x, at.y, System.nanoTime(), 1f)
        while (dropList.size > MAX_DROPS) dropList.removeAt(0)
        start()
        publish()
    }

    /** A point of the path, its ring as strong and as quick as the finger
     *  was getting there ([speed], dp/s). */
    private fun point(at: Offset, now: Long, speed: Float, linked: Boolean): Point {
        return Point(at.x, at.y, now, min(500f, max(40f, speed / 3f)), strength(speed), linked)
    }

    private fun trim() {
        while (path.size > MAX_POINTS) path.removeAt(0)
        path.firstOrNull()?.linked = false
    }

    private fun start() {
        if (!moving) { moving = true; lastNanos = 0L; wakes++ }
    }

    /** One display frame. */
    fun tick() {
        val now = System.nanoTime()
        val dt = if (lastNanos == 0L) 1f / 120 else min(0.05f, (now - lastNanos) / 1e9f)
        lastNanos = now
        // The finger's ring comes in quickly and leaves a little slower.
        val speed = hypot(velocity.x, velocity.y)
        val target = if (finger == null) 0f else 0.25f + 0.75f * min(1f, speed / 600f)
        val rate = if (target > collar) 12f else 7f
        collar += (target - collar) * (1f - exp(-rate * dt))
        path.removeAll { (now - it.born) / 1e9f >= LIFE }
        dropList.removeAll { (now - it.born) / 1e9f >= DROP_LIFE }
        trim()
        if (finger == null && path.isEmpty() && dropList.isEmpty() && collar < 0.01f) calm() else publish()
    }

    private fun publish() {
        val now = System.nanoTime()
        var n = 0
        var loX = Float.MAX_VALUE; var loY = Float.MAX_VALUE
        var hiX = -Float.MAX_VALUE; var hiY = -Float.MAX_VALUE
        fun add(x: Float, y: Float, r: Float, a: Float, linked: Boolean) {
            if (n >= SLOTS) return
            wake[n * 4] = x; wake[n * 4 + 1] = y; wake[n * 4 + 2] = r
            wake[n * 4 + 3] = if (linked) a else -1f - a
            n++
            val reach = r + 2 * WAVE + 1
            loX = min(loX, x - reach); loY = min(loY, y - reach)
            hiX = max(hiX, x + reach); hiY = max(hiY, y + reach)
        }
        for (p in path) {
            val age = max(0f, (now - p.born) / 1e9f)
            val r = p.spread * age
            val fade = 1f - smoothstep(LIFE * 0.6f, LIFE, age)
            add(p.x, p.y, r, p.strength * exp(-DECAY * age) / sqrt(1f + r / 30f) * fade, p.linked)
        }
        head.fill(0f); heading.fill(0f)
        val f = finger
        if (f != null) {
            // Where the finger will be when this frame shows.
            var lx = velocity.x * LEAD; var ly = velocity.y * LEAD
            val l = hypot(lx, ly)
            if (l > 24f) { lx *= 24f / l; ly *= 24f / l }
            val x = f.x + lx; val y = f.y + ly
            val speed = hypot(velocity.x, velocity.y)
            add(x, y, 0f, strength(speed), path.isNotEmpty())
            head[0] = x; head[1] = y; head[2] = collar
            if (speed > 1f) {
                val lean = 0.6f * min(1f, speed / 800f) / speed
                heading[0] = velocity.x * lean; heading[1] = velocity.y * lean
            }
        } else if (collar > 0.01f) {
            path.lastOrNull()?.let { head[0] = it.x; head[1] = it.y; head[2] = collar }
        }
        if (head[2] > 0f) {
            val reach = COLLAR + 3 * COLLAR_WIDTH + 1
            loX = min(loX, head[0] - reach); loY = min(loY, head[1] - reach)
            hiX = max(hiX, head[0] + reach); hiY = max(hiY, head[1] + reach)
        }
        count = n
        var m = 0
        for (d in dropList) {
            val age = max(0f, (now - d.born) / 1e9f)
            drops[m * 4] = d.x; drops[m * 4 + 1] = d.y; drops[m * 4 + 2] = d.strength
            drops[m * 4 + 3] = min(TABLE_ROWS - 1f, kotlin.math.round(age * TABLE_FPS))
            m++
            // The quickest ripples run out at about 700 dp/s.
            val reach = min(TABLE_REACH, 40f + 720f * age)
            loX = min(loX, d.x - reach); loY = min(loY, d.y - reach)
            hiX = max(hiX, d.x + reach); hiY = max(hiY, d.y + reach)
        }
        dropCount = m
        if (n == 0 && m == 0) { loX = 1f; loY = 1f; hiX = 0f; hiY = 0f }
        box[0] = loX; box[1] = loY; box[2] = hiX; box[3] = hiY
        frame++
    }

    private fun calm() {
        path.clear()
        dropList.clear()
        collar = 0f
        count = 0
        dropCount = 0
        head.fill(0f)
        moving = false
        frame++
    }

    companion object {
        // Keep in step with TouchRipple.swift and TouchRipple.metal.
        const val WAVE = 14f              // dp between crests
        const val LIFE = 1.1f             // s a point of the path lasts
        const val DECAY = 2.2f            // how fast a ring dies away, per second
        const val COLLAR = 26f            // dp from the finger to the ring that rides with it
        const val COLLAR_WIDTH = 7f
        const val SPACING = 12f           // dp between points of the path, at least
        const val INTERVAL_NANOS = 25_000_000L  // and s/40 between them
        const val LEAD = 0.012f           // s the finger's ring leads the pointer by
        const val MAX_POINTS = 48
        const val SLOTS = MAX_POINTS + 1  // the path, and the finger
        const val DROP_LIFE = 1.2f        // s a touch's rings last
        const val MAX_DROPS = 6
        const val HOLD_MILLIS = 150L      // a finger held still this long has touched the water
        // The slope table: TABLE_WIDTH samples a row out to TABLE_REACH dp,
        // TABLE_FPS rows a second; sign × sqrt(|slope| / 2) as a byte + 128.
        const val TABLE_WIDTH = 768
        const val TABLE_ROWS = 288
        const val TABLE_REACH = 480f
        const val TABLE_FPS = 240f

        private var table: Bitmap? = null

        /** The slope table as an alpha-only bitmap: alpha is never colour-managed. */
        fun table(context: Context): Bitmap? = table ?: runCatching {
            val bytes = context.resources.openRawResource(R.raw.touch_ripple_table).use { it.readBytes() }
            require(bytes.size == TABLE_WIDTH * TABLE_ROWS)
            Bitmap.createBitmap(TABLE_WIDTH, TABLE_ROWS, Bitmap.Config.ALPHA_8).apply {
                copyPixelsFromBuffer(ByteBuffer.wrap(bytes))
            }
        }.getOrNull()?.also { table = it }

        private fun strength(speed: Float) = min(1f, speed / 700f).pow(0.6f)

        private fun smoothstep(a: Float, b: Float, x: Float): Float {
            val t = min(1f, max(0f, (x - a) / (b - a)))
            return t * t * (3 - 2 * t)
        }

        internal const val SHADER = """
            uniform shader content;
            uniform float4 wake[49];
            uniform int count;
            uniform float4 box;
            uniform float4 head;
            uniform float2 heading;
            uniform float4 drops[6];
            uniform int dropCount;
            uniform shader table;
            uniform float density;

            const float WAVE = 14.0;
            const float SHIFT = 3.0;
            const float SWELL = 4.0;
            const float RIPPLE = 0.8;
            const float SHADE = 0.15;
            const float COLLAR = 26.0;
            const float COLLAR_WIDTH = 7.0;
            const float BLEND = 4.0;
            const float TABLE_STEP = 480.0 / 768.0;  // dp between the table's samples
            const float DROP_BEND = 2.0;   // dp the rows move per unit of a touch's slope
            const float DROP_SHIFT = 1.2;  // dp, the most a touch's rings move them
            const float DROP_LIGHT = 0.35; // how much a ring's slope catches the light
            const float3 LIGHT = float3(-0.5, -0.7, 1.0);  // from the upper left

            float tanh1(float x) { float e = exp(-2.0 * x); return (1.0 - e) / (1.0 + e); }

            // Signed distance from p to the discs swept from a (radius ra) to
            // b (radius rb), which way it grows, and how far from a to b the
            // nearest disc sits.
            float sweep(float2 p, float2 a, float2 b, float ra, float rb, out float2 grad, out float t) {
                float2 ba = b - a;
                float2 pa = p - a;
                float2 pb = p - b;
                float l2 = dot(ba, ba);
                float rr = ra - rb;
                float a2 = l2 - rr * rr;
                float na = length(pa);
                float nb = length(pb);
                if (l2 < 1e-6 || a2 < 1e-6) {
                    if (na - ra < nb - rb) { grad = pa / max(na, 1e-4); t = 0.0; return na - ra; }
                    grad = pb / max(nb, 1e-4); t = 1.0; return nb - rb;
                }
                float l = sqrt(l2);
                float2 u = ba / l;
                float along = dot(pa, u);
                float2 perp = pa - u * along;
                float pl = length(perp);
                float c = sqrt(a2) / l;
                float s = rr / l;
                float foot = along - pl * s / c;
                if (foot <= 0.0) { grad = pa / max(na, 1e-4); t = 0.0; return na - ra; }
                if (foot >= l) { grad = pb / max(nb, 1e-4); t = 1.0; return nb - rb; }
                grad = c * (perp / max(pl, 1e-4)) + s * u;
                t = foot / l;
                return pl * c + along * s - ra;
            }

            half4 main(float2 position) {
                float2 p = position / density;
                float h = 0.0;
                float2 slope = float2(0.0);
                float2 swell = float2(0.0);
                float k = 6.2831853 / WAVE;
                if (p.x >= box.x && p.y >= box.y && p.x <= box.z && p.y <= box.w) {
                    float m = 1e9;
                    float sum = 0.0;
                    float4 prev = float4(0.0);
                    for (int i = 0; i < 49; i++) {
                        if (i >= count) break;
                        float4 v = wake[i];
                        bool linked = v.w >= 0.0;
                        float ab = linked ? v.w : -v.w - 1.0;
                        float2 b = v.xy;
                        float2 a = linked ? prev.xy : b;
                        float ra = linked ? prev.z : v.z;
                        float aa = linked ? prev.w : ab;
                        prev = float4(v.xyz, ab);
                        if (length(p - 0.5 * (a + b)) > 0.5 * length(b - a) + max(ra, v.z) + 2.0 * WAVE) continue;
                        float2 g;
                        float t;
                        float d = sweep(p, a, b, ra, v.z, g, t);
                        if (d > 2.0 * WAVE || d > m + 6.0 * BLEND) continue;
                        float amp = mix(aa, ab, t);
                        float r = mix(ra, v.z, t);
                        // A few crests just inside the front, fewer outside
                        // it; wider as the ring grows.
                        float u = d + 0.5 * WAVE;
                        float width = u > 0.0 ? 0.4 * WAVE : 1.3 * WAVE * (1.0 + r / 80.0);
                        float env = exp(-u * u / (2.0 * width * width));
                        float denv = env * (-u / (width * width));
                        float phase = k * (d - r);
                        float cs = cos(phase);
                        float sn = sin(phase);
                        // Where two fronts meet (a bend), their crests cross-fade.
                        if (d < m) {
                            float f = exp((d - m) / BLEND);
                            h *= f; slope *= f; swell *= f; sum *= f;
                            m = d;
                        }
                        float wt = exp(-(d - m) / BLEND);
                        h += wt * amp * env * cs;
                        slope += wt * amp * (denv * cs - env * k * sn) / k * g;
                        swell += wt * amp * denv * g;
                        sum += wt;
                    }
                    if (sum > 0.0) { h /= sum; slope /= sum; swell /= sum; }
                }
                if (head.z > 0.0) {
                    float2 away = p - head.xy;
                    float r = length(away);
                    float x = r - COLLAR;
                    if (abs(x) < 3.0 * COLLAR_WIDTH) {
                        float2 dir = away / max(r, 1e-4);
                        float amp = 0.6 * head.z * (1.0 + dot(dir, heading));
                        float env = exp(-x * x / (2.0 * COLLAR_WIDTH * COLLAR_WIDTH));
                        float dr = amp * env * (-x / (COLLAR_WIDTH * COLLAR_WIDTH));
                        h += amp * env;
                        slope += dr / k * dir;
                        swell += dr * dir;
                    }
                }
                // A touch: the slope of its rings, from the table's row for
                // their age.
                float2 tilt = float2(0.0);
                for (int i = 0; i < 6; i++) {
                    if (i >= dropCount) break;
                    float4 dr = drops[i];
                    float2 away = p - dr.xy;
                    float r = length(away);
                    float x = r / TABLE_STEP;
                    if (x >= 767.0) continue;
                    float v = (float(table.eval(float2(x + 0.5, dr.w + 0.5)).a) * 255.0 - 128.0) / 127.0;
                    tilt += dr.z * (v * abs(v) * 2.0) * (away / max(r, 0.5));
                }
                // The rows bend with the swell as a whole, little with each crest.
                float2 shift = -(swell * SWELL + slope * RIPPLE) * density;
                float len = length(shift);
                float most = SHIFT * density;
                if (len > most) shift *= most / len;
                // Through a touch's rings, as through a lens: gently, never
                // tearing a word.
                float2 bend = -DROP_BEND * tilt;
                float bl = length(bend);
                if (bl > 1e-4) {
                    shift += bend * (DROP_SHIFT * tanh1(bl / DROP_SHIFT) / bl) * density;
                    len = length(shift);
                    if (len > most) shift *= most / len;
                }
                // Read at a pixel's centre, so still water leaves every row
                // exactly as crisp as it was.
                half4 color = content.eval(floor(position) + 0.5 + shift);
                // A crest lightens what is under it a touch and a trough
                // darkens it, as light gathers under a wave.
                // A touch's rings catch the light where they face it and
                // shade where they turn away.
                float3 l = normalize(LIGHT);
                float lit = ((-dot(tilt, l.xy) + l.z) / sqrt(1.0 + dot(tilt, tilt)) - l.z) * DROP_LIGHT;
                float hh = clamp(SHADE * clamp(h, -1.0, 1.0) + lit, -1.0, 1.0);
                half a = half(abs(hh));
                half4 tint = hh < 0.0 ? half4(0.0, 0.0, 0.0, 1.0) : half4(1.0, 1.0, 1.0, 1.0);
                return color * (1.0 - a) + tint * a;
            }
        """
    }
}

/** The chat's list: a finger sliding over it leaves a wake in the water over its rows. */
fun Modifier.touchRipple(): Modifier = composed {
    if (Build.VERSION.SDK_INT < 33 || LocalReduceMotion.current) return@composed this
    val density = LocalDensity.current.density
    val ripples = remember { TouchRipples() }
    val context = LocalContext.current
    val shader = remember {
        RuntimeShader(TouchRipples.SHADER).apply {
            val table = TouchRipples.table(context) ?: Bitmap.createBitmap(1, 1, Bitmap.Config.ALPHA_8)
            setInputBuffer("table", BitmapShader(table, Shader.TileMode.CLAMP, Shader.TileMode.CLAMP).apply {
                filterMode = BitmapShader.FILTER_MODE_LINEAR
            })
        }
    }
    LaunchedEffect(ripples.wakes) {
        while (ripples.moving) withFrameNanos { ripples.tick() }
    }
    this
        .pointerInput(Unit) {
            awaitEachGesture {
                // Watched on the way in and never consumed: the list's own
                // scroll sees every event as before.
                val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
                var sliding = false
                var last: Offset? = null
                // The finger's velocity (px/s), smoothed over the last few
                // events; read here rather than by a VelocityTracker, which
                // takes a pause between events for a stop.
                var v = Offset.Zero
                var prev = down.position
                var prevAt = down.uptimeMillis
                // A touch that does not slide dips into the water: once it
                // has held still a moment, or as it lifts from a tap.
                var touched = false
                try {
                    while (true) {
                        val event = if (sliding || touched) awaitPointerEvent(PointerEventPass.Initial) else {
                            val left = TouchRipples.HOLD_MILLIS - (android.os.SystemClock.uptimeMillis() - down.uptimeMillis)
                            withTimeoutOrNull(max(1L, left)) { awaitPointerEvent(PointerEventPass.Initial) }
                        }
                        if (event == null) {
                            touched = true
                            ripples.touch(down.position / density)
                            continue
                        }
                        if (event.changes.size > 1) { touched = true }
                        val change = event.changes.firstOrNull { it.id == down.id } ?: break
                        val p = change.position
                        last = p / density
                        val dt = (change.uptimeMillis - prevAt) / 1000f
                        if (dt > 0f) {
                            v = v * 0.4f + (p - prev) / dt * 0.6f
                            prev = p; prevAt = change.uptimeMillis
                        }
                        if (!sliding) {
                            // The wake starts once it slides.
                            if (hypot(p.x - down.position.x, p.y - down.position.y) < viewConfiguration.touchSlop) {
                                if (!change.pressed) {
                                    if (!touched) ripples.touch(down.position / density)
                                    break
                                }
                                continue
                            }
                            sliding = true
                            ripples.down(down.position / density)
                        }
                        if (!change.pressed) break
                        ripples.slide(p / density, v / density)
                    }
                } finally {
                    ripples.lift(last)
                }
            }
        }
        .graphicsLayer {
            ripples.frame
            renderEffect = if (ripples.moving) {
                shader.setFloatUniform("wake", ripples.wake)
                shader.setIntUniform("count", ripples.count)
                shader.setFloatUniform("box", ripples.box)
                shader.setFloatUniform("head", ripples.head)
                shader.setFloatUniform("heading", ripples.heading)
                shader.setFloatUniform("drops", ripples.drops)
                shader.setIntUniform("dropCount", ripples.dropCount)
                shader.setFloatUniform("density", density)
                RenderEffect.createRuntimeShaderEffect(shader, "content").asComposeRenderEffect()
            } else {
                null
            }
        }
}
