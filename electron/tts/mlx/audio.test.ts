import { describe, expect, it } from 'vitest';
import { concatClips, resampleLinear } from './audio';
import { encodeWAV } from '../sherpa/wav';

describe('concatClips', () => {
    it('joins clips at the first clip rate with a pause between', () => {
        const a = { sampleRate: 24000, samples: new Float32Array(240).fill(0.5) };
        const b = { sampleRate: 44100, samples: new Float32Array(441).fill(-0.5) };
        const out = concatClips([a, b], 10);
        expect(out.sampleRate).toBe(24000);
        // 240 + 240 gap + 240 (resampled 441 @ 44.1k → 24k)
        expect(out.samples.length).toBe(240 + 240 + 240);
        expect(out.samples[0]).toBeCloseTo(0.5);
        expect(out.samples[300]).toBe(0);
        expect(out.samples[out.samples.length - 1]).toBeCloseTo(-0.5);
    });

    it('resample keeps duration', () => {
        expect(resampleLinear(new Float32Array(24000), 24000, 44100).length).toBe(44100);
        const same = new Float32Array(5);
        expect(resampleLinear(same, 16000, 16000)).toBe(same);
    });
});

describe('WAV the engines produce (what /api/tts/generate returns)', () => {
    it('is 16-bit mono PCM at the engine rate', () => {
        const wav = encodeWAV(new Float32Array([0, 0.5, -0.5, 1]), 24000);
        expect(wav.toString('ascii', 0, 4)).toBe('RIFF');
        expect(wav.toString('ascii', 8, 12)).toBe('WAVE');
        expect(wav.readUInt16LE(20)).toBe(1); // PCM
        expect(wav.readUInt16LE(22)).toBe(1); // mono
        expect(wav.readUInt32LE(24)).toBe(24000);
        expect(wav.readUInt32LE(28)).toBe(48000);
        expect(wav.readUInt16LE(34)).toBe(16);
        expect(wav.toString('ascii', 36, 40)).toBe('data');
        expect(wav.readUInt32LE(40)).toBe(8);
        expect(wav.length).toBe(44 + 8);
    });
});
