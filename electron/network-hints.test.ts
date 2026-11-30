import { describe, expect, it } from 'vitest';
import { ALMA_SERVICE_TIER_HEADER, applyServiceTierHint } from './network-hints';

describe('applyServiceTierHint', () => {
    it('puts priority on the body and takes the hint off', () => {
        const h = new Headers({ [ALMA_SERVICE_TIER_HEADER]: 'priority', 'content-type': 'application/json' });
        const body = applyServiceTierHint(h, JSON.stringify({ model: 'auto/gpt-6.2-astra', stream: true }));
        expect(JSON.parse(body as string)).toEqual({ model: 'auto/gpt-6.2-astra', stream: true, service_tier: 'priority' });
        expect(h.has(ALMA_SERVICE_TIER_HEADER)).toBe(false);
    });
    it('sends default as no tier, and keeps a tier the body has', () => {
        const h = new Headers({ [ALMA_SERVICE_TIER_HEADER]: 'default' });
        const raw = JSON.stringify({ model: 'm' });
        expect(applyServiceTierHint(h, raw)).toBe(raw);
        expect(h.has(ALMA_SERVICE_TIER_HEADER)).toBe(false);
        const own = JSON.stringify({ model: 'm', service_tier: 'flex' });
        expect(applyServiceTierHint(new Headers({ [ALMA_SERVICE_TIER_HEADER]: 'priority' }), own)).toBe(own);
    });
    it('leaves a request without the hint alone', () => {
        const raw = JSON.stringify({ model: 'm' });
        expect(applyServiceTierHint(new Headers(), raw)).toBe(raw);
    });
});
