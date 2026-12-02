#include <metal_stdlib>
#include <SwiftUI/SwiftUI_Metal.h>
using namespace metal;

// Keep in step with TouchRipples in TouchRipple.swift.
constant float kLife = 1.5;       // s a drop's rings run
constant float kSpeed = 190.0;    // pt/s the rings spread
constant float kWave = 0.27;      // rad/pt (~23pt between crests)
constant float kAmplitude = 2.4;  // pt a full-strength crest bends the text
constant float kMaxShift = 5.0;   // pt, the effect's maxSampleOffset

/// The wake a finger leaves as it slides over the chat: each drop is a
/// short train of rings leaving where the finger passed, and every point a
/// crest crosses bends along the ring's radius, so the text under it wavers
/// like it is seen through water, then settles. `drops` is x, y (global
/// space), birth time, strength, four floats each; `origin` is this view's
/// top left in global space. The light only follows the bending, in
/// proportion to what is there (never a colour laid over the page).
[[ stitchable ]] half4 touchRipple(float2 position, SwiftUI::Layer layer, float2 origin, float time,
                                   device const float *drops, int count) {
    float2 here = position + origin;
    float2 shift = float2(0.0);
    float shade = 0.0;
    for (int i = 0; i + 3 < count; i += 4) {
        float age = time - drops[i + 2];
        if (age <= 0.0 || age >= kLife) continue;
        float2 away = here - float2(drops[i], drops[i + 1]);
        float reach = length(away);
        // The train: a few crests around the front, widening as it spreads.
        float x = reach - kSpeed * age;
        float width = 12.0 + 34.0 * age;
        float train = exp(-(x * x) / (2.0 * width * width));
        // Dies away over its life, thins as it spreads, and is still at the
        // very point the finger touched (no pinch at the centre).
        float fade = exp(-1.5 * age) * (1.0 - smoothstep(kLife * 0.6, kLife, age));
        float spread = rsqrt(1.0 + reach / 140.0);
        float calm = smoothstep(0.0, 24.0, reach);
        float e = drops[i + 3] * fade * spread * calm * train;
        float phase = x * kWave;
        shift += (away / max(reach, 0.5)) * (kAmplitude * e * sin(phase));
        shade += e * cos(phase);
    }
    float len = length(shift);
    if (len > kMaxShift) shift *= kMaxShift / len;
    half4 color = layer.sample(position + shift);
    color.rgb *= half(1.0 + 0.06 * clamp(shade, -1.0, 1.0));
    return color;
}
