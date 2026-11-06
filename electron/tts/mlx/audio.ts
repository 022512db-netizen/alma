/** Joining sentence clips that may come from engines with different sample rates. */

import type { SynthResult } from './worker-client';

/** Linear resample; good enough for speech moving between 24 kHz and 44.1 kHz. */
export function resampleLinear(samples: Float32Array, from: number, to: number): Float32Array {
    if (from === to || samples.length === 0) return samples;
    const outLen = Math.max(1, Math.round((samples.length * to) / from));
    const out = new Float32Array(outLen);
    const step = from / to;
    for (let i = 0; i < outLen; i++) {
        const pos = i * step;
        const j = Math.floor(pos);
        const frac = pos - j;
        const a = samples[Math.min(j, samples.length - 1)];
        const b = samples[Math.min(j + 1, samples.length - 1)];
        out[i] = a + (b - a) * frac;
    }
    return out;
}

/** Concatenate clips at the first clip's rate, with a short pause between sentences. */
export function concatClips(clips: SynthResult[], gapMs = 150): SynthResult {
    if (clips.length === 0) return { sampleRate: 24000, samples: new Float32Array(0) };
    const sampleRate = clips[0].sampleRate;
    const gap = Math.round((sampleRate * gapMs) / 1000);
    const parts = clips.map(c => resampleLinear(c.samples, c.sampleRate, sampleRate));
    const total = parts.reduce((n, p) => n + p.length, 0) + gap * (parts.length - 1);
    const samples = new Float32Array(total);
    let at = 0;
    parts.forEach((p, i) => {
        samples.set(p, at);
        at += p.length + (i < parts.length - 1 ? gap : 0);
    });
    return { sampleRate, samples };
}
