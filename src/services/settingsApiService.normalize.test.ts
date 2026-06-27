import { describe, it, expect } from 'vitest';
import { settingsApiService } from '@/services/settingsApiService';

// Verifies the v0.0.843 fix (commit 18a9b9d3): a corrupted settings value that
// should be a primitive but is an object must be coerced to its canonical type
// before reaching the renderer, so it can never crash a settings tab with
// React error #31 ("Objects are not valid as a React child").
describe('settingsApiService.applyDefaultsAndNormalize — corruption hardening (#31)', () => {
    it('coerces a scalar field stored as an object back to its default (the #31 trigger)', () => {
        const corrupt = { chat: { temperature: { foo: 1, bar: 2 } } } as never;
        const out = settingsApiService.applyDefaultsAndNormalize(corrupt);
        expect(typeof out.chat.temperature).toBe('number');
        expect(out.chat.temperature).toBe(0.7);
    });

    it('coerces a nested scalar (autoCompact.threshold) stored as an object', () => {
        const corrupt = { chat: { autoCompact: { threshold: { x: 1 } } } } as never;
        const out = settingsApiService.applyDefaultsAndNormalize(corrupt);
        expect(typeof out.chat.autoCompact.threshold).toBe('number');
        expect(out.chat.autoCompact.threshold).toBe(80);
    });

    it('keeps the default object when an object field is stored as a primitive (soundEffects as string)', () => {
        const corrupt = { chat: { soundEffects: 'broken' } } as never;
        const out = settingsApiService.applyDefaultsAndNormalize(corrupt);
        expect(typeof out.chat.soundEffects).toBe('object');
        expect(out.chat.soundEffects).not.toBeNull();
        expect(typeof out.chat.soundEffects.enabled).toBe('boolean');
    });

    it('preserves legitimate overrides', () => {
        const ok = { chat: { temperature: 1.2, autoCompact: { threshold: 50 } } } as never;
        const out = settingsApiService.applyDefaultsAndNormalize(ok);
        expect(out.chat.temperature).toBe(1.2);
        expect(out.chat.autoCompact.threshold).toBe(50);
    });

    it('does not throw on a fully corrupt payload', () => {
        const corrupt = { chat: { temperature: {}, maxTokens: {}, soundEffects: 5, autoCompact: 'x' } } as never;
        expect(() => settingsApiService.applyDefaultsAndNormalize(corrupt)).not.toThrow();
    });
});
