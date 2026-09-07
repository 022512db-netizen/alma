import { describe, it, expect } from 'vitest';
import { AUTO_COMPACT_DEFAULTS, resolveAutoCompactSettings } from './autoCompactDefaults';

describe('resolveAutoCompactSettings', () => {
    it('enables compaction when settings have never been written', () => {
        // The headless/eval regression: no renderer has ever saved settings, so
        // the server read `undefined` and silently ran with compaction off.
        expect(resolveAutoCompactSettings(null)).toEqual(AUTO_COMPACT_DEFAULTS);
        expect(resolveAutoCompactSettings(undefined).enabled).toBe(true);
        expect(resolveAutoCompactSettings({}).enabled).toBe(true);
        expect(resolveAutoCompactSettings({ chat: {} }).enabled).toBe(true);
    });

    it('preserves an explicit opt-out', () => {
        expect(resolveAutoCompactSettings({ chat: { autoCompact: { enabled: false } } }).enabled).toBe(false);
    });

    it('fills in only the absent fields', () => {
        const resolved = resolveAutoCompactSettings({ chat: { autoCompact: { threshold: 60 } } });
        expect(resolved).toEqual({
            enabled: true,
            threshold: 60,
            keepRecentMessages: AUTO_COMPACT_DEFAULTS.keepRecentMessages,
            summaryModel: undefined,
        });
    });

    it('ignores corrupt values instead of propagating them', () => {
        const resolved = resolveAutoCompactSettings({
            chat: { autoCompact: { enabled: 'yes', threshold: { x: 1 }, keepRecentMessages: null, summaryModel: 7 } },
        });
        expect(resolved).toEqual({ ...AUTO_COMPACT_DEFAULTS, summaryModel: undefined });
    });

    it('treats a non-object autoCompact as absent', () => {
        expect(resolveAutoCompactSettings({ chat: { autoCompact: 'x' } })).toEqual(AUTO_COMPACT_DEFAULTS);
    });
});
