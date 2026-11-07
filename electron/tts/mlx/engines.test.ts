import { describe, expect, it } from 'vitest';
import { effectiveEngineSetting, engineOverride, isSpeechEngineId, MLX_ENGINES, mlxSupported, preferredEngine } from './engines';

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

describe('ALMA_TTS_ENGINE', () => {
    const env = (v?: string) => (v === undefined ? {} : { ALMA_TTS_ENGINE: v }) as unknown as NodeJS.ProcessEnv;

    it('pins an engine over the setting', () => {
        expect(engineOverride(env('sherpa'))).toBe('sherpa');
        expect(engineOverride(env(' CosyVoice3 '))).toBe('cosyvoice3');
        expect(preferredEngine(effectiveEngineSetting('cosyvoice2', env('sherpa')), 'darwin', 'arm64')).toBe('sherpa');
        expect(preferredEngine(effectiveEngineSetting('sherpa', env('cosyvoice3')), 'darwin', 'arm64')).toBe('cosyvoice3');
    });

    it('auto means the default, whatever the setting says', () => {
        expect(engineOverride(env('auto'))).toBe('auto');
        expect(preferredEngine(effectiveEngineSetting('sherpa', env('auto')), 'darwin', 'arm64')).toBe('cosyvoice2');
    });

    it('unset, empty or unknown values leave the setting in charge', () => {
        for (const v of [undefined, '', 'fish']) {
            expect(engineOverride(env(v))).toBeNull();
            expect(effectiveEngineSetting('cosyvoice3', env(v))).toBe('cosyvoice3');
        }
    });

    it('cannot force MLX where it cannot run', () => {
        expect(preferredEngine(effectiveEngineSetting(undefined, env('cosyvoice2')), 'win32', 'x64')).toBe('sherpa');
    });
});

describe('MLX_ENGINES', () => {
    it('gives whole-byte sizes: download_repos.py parses the size as an int', () => {
        for (const spec of Object.values(MLX_ENGINES)) expect(Number.isInteger(spec.approxBytes)).toBe(true);
    });
});
