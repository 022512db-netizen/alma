#include <metal_stdlib>
#include <SwiftUI/SwiftUI_Metal.h>
using namespace metal;

// Keep in step with TouchRipples in TouchRipple.swift (and TouchRipple.kt).
constant float kWave = 14.0;         // pt between crests
constant float kShift = 3.0;         // pt, the most the text moves (maxSampleOffset)
constant float kSwell = 4.0;         // pt the text moves per unit of the swell's slope
constant float kRipple = 0.8;        // pt the text moves per unit of a crest's slope
constant float kShade = 0.15;        // how much a crest lightens and a trough darkens
constant float kCollar = 26.0;       // pt from the finger to the ring that rides with it
constant float kCollarWidth = 7.0;   // pt, that ring's width
constant float kBlend = 4.0;         // pt over which two fronts cross-fade
constant float kDropSize = 3.0;      // pt, the fingertip's dent as the water feels it
constant float kDropSpeed = 280.0;   // pt/s a touch's rings travel at
constant float kDropLife = 1.6;      // s
constant float kDropFade = 1.0;      // how fast they die away, per second
constant float kDropDrag = 2.5;      // pt²/s: the water's drag on short waves

struct Water {
    float h;        // height, -1...1
    float2 slope;   // of the crests
    float2 swell;   // of the crests' envelope only: what bends the text
};

/// Signed distance from `p` to the discs swept from `a` (radius `ra`) to `b`
/// (radius `rb`), which way it grows (`grad`), and how far from a to b the
/// nearest disc sits (`t`).
static float sweep(float2 p, float2 a, float2 b, float ra, float rb, thread float2 &grad, thread float &t) {
    float2 ba = b - a, pa = p - a, pb = p - b;
    float l2 = dot(ba, ba);
    float rr = ra - rb;
    float a2 = l2 - rr * rr;
    if (l2 < 1e-6 || a2 < 1e-6) {
        // A point, or one disc inside the other: the bigger one is the shape.
        float na = length(pa), nb = length(pb);
        if (na - ra < nb - rb) { grad = pa / max(na, 1e-4); t = 0.0; return na - ra; }
        grad = pb / max(nb, 1e-4); t = 1.0; return nb - rb;
    }
    float l = sqrt(l2);
    float2 u = ba / l;
    float along = dot(pa, u);
    float2 perp = pa - u * along;
    float pl = length(perp);
    float c = sqrt(a2) / l, s = rr / l;
    float foot = along - pl * s / c;   // where the side's normal through p meets the axis
    if (foot <= 0.0) { float n = length(pa); grad = pa / max(n, 1e-4); t = 0.0; return n - ra; }
    if (foot >= l) { float n = length(pb); grad = pb / max(n, 1e-4); t = 1.0; return n - rb; }
    grad = c * (perp / max(pl, 1e-4)) + s * u;
    t = foot / l;
    return pl * c + along * s - ra;
}

/// The water at `p` (global space). The finger's path is a list of points,
/// x, y, the radius its ring has grown to, its strength (negative, less
/// one, where a new stroke starts). Every point sends out a ring, and the
/// rings of a path, swept from point to point, make the wake: a V behind the
/// finger whose arms carry a few crests, born at the back and running out
/// to the front, which rounds into rings once the finger lifts. `head` is
/// the finger (x, y, strength): a ring riding with it, leaning the way it
/// goes (`heading`). `box` bounds the wake.
static Water water(float2 p, device const float *wake, int count, float4 box, float4 head, float2 heading,
                   device const float *drops, int dropCount) {
    Water w = { 0.0, float2(0.0), float2(0.0) };
    float k = 2.0 * M_PI_F / kWave;
    if (all(p >= box.xy) && all(p <= box.zw)) {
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
            float t;
            float d = sweep(p, a, b, ra, rb, g, t);
            if (d > 2.0 * kWave || d > m + 6.0 * kBlend) continue;
            float amp = mix(aa, ab, t), r = mix(ra, rb, t);
            // A few crests just inside the front, fewer outside it; wider
            // as the ring grows.
            float u = d + 0.5 * kWave;
            float width = u > 0.0 ? 0.4 * kWave : 1.3 * kWave * (1.0 + r / 80.0);
            float env = exp(-u * u / (2.0 * width * width));
            float denv = env * (-u / (width * width));
            float phase = k * (d - r);
            float c = cos(phase), s = sin(phase);
            // Where two fronts meet (a bend), their crests cross-fade.
            if (d < m) {
                float f = exp((d - m) / kBlend);
                w.h *= f; w.slope *= f; w.swell *= f; sum *= f;
                m = d;
            }
            float wt = exp(-(d - m) / kBlend);
            w.h += wt * amp * env * c;
            w.slope += wt * amp * (denv * c - env * k * s) / k * g;
            w.swell += wt * amp * denv * g;
            sum += wt;
        }
        if (sum > 0.0) { w.h /= sum; w.slope /= sum; w.swell /= sum; }
    }
    // A touch: the rings a fingertip sends out where it dips into still
    // water (the Cauchy-Poisson packet). Long low waves run out in front,
    // short ones trail behind, and each crest is born at the back of the
    // group and runs through it to the front, so the group widens and gains
    // rings as it goes. Short waves die first. x, y, age (s), strength.
    for (int i = 0; i + 3 < dropCount; i += 4) {
        float t = drops[i + 2];
        if (t <= 0.0 || t >= kDropLife) continue;
        float2 away = p - float2(drops[i], drops[i + 1]);
        float r = max(length(away), 0.5);
        float q = kDropSpeed * t / r;
        float kap = q * q;                       // the local wavenumber, in units of 1/kDropSize
        if (kap < 0.08 || kap > 9.0) continue;
        float kl = kap / kDropSize;               // 1/pt
        float theta = kap * r / kDropSize;
        float env = kap * kap * exp(1.0 - kap * kap);   // peaks where kap = 1
        float fade = drops[i + 3] * exp(-kDropFade * t) * (1.0 - smoothstep(kDropLife * 0.7, kDropLife, t))
            * exp(-kDropDrag * kl * kl * t) * rsqrt(1.0 + r / 60.0);
        float c = cos(theta), s = sin(theta);
        float2 dir = away / r;
        float denv = env * (-(4.0 - 4.0 * kap * kap) / r);   // d env / dr
        w.h += fade * env * c;
        w.slope += fade * (denv * c + env * kl * s) / k * dir;
        w.swell += fade * denv * dir;
    }
    if (head.z > 0.0) {
        float2 away = p - head.xy;
        float r = length(away);
        float x = r - kCollar;
        if (abs(x) < 3.0 * kCollarWidth) {
            float2 dir = away / max(r, 1e-4);
            float amp = 0.6 * head.z * (1.0 + dot(dir, heading));
            float env = exp(-x * x / (2.0 * kCollarWidth * kCollarWidth));
            float dr = amp * env * (-x / (kCollarWidth * kCollarWidth));
            w.h += amp * env;
            w.slope += dr / k * dir;
            w.swell += dr * dir;
        }
    }
    return w;
}

/// Text seen through the water: it bends with the swell of the wake as a
/// whole and only a little with each crest. `origin` is this view's top
/// left in global space.
[[ stitchable ]] half4 touchRipple(float2 position, SwiftUI::Layer layer, float2 origin,
                                   device const float *wake, int count, float4 box, float4 head, float2 heading,
                                   device const float *drops, int dropCount) {
    Water w = water(position + origin, wake, count, box, head, heading, drops, dropCount);
    float2 shift = -(w.swell * kSwell + w.slope * kRipple);
    float len = length(shift);
    if (len > kShift) shift *= kShift / len;
    return layer.sample(position + shift);
}

/// The water itself over the page: a crest lightens what is under it a
/// touch and a trough darkens it, as light gathers under a wave; still
/// water is clear.
[[ stitchable ]] half4 touchRippleShade(float2 position, half4 color, float2 origin,
                                        device const float *wake, int count, float4 box, float4 head, float2 heading,
                                        device const float *drops, int dropCount) {
    float h = clamp(water(position + origin, wake, count, box, head, heading, drops, dropCount).h, -1.0, 1.0);
    half a = half(kShade * abs(h));
    return h < 0.0 ? half4(0.0, 0.0, 0.0, a) : half4(a, a, a, a);
}
