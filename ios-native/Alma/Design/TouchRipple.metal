#include <metal_stdlib>
#include <SwiftUI/SwiftUI_Metal.h>
using namespace metal;

// Keep in step with TouchRipples in TouchRipple.swift (and TouchRipple.kt).
constant float kWave = 14.0;         // pt between crests
constant float kShift = 3.0;         // pt, the most the text moves (maxSampleOffset)
constant float kSwell = 4.0;         // pt the text moves per unit of the swell's slope
constant float kRipple = 0.8;        // pt the text moves per unit of a crest's slope
constant float kShade = 0.15;        // how much a crest lightens and a trough darkens
constant float kBlend = 4.0;         // pt over which two fronts cross-fade

struct Water {
    float h;        // height, -1...1
    float2 slope;   // of the crests
    float2 swell;   // of the crests' envelope only: what bends the text
};

/// Signed distance from `p` to the discs swept from `a` (radius `ra`) to `b`
/// (radius `rb`), which way it grows (`grad`), how far from a to b the
/// strength there is taken (`t`), the radius of the front there (`rad`), and
/// how much of the wake's arm is there (`side`): 1 along the sides the discs
/// sweep out, fading to 0 round their ends. The arms are the wake; the round
/// ends would be rings.
static float sweep(float2 p, float2 a, float2 b, float ra, float rb, thread float2 &grad, thread float &t, thread float &rad,
                   thread float &side) {
    float2 ba = b - a, pa = p - a, pb = p - b;
    float l2 = dot(ba, ba);
    float rr = ra - rb;
    float a2 = l2 - rr * rr;
    if (l2 < 1e-6 || a2 < 1e-6) {
        // A point, or one disc inside the other: the bigger one is the
        // shape, all of it round end; the arms go on from the next stretch.
        float na = length(pa), nb = length(pb);
        float2 u = l2 < 1e-6 ? float2(0.0) : ba * rsqrt(l2);
        bool first = na - ra < nb - rb;
        grad = first ? pa / max(na, 1e-4) : pb / max(nb, 1e-4);
        rad = first ? ra : rb;
        float along = dot(grad, u);
        t = clamp(0.5 + 0.5 * along, 0.0, 1.0);
        side = 0.0;
        return first ? na - ra : nb - rb;
    }
    float l = sqrt(l2);
    float2 u = ba / l;
    float along = dot(pa, u);
    float2 perp = pa - u * along;
    float pl = length(perp);
    float c = sqrt(a2) / l, s = rr / l;
    float2 normal = c * (perp / max(pl, 1e-4)) + s * u;   // of the side on p's side
    float foot = along - pl * s / c;   // where the side's normal through p meets the axis
    if (foot <= 0.0 || foot >= l) {
        bool first = foot <= 0.0;
        float2 q = first ? pa : pb;
        float n = length(q);
        grad = q / max(n, 1e-4);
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

/// The water at `p` (global space). The finger's path is a list of points,
/// x, y, the radius its ring has grown to, its strength (stored as
/// -1 - strength where a new stroke starts). Every point sends out a ring, and the rings of a path,
/// swept from point to point, make the wake: a V behind the finger whose
/// two arms carry a few crests, born at the back and running out to the
/// front. Only the arms: the rings' round ends, behind where the finger
/// went in and ahead of where it is or lifted, stay still, so nothing ever
/// shows as a ring. `box` bounds the wake.
static Water water(float2 p, device const float *wake, int count, float4 box) {
    Water w = { 0.0, float2(0.0), float2(0.0) };
    if (!(all(p >= box.xy) && all(p <= box.zw))) return w;
    float k = 2.0 * M_PI_F / kWave;
    float m = 1e9, sum = 0.0;
    float2 prev = float2(0.0);
    float prevR = 0.0, prevA = 0.0;
    for (int i = 0; i + 3 < count; i += 4) {
        float2 b = float2(wake[i], wake[i + 1]);
        float rb = wake[i + 2], ab = wake[i + 3];
        bool linked = ab >= 0.0;
        ab = linked ? ab : -ab - 1.0;
        float2 a = linked ? prev : b;
        float ra = linked ? prevR : rb, aa = linked ? prevA : ab;
        prev = b; prevR = rb; prevA = ab;
        if (length(p - 0.5 * (a + b)) > 0.5 * length(b - a) + max(ra, rb) + 2.0 * kWave) continue;
        float2 g;
        float t, r, side;
        float d = sweep(p, a, b, ra, rb, g, t, r, side);
        if (d > 2.0 * kWave || d > m + 6.0 * kBlend) continue;
        float amp = mix(aa, ab, t) * side;
        // A few crests just inside the front, fewer outside it; wider as
        // the ring grows.
        float u = d + 0.5 * kWave;
        float width = u > 0.0 ? 0.4 * kWave : 1.3 * kWave * (1.0 + r / 80.0);
        float env = exp(-u * u / (2.0 * width * width));
        float denv = env * (-u / (width * width));
        float phase = k * (d - r);
        float c = cos(phase), sn = sin(phase);
        // Where two fronts meet (a bend), their crests cross-fade.
        if (d < m) {
            float f = exp((d - m) / kBlend);
            w.h *= f; w.slope *= f; w.swell *= f; sum *= f;
            m = d;
        }
        float wt = exp(-(d - m) / kBlend);
        w.h += wt * amp * env * c;
        w.slope += wt * amp * (denv * c - env * k * sn) / k * g;
        w.swell += wt * amp * denv * g;
        sum += wt;
    }
    if (sum > 0.0) { w.h /= sum; w.slope /= sum; w.swell /= sum; }
    return w;
}

/// Text seen through the water: it bends with the swell of the wake as a
/// whole and only a little with each crest. `origin` is this view's top
/// left in global space.
[[ stitchable ]] half4 touchRipple(float2 position, SwiftUI::Layer layer, float2 origin,
                                   device const float *wake, int count, float4 box) {
    Water w = water(position + origin, wake, count, box);
    float2 shift = -(w.swell * kSwell + w.slope * kRipple);
    float len = length(shift);
    if (len > kShift) shift *= kShift / len;
    return layer.sample(position + shift);
}

/// The water itself over the page: a crest lightens what is under it a
/// touch and a trough darkens it, as light gathers under a wave; still
/// water is clear.
[[ stitchable ]] half4 touchRippleShade(float2 position, half4 color, float2 origin,
                                        device const float *wake, int count, float4 box) {
    float h = clamp(water(position + origin, wake, count, box).h, -1.0, 1.0);
    half a = half(kShade * abs(h));
    return h < 0.0 ? half4(0.0, 0.0, 0.0, a) : half4(a, a, a, a);
}
