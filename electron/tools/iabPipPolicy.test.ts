import { describe, expect, it } from 'vitest';
import { isBrowserAutoPipEnabled } from './iabPipPolicy';

describe('isBrowserAutoPipEnabled', () => {
    it('defaults to enabled when neither setting is configured', () => {
        expect(isBrowserAutoPipEnabled(undefined)).toBe(true);
        expect(isBrowserAutoPipEnabled(null)).toBe(true);
        expect(isBrowserAutoPipEnabled({})).toBe(true);
    });

    it('disables browser auto-PiP when computerUsePipEnabled is false and chat.browserAutoPip is unset', () => {
        expect(isBrowserAutoPipEnabled({ computerUsePipEnabled: false })).toBe(false);
        expect(isBrowserAutoPipEnabled({ computerUsePipEnabled: false, chat: {} })).toBe(false);
    });

    it('honors explicit chat.browserAutoPip over computerUsePipEnabled', () => {
        expect(isBrowserAutoPipEnabled({ computerUsePipEnabled: true, chat: { browserAutoPip: false } })).toBe(false);
        expect(isBrowserAutoPipEnabled({ computerUsePipEnabled: false, chat: { browserAutoPip: true } })).toBe(true);
        expect(isBrowserAutoPipEnabled({ chat: { browserAutoPip: false } })).toBe(false);
    });

    it('keeps enabled when computerUsePipEnabled is true or non-false and browserAutoPip is unset', () => {
        expect(isBrowserAutoPipEnabled({ computerUsePipEnabled: true })).toBe(true);
        expect(isBrowserAutoPipEnabled({ computerUsePipEnabled: 0 })).toBe(true);
    });
});
