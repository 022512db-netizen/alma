import { app } from 'electron';
import { spawn } from 'node:child_process';
import { existsSync, mkdirSync, writeFileSync } from 'node:fs';
import path from 'node:path';

/**
 * Synthesises a small "ka-cha" mechanical-shutter WAV once at startup and
 * plays it instantly the moment the user presses the Appshots hotkey —
 * no daemon round-trip, no Web Audio context init, no
 * waiting-for-overlay-window. The user perception is "press → click sound",
 * which is what we want.
 *
 * The WAV itself: two exponentially-decayed noise bursts, the second one
 * passed through a single-pole IIR low-pass to make the body 'thunk' sound
 * darker than the opening 'tick'. 16-bit mono PCM, 22050Hz, ~200ms — fits
 * in a few KB on disk.
 *
 * Falls back silently on non-darwin or if afplay is missing.
 */

let cachedPath: string | null = null;

function shutterWavPath(): string {
    // v2 forces regeneration on existing installs — the v1 noise-burst
    // synth sounded harsh and unrefined.
    return path.join(app.getPath('userData'), 'appshot-shutter-v2.wav');
}

function synthesiseShutterWav(): Buffer {
    // 44.1kHz so the high-end sparkle partials (>11kHz of v1's 22050)
    // actually render. Mono is fine — perceived spatial cue here is
    // attack timing, not stereo width.
    const SR = 44100;
    const totalMs = 280;
    const n = Math.floor((SR * totalMs) / 1000);
    const samples = new Float32Array(n);

    // (A) Metallic "tk" click: high-passed noise, very short envelope.
    // 1st-order high-pass IIR, ~2kHz cutoff so we keep the bright air
    // and drop the muddy low rumble that made v1 sound like static.
    let hpfX = 0;
    let hpfY = 0;
    const hpfA = 0.92;

    // (B) Bell-tail partials — additive synthesis of an A-major-ish ting.
    // Frequencies are slightly inharmonic to feel like a real struck
    // metal body rather than a pure synth tone. Each partial has its
    // own exp decay (higher partials fade faster — physical bell).
    const partials = [
        { freq: 880.0, decay: 11, amp: 0.34 }, // A5 — fundamental, sustains
        { freq: 1320.5, decay: 17, amp: 0.22 }, // E6 — perfect 5th
        { freq: 1761.2, decay: 22, amp: 0.16 }, // A6 — octave
        { freq: 2637.4, decay: 30, amp: 0.1 }, // E7 — sparkle
        { freq: 4434.1, decay: 50, amp: 0.05 }, // shimmer, brief
    ];

    // Brief bell attack ramp so the click dominates the first ~1ms.
    const bellAttackSamples = Math.floor((SR * 1.5) / 1000);

    for (let i = 0; i < n; i++) {
        const t = i / SR;
        let s = 0;

        // (A) Click — 10ms of high-passed noise with sharp Hann attack
        if (t < 0.01) {
            const noise = Math.random() * 2 - 1;
            const hpf = hpfA * (hpfY + noise - hpfX);
            hpfX = noise;
            hpfY = hpf;
            const attack = t < 0.0005 ? t / 0.0005 : 1;
            const env = Math.exp(-t * 260);
            s += hpf * attack * env * 0.55;
        }

        // (B) Bell tail — fades in over 1.5ms then decays per-partial
        const bellGate = i < bellAttackSamples ? i / bellAttackSamples : 1;
        for (const p of partials) {
            const env = Math.exp(-t * p.decay);
            s += Math.sin(2 * Math.PI * p.freq * t) * p.amp * env * bellGate;
        }

        // (C) Soft low body — adds weight under the bell so it doesn't
        // feel thin. 220Hz (A3) sub-octave, decays in 80ms.
        if (t < 0.08) {
            const env = Math.exp(-t * 35);
            s += Math.sin(2 * Math.PI * 220 * t) * 0.08 * env;
        }

        // tanh soft-clip — warmth without harsh sample-level clipping.
        s = Math.tanh(s * 0.9) * 0.85;

        samples[i] = s;
    }

    // Tail fade-out (last 12ms) to kill any DC pop on playback end.
    const fadeOut = Math.floor(SR * 0.012);
    for (let i = 0; i < fadeOut; i++) {
        const idx = n - 1 - i;
        if (idx < 0) break;
        samples[idx] *= i / fadeOut;
    }

    // PCM 16-bit mono WAV: 44-byte header + samples.
    const buf = Buffer.alloc(44 + n * 2);
    buf.write('RIFF', 0);
    buf.writeUInt32LE(36 + n * 2, 4);
    buf.write('WAVE', 8);
    buf.write('fmt ', 12);
    buf.writeUInt32LE(16, 16); // PCM chunk size
    buf.writeUInt16LE(1, 20); // PCM format
    buf.writeUInt16LE(1, 22); // mono
    buf.writeUInt32LE(SR, 24);
    buf.writeUInt32LE(SR * 2, 28); // byte rate (SR * channels * bytes-per-sample)
    buf.writeUInt16LE(2, 32); // block align
    buf.writeUInt16LE(16, 34); // bits per sample
    buf.write('data', 36);
    buf.writeUInt32LE(n * 2, 40);

    for (let i = 0; i < n; i++) {
        // Scale [-1,1] → int16 with a slight headroom to avoid clipping.
        const v = Math.max(-1, Math.min(1, samples[i] * 0.9));
        buf.writeInt16LE(Math.round(v * 32760), 44 + i * 2);
    }
    return buf;
}

/**
 * Ensure the cached WAV is on disk. Called at app start so the first hotkey
 * press doesn't pay the synthesis cost.
 */
export function prewarmShutterSound(): void {
    if (process.platform !== 'darwin') return;
    try {
        const p = shutterWavPath();
        if (!existsSync(p)) {
            mkdirSync(path.dirname(p), { recursive: true });
            writeFileSync(p, synthesiseShutterWav());
        }
        cachedPath = p;
    } catch (err) {
        process.stderr.write(`[appshot-sound] prewarm failed: ${String(err)}\n`);
    }
}

/**
 * Play the shutter — fire-and-forget, sub-millisecond return. Spawns
 * `afplay` (always present on macOS) detached so we don't keep a handle
 * to the audio process.
 */
export function playShutterNow(): void {
    if (process.platform !== 'darwin') return;
    if (!cachedPath) prewarmShutterSound();
    if (!cachedPath) return;
    try {
        const child = spawn('/usr/bin/afplay', ['-v', '0.7', cachedPath], {
            stdio: 'ignore',
            detached: true,
        });
        child.on('error', () => {
            /* afplay missing — silent */
        });
        child.unref();
    } catch {
        /* tolerate */
    }
}
