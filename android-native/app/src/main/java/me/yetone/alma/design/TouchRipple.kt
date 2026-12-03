package me.yetone.alma.design

import android.graphics.RenderEffect
import android.graphics.RuntimeShader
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
import androidx.compose.ui.platform.LocalDensity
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
 * carrying a few crests that are born at the back and run out to the front.
 * The V starts from nothing where the finger went in and closes to nothing
 * where it lifts, and once it lifts the arms spread on and settle: no ring
 * anywhere, not at the touch, not around the finger, not after it. Its tip
 * is led to where the finger will be, so the water answers where the finger
 * is, not where it was. The shader works it all out
 * per pixel from the path: the rows bend with the swell of the wake, little
 * with each crest, and the crests shade the page faintly. The finger is only
 * watched (never consumed), so the scroll is exactly as it was. Needs
 * Android 13's RuntimeShader; before that, and with Reduce Motion, none of it.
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
        var strength: Float,
        var linked: Boolean,
    )

    private val path = ArrayList<Point>()
    /** Where the finger is (dp), while it is down. */
    private var finger: Offset? = null
    /** dp/s. */
    private var velocity = Offset.Zero
    /** When the finger lifted (ns), while the wake settles. */
    private var lifted = 0L
    private var lastNanos = 0L

    /** The shader's uniforms, refreshed on every [frame]. */
    val wake = FloatArray(SLOTS * 4)
    var count = 0
        private set
    val box = FloatArray(4)

    /** Bumped whenever the water changes; the layer redraws on it. */
    var frame by mutableIntStateOf(0)
    /** Bumped when the finger stirs still water, to start the clock again. */
    var wakes by mutableIntStateOf(0)
    var moving = false
        private set

    fun down(at: Offset) {
        finger = at
        velocity = Offset.Zero
        lifted = 0L
        // Where the finger went in: the V starts here from nothing, so the
        // touch itself sends out no ring.
        path += Point(at.x, at.y, System.nanoTime(), 40f, 0f, false)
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
        // Where the finger left the water: the V closes to nothing there, so
        // its front never rounds into a ring, and the rest settles.
        val now = System.nanoTime()
        val speed = path.lastOrNull()?.let { hypot(end.x - it.x, end.y - it.y) / max(0.008f, (now - it.born) / 1e9f) }
        path += point(end, now, speed ?: 0f, linked = path.isNotEmpty()).also { it.strength = 0f }
        trim()
        finger = null
        lifted = now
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
        lastNanos = now
        path.removeAll { (now - it.born) / 1e9f >= LIFE }
        trim()
        val settled = lifted != 0L && (now - lifted) / 1e9f * SETTLE > 5f
        if (finger == null && (path.isEmpty() || settled)) calm() else publish()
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
        val calming = if (lifted == 0L) 1f else exp(-SETTLE * (now - lifted) / 1e9f)
        for (p in path) {
            val age = max(0f, (now - p.born) / 1e9f)
            val r = p.spread * age
            val fade = 1f - smoothstep(LIFE * 0.6f, LIFE, age)
            add(p.x, p.y, r, p.strength * exp(-DECAY * age) / sqrt(1f + r / 30f) * fade * calming, p.linked)
        }
        val f = finger
        if (f != null) {
            // Where the finger will be when this frame shows.
            var lx = velocity.x * LEAD; var ly = velocity.y * LEAD
            val l = hypot(lx, ly)
            if (l > 24f) { lx *= 24f / l; ly *= 24f / l }
            val x = f.x + lx; val y = f.y + ly
            val speed = hypot(velocity.x, velocity.y)
            add(x, y, 0f, strength(speed), path.isNotEmpty())
        }
        count = n
        if (n == 0) { loX = 1f; loY = 1f; hiX = 0f; hiY = 0f }
        box[0] = loX; box[1] = loY; box[2] = hiX; box[3] = hiY
        frame++
    }

    private fun calm() {
        path.clear()
        lifted = 0L
        count = 0
        moving = false
        frame++
    }

    companion object {
        // Keep in step with TouchRipple.swift and TouchRipple.metal.
        const val WAVE = 14f              // dp between crests
        const val LIFE = 1.1f             // s a point of the path lasts
        const val DECAY = 2.2f            // how fast a ring dies away, per second
        const val SETTLE = 2.5f           // how fast the wake calms once the finger lifts, per second
        const val SPACING = 12f           // dp between points of the path, at least
        const val INTERVAL_NANOS = 25_000_000L  // and s/40 between them
        const val LEAD = 0.012f           // s the wake's tip leads the pointer by
        const val MAX_POINTS = 48
        const val SLOTS = MAX_POINTS + 1  // the path, and the finger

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
            uniform float density;

            const float WAVE = 14.0;
            const float SHIFT = 3.0;
            const float SWELL = 4.0;
            const float RIPPLE = 0.8;
            const float SHADE = 0.15;
            const float BLEND = 4.0;

            // Signed distance from p to the discs swept from a (radius ra) to
            // b (radius rb), which way it grows, how far from a to b the
            // strength there is taken, the radius of the front there, and how
            // much of the wake's arm is there: 1 along the sides the discs
            // sweep out, fading to 0 round their ends. The arms are the wake;
            // the round ends would be rings.
            float sweep(float2 p, float2 a, float2 b, float ra, float rb, out float2 grad, out float t, out float rad,
                        out float side) {
                float2 ba = b - a;
                float2 pa = p - a;
                float2 pb = p - b;
                float l2 = dot(ba, ba);
                float rr = ra - rb;
                float a2 = l2 - rr * rr;
                float na = length(pa);
                float nb = length(pb);
                if (l2 < 1e-6 || a2 < 1e-6) {
                    // A point, or one disc inside the other: the bigger one is
                    // the shape, all of it round end; the arms go on from the
                    // next stretch.
                    float2 dir = l2 < 1e-6 ? float2(0.0) : ba * inversesqrt(l2);
                    bool first = na - ra < nb - rb;
                    grad = first ? pa / max(na, 1e-4) : pb / max(nb, 1e-4);
                    rad = first ? ra : rb;
                    float along = dot(grad, dir);
                    t = clamp(0.5 + 0.5 * along, 0.0, 1.0);
                    side = 0.0;
                    return first ? na - ra : nb - rb;
                }
                float l = sqrt(l2);
                float2 u = ba / l;
                float along = dot(pa, u);
                float2 perp = pa - u * along;
                float pl = length(perp);
                float c = sqrt(a2) / l;
                float s = rr / l;
                float2 normal = c * (perp / max(pl, 1e-4)) + s * u;  // of the side on p's side
                float foot = along - pl * s / c;
                if (foot <= 0.0 || foot >= l) {
                    bool first = foot <= 0.0;
                    float n = first ? na : nb;
                    grad = (first ? pa : pb) / max(n, 1e-4);
                    t = first ? 0.0 : 1.0;
                    rad = first ? ra : rb;
                    // Round the end, the further from the side's normal the less.
                    side = smoothstep(0.9, 0.99, dot(grad, normal));
                    return n - rad;
                }
                grad = normal;
                t = foot / l;
                rad = mix(ra, rb, t);
                side = 1.0;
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
                        float r;
                        float side;
                        float d = sweep(p, a, b, ra, v.z, g, t, r, side);
                        if (d > 2.0 * WAVE || d > m + 6.0 * BLEND) continue;
                        float amp = mix(aa, ab, t) * side;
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
                // The rows bend with the swell as a whole, little with each crest.
                float2 shift = -(swell * SWELL + slope * RIPPLE) * density;
                float len = length(shift);
                float most = SHIFT * density;
                if (len > most) shift *= most / len;
                // Read at a pixel's centre, so still water leaves every row
                // exactly as crisp as it was.
                half4 color = content.eval(floor(position) + 0.5 + shift);
                // A crest lightens what is under it a touch and a trough
                // darkens it, as light gathers under a wave.
                float hh = clamp(h, -1.0, 1.0);
                half a = half(SHADE * abs(hh));
                half4 tint = hh < 0.0 ? half4(0.0, 0.0, 0.0, 1.0) : half4(1.0, 1.0, 1.0, 1.0);
                return color * (1.0 - a) + tint * a;
            }
        """
    }
}

/** The chat's list: a finger sliding over it leaves a wake in the water over its rows. */
fun Modifier.touchRipple(): Modifier = composed {
    if (Build.VERSION.SDK_INT < 33 || LocalReduceMotion.current || !ChatWater.on) return@composed this
    val density = LocalDensity.current.density
    val ripples = remember { TouchRipples() }
    val shader = remember { RuntimeShader(TouchRipples.SHADER) }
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
                try {
                    while (true) {
                        val event = awaitPointerEvent(PointerEventPass.Initial)
                        val change = event.changes.firstOrNull { it.id == down.id } ?: break
                        val p = change.position
                        last = p / density
                        val dt = (change.uptimeMillis - prevAt) / 1000f
                        if (dt > 0f) {
                            v = v * 0.4f + (p - prev) / dt * 0.6f
                            prev = p; prevAt = change.uptimeMillis
                        }
                        if (!sliding) {
                            // A tap leaves nothing; the wake starts once it slides.
                            if (hypot(p.x - down.position.x, p.y - down.position.y) < viewConfiguration.touchSlop) {
                                if (!change.pressed) break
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
                shader.setFloatUniform("density", density)
                RenderEffect.createRuntimeShaderEffect(shader, "content").asComposeRenderEffect()
            } else {
                null
            }
        }
}
