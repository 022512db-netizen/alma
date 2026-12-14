import { describe, expect, it } from 'vitest';
import { ALMA_SERVICE_TIER_HEADER, applyServiceTierHint, withServiceTierOverride } from './network-hints';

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

describe('withServiceTierOverride', () => {
    it('overrides x-alma-service-tier on doStream and doGenerate when fastMode is toggled mid-turn', async () => {
        const seen: Array<Record<string, string | undefined>> = [];
        const model = {
            modelId: 'gpt-5.4',
            provider: 'openai',
            async doStream(opts: { headers?: Record<string, string | undefined> }) {
                seen.push(opts.headers ?? {});
                return 'stream-ok';
            },
            async doGenerate(opts: { headers?: Record<string, string | undefined> }) {
                seen.push(opts.headers ?? {});
                return 'gen-ok';
            },
        };
        const offModel = withServiceTierOverride(model, ['priority'], false);
        expect(offModel.modelId).toBe('gpt-5.4');
        await offModel.doStream({ headers: { 'x-session-id': 'th1', [ALMA_SERVICE_TIER_HEADER]: 'priority' } });
        await offModel.doGenerate({ headers: { 'x-session-id': 'th1', [ALMA_SERVICE_TIER_HEADER]: 'priority' } });
        expect(seen).toEqual([
            { 'x-session-id': 'th1', [ALMA_SERVICE_TIER_HEADER]: 'default' },
            { 'x-session-id': 'th1', [ALMA_SERVICE_TIER_HEADER]: 'default' },
        ]);

        const onModel = withServiceTierOverride(model, ['priority'], true);
        await onModel.doStream({ headers: { 'x-session-id': 'th1' } });
        expect(seen[2]).toEqual({ 'x-session-id': 'th1', [ALMA_SERVICE_TIER_HEADER]: 'priority' });

        // Unsupported model: returns original model unchanged.
        expect(withServiceTierOverride(model, [], false)).toBe(model);
    });
});
