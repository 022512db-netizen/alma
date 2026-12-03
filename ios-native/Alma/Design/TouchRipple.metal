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
// A touch (TouchRipples.Table): the slope table's samples and their spacing.
constant int kTableWidth = 768;
constant float kTableStep = 480.0 / 768.0;
constant float kDropBend = 2.0;      // pt the text moves per unit of a touch's slope
constant float kDropShift = 1.2;     // pt, the most a touch's rings move it
constant float kDropLight = 0.35;    // how much a ring's slope catches the light
constant float3 kLight = float3(-0.5, -0.7, 1.0);   // from the upper left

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
static Water water(float2 p, device const float *wake, int count, float4 box, float4 head, float2 heading) {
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

/// The slope of the water at `p` from the touches (x, y, strength, 0 each)
/// and their rows of the slope table (`profiles`): a gradient, pointing
/// uphill.
static float2 dropTilt(float2 p, device const float *drops, int dropCount, device const float *profiles, int profileCount) {
    float2 tilt = float2(0.0);
    for (int i = 0; i + 3 < dropCount; i += 4) {
        int base = (i / 4) * kTableWidth;
        if (base + kTableWidth > profileCount) break;
        float2 away = p - float2(drops[i], drops[i + 1]);
        float r = length(away);
        float x = r / kTableStep;
        if (x >= float(kTableWidth - 1)) continue;
        int j = int(x);
        float s = mix(profiles[base + j], profiles[base + j + 1], x - float(j));
        tilt += drops[i + 2] * s * (away / max(r, 0.5));
    }
    return tilt;
}

/// Text seen through the water: it bends with the swell of the wake as a
/// whole and only a little with each crest. `origin` is this view's top
/// left in global space.
[[ stitchable ]] half4 touchRipple(float2 position, SwiftUI::Layer layer, float2 origin,
                                   device const float *wake, int count, float4 box, float4 head, float2 heading,
                                   device const float *drops, int dropCount,
                                   device const float *profiles, int profileCount) {
    Water w = water(position + origin, wake, count, box, head, heading);
    float2 shift = -(w.swell * kSwell + w.slope * kRipple);
    float len = length(shift);
    if (len > kShift) shift *= kShift / len;
    // Through a touch's rings, as through a lens: gently, never tearing a word.
    float2 bend = -kDropBend * dropTilt(position + origin, drops, dropCount, profiles, profileCount);
    float bl = length(bend);
    if (bl > 1e-4) {
        shift += bend * (kDropShift * tanh(bl / kDropShift) / bl);
        len = length(shift);
        if (len > kShift) shift *= kShift / len;
    }
    return layer.sample(position + shift);
}

/// The water itself over the page: a crest lightens what is under it a
/// touch and a trough darkens it, as light gathers under a wave; still
/// water is clear.
[[ stitchable ]] half4 touchRippleShade(float2 position, half4 color, float2 origin,
                                        device const float *wake, int count, float4 box, float4 head, float2 heading,
                                        device const float *drops, int dropCount,
                                        device const float *profiles, int profileCount) {
    float h = clamp(water(position + origin, wake, count, box, head, heading).h, -1.0, 1.0);
    // A touch's rings catch the light where they face it and shade where
    // they turn away, as real ripples under a lamp do.
    float2 tilt = dropTilt(position + origin, drops, dropCount, profiles, profileCount);
    float3 l = normalize(kLight);
    float lit = ((-dot(tilt, l.xy) + l.z) * rsqrt(1.0 + dot(tilt, tilt)) - l.z) * kDropLight;
    float s = clamp(kShade * h + lit, -1.0, 1.0);
    half a = half(abs(s));
    return s < 0.0 ? half4(0.0, 0.0, 0.0, a) : half4(a, a, a, a);
}
