#!/usr/bin/env node
// Alma's notification chime: two short, near-pure sine notes rising a fifth
// (E5 → B5), gone in under half a second — light and quick, no ring-out
// (the first version was a 1.3s glass bell in a small room, and read as
// long and dated). Rendered here once to a 16-bit WAV that every client
// plays as it is, so the sound is the same everywhere:
//
//   desktop-native/internal/app/alma_chime.wav          (the card, Linux)
//   ios-native/Alma/Resources/alma-chime.wav             (APNs `sound`)
//   android-native/app/src/main/res/raw/alma_chime.wav   (channel sound)
//
// `node design-assets/notification-chime/gen.mjs` writes alma-chime.wav
// beside this script and copies it to those three places.

import { writeFileSync, copyFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const RATE = 48000;
const LENGTH = 0.45; // seconds, tail included
const n = Math.round(RATE * LENGTH);
const mix = new Float64Array(n);

// A note is a sine with a faint, quicker octave on top, so the strike has
// a little edge, then a fast exponential decay.
const PARTIALS = [
    // ratio, gain, decay time constant (s), attack (s)
    [1.0, 1.0, 0.07, 0.004],
    [2.0, 0.07, 0.03, 0.002],
];

function note(freq, at, gain, sustain) {
    const start = Math.round(at * RATE);
    for (const [ratio, g, tau, attack] of PARTIALS) {
        const f = freq * ratio;
        const t60 = tau * sustain * 7; // −60 dB, where the voice stops
        const end = Math.min(n, start + Math.round(t60 * RATE));
        for (let i = start; i < end; i++) {
            const t = (i - start) / RATE;
            const rise = t < attack ? 0.5 - 0.5 * Math.cos((Math.PI * t) / attack) : 1;
            const env = rise * Math.exp(-t / (tau * sustain));
            mix[i] += gain * g * env * Math.sin(2 * Math.PI * f * t);
        }
    }
}

note(659.26, 0.0, 0.85, 1.0); // E5
note(987.77, 0.07, 1.0, 1.3); // B5, a little longer: the resolve

// The last 60ms fade to silence, then the peak is set to −1 dBFS.
const fade = Math.round(0.06 * RATE);
for (let i = 0; i < fade; i++) mix[n - fade + i] *= 0.5 + 0.5 * Math.cos((Math.PI * i) / fade);
let peak = 0;
for (const v of mix) peak = Math.max(peak, Math.abs(v));
const scale = Math.pow(10, -1 / 20) / peak;

const data = Buffer.alloc(n * 2);
let sq = 0;
for (let i = 0; i < n; i++) {
    const v = mix[i] * scale;
    sq += v * v;
    data.writeInt16LE(Math.round(Math.max(-1, Math.min(1, v)) * 32767), i * 2);
}

const header = Buffer.alloc(44);
header.write('RIFF', 0);
header.writeUInt32LE(36 + data.length, 4);
header.write('WAVE', 8);
header.write('fmt ', 12);
header.writeUInt32LE(16, 16);
header.writeUInt16LE(1, 20); // PCM
header.writeUInt16LE(1, 22); // mono
header.writeUInt32LE(RATE, 24);
header.writeUInt32LE(RATE * 2, 28);
header.writeUInt16LE(2, 32);
header.writeUInt16LE(16, 34);
header.write('data', 36);
header.writeUInt32LE(data.length, 40);

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, '..', '..');
const wav = join(here, 'alma-chime.wav');
writeFileSync(wav, Buffer.concat([header, data]));
for (const dest of [
    'desktop-native/internal/app/alma_chime.wav',
    'ios-native/Alma/Resources/alma-chime.wav',
    'android-native/app/src/main/res/raw/alma_chime.wav',
]) {
    copyFileSync(wav, join(root, dest));
}
console.log(`alma-chime.wav: ${LENGTH}s, ${RATE} Hz mono, RMS ${(20 * Math.log10(Math.sqrt(sq / n))).toFixed(1)} dBFS`);
