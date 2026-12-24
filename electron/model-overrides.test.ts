import { describe, expect, it, vi } from 'vitest';
import { withModelExtraBody, withModelHeaders } from './model-overrides';

describe('model overrides', () => {
    it("spreads the model's headers over the provider's", () => {
        expect(withModelHeaders('{"X-B":"model"}', { 'X-A': 'prov', 'X-B': 'prov' })).toEqual({ 'X-A': 'prov', 'X-B': 'model' });
        expect(withModelHeaders(null, undefined)).toBeUndefined();
    });

    it("merges the model's extra body into a JSON body", async () => {
        const next = vi.fn(async () => new Response('ok'));
        const f = withModelExtraBody('{"enable_thinking":false,"a":2}', next as unknown as typeof fetch);
        await f('http://x.invalid', { method: 'POST', body: '{"model":"m","a":1}' });
        await f('http://x.invalid', { method: 'POST', body: 'not json' });
        const bodies = next.mock.calls.map(c => (c as unknown as [string, RequestInit])[1].body);
        expect(bodies).toEqual(['{"model":"m","a":2,"enable_thinking":false}', 'not json']);
    });

    it('leaves the fetch alone without one', () => {
        const next = (async () => new Response('ok')) as typeof fetch;
        expect(withModelExtraBody('', next)).toBe(next);
        const err = vi.spyOn(console, 'error').mockImplementation(() => {});
        expect(withModelExtraBody('{broken', next)).toBe(next);
        err.mockRestore();
    });
});
