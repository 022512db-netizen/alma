import { describe, expect, it } from 'vitest';

import { mergeUnprefixedCapabilities, type ModelCapabilities } from './model-capabilities';

const google: ModelCapabilities = { reasoning: true, functionCalling: true, jsonMode: true, contextWindow: 1_048_576, pricing: { input: 2 } };
const gateway: ModelCapabilities = { reasoning: false, functionCalling: true, jsonMode: false, contextWindow: 1_000_000 };

describe('mergeUnprefixedCapabilities', () => {
    it('lets the vendor listing win no matter the feed order', () => {
        expect(mergeUnprefixedCapabilities(google, 'google', gateway, '302ai')).toBe(google);
        expect(mergeUnprefixedCapabilities(gateway, '302ai', google, 'google')).toBe(google);
    });

    it('unions gateway listings so one under-reporting reseller cannot hide reasoning', () => {
        const merged = mergeUnprefixedCapabilities({ ...gateway, reasoning: true, contextWindow: 200_000 }, 'helicone', gateway, '302ai');
        expect(merged).toMatchObject({ reasoning: true, functionCalling: true, jsonMode: false, contextWindow: 1_000_000 });
    });

    it('takes the first listing when nothing is known yet', () => {
        expect(mergeUnprefixedCapabilities(undefined, undefined, gateway, '302ai')).toBe(gateway);
    });
});
