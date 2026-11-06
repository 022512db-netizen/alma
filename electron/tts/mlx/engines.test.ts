import { describe, expect, it } from 'vitest';
import { isSpeechEngineId, mlxSupported, preferredEngine } from './engines';

describe('preferredEngine', () => {
    it('defaults to CosyVoice 2 on Apple Silicon', () => {
        expect(preferredEngine(undefined, 'darwin', 'arm64')).toBe('cosyvoice2');
        expect(preferredEngine('bogus', 'darwin', 'arm64')).toBe('cosyvoice2');
    });

    it('honours the setting on Apple Silicon', () => {
        expect(preferredEngine('cosyvoice3', 'darwin', 'arm64')).toBe('cosyvoice3');
        expect(preferredEngine('qwen3', 'darwin', 'arm64')).toBe('qwen3');
        expect(preferredEngine('sherpa', 'darwin', 'arm64')).toBe('sherpa');
    });

    it('is always sherpa where MLX cannot run', () => {
        for (const [p, a] of [
            ['darwin', 'x64'],
            ['win32', 'x64'],
            ['linux', 'arm64'],
        ]) {
            expect(mlxSupported(p, a)).toBe(false);
            expect(preferredEngine('cosyvoice2', p, a)).toBe('sherpa');
        }
    });

    it('knows its ids', () => {
        expect(isSpeechEngineId('cosyvoice2')).toBe(true);
        expect(isSpeechEngineId('fish')).toBe(false);
    });
});
