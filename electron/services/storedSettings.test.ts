import { describe, expect, it } from 'vitest';
import { parseStoredSettings } from './storedSettings';

describe('stored settings row boundary', () => {
    it('preserves configured proxy, TTS and approval flags from the JSON row', () => {
        const value = {
            network: { proxy: { enabled: true, type: 'http', host: '127.0.0.1', port: 8080 } },
            tts: { provider: 'openai', apiKey: 'fixture-only', voiceId: 'nova' },
            computerUseStrictApproval: true,
            computerUseActionLogging: false,
        };
        expect(parseStoredSettings({ settingsData: JSON.stringify(value) })).toEqual(value);
    });

    it('uses defaults only when no settings row exists', () => {
        expect(parseStoredSettings(undefined)).toEqual({});
    });

    it.each(['null', '[]', 'false', '42', '"text"', '{invalid'])('rejects invalid settings %s instead of silently ignoring configuration', settingsData => {
        expect(() => parseStoredSettings({ settingsData })).toThrow();
    });
});
