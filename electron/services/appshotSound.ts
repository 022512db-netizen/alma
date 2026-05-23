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
    return path.join(app.getPath('userData'), 'appshot-shutter.wav');
}

function synthesiseShutterWav(): Buffer {
    const SR = 22050;
    const totalMs = 200;
    const n = Math.floor((SR * totalMs) / 1000);
    const samples = new Float32Array(n);

    // Burst 1 — bright opening "tick" (0…40ms).
    const burst1Decay = 80; // higher = faster decay
    // Burst 2 — body "thunk" (60ms…180ms), white noise low-passed for depth.
    const burst2Start = 0.06;
    const burst2Decay = 24;

    // Single-pole low-pass IIR for burst 2 ('darker' noise).
    // y[n] = (1 - a) * x[n] + a * y[n-1]; higher a = darker.
    const lpfA = 0.78;
    let lpfState = 0;

    for (let i = 0; i < n; i++) {
        const t = i / SR;
        let s = 0;

        // Bright burst at t=0
        if (t < 0.045) {
            const env = Math.exp(-t * burst1Decay);
            s += (Math.random() * 2 - 1) * env * 0.9;
        }

        // Body burst at t=60ms, low-passed
        if (t >= burst2Start && t < burst2Start + 0.14) {
            const dt = t - burst2Start;
            const env = Math.exp(-dt * burst2Decay);
            const rawNoise = Math.random() * 2 - 1;
            lpfState = (1 - lpfA) * rawNoise + lpfA * lpfState;
            s += lpfState * env * 0.6;
        }

        // Soft clip
        if (s > 1) s = 1;
        else if (s < -1) s = -1;

        samples[i] = s;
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
