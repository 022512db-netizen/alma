import { describe, expect, it } from 'vitest';
import { applyGatewayModelHints } from './gateway-model-hints';

describe('applyGatewayModelHints', () => {
    it('takes magpie-style reasoning levels and limits from the gateway', () => {
        const caps = applyGatewayModelHints(
            { streaming: true, functionCalling: true },
            {
                id: 'deepseek-v4-pro',
                reasoning: true,
                supported_reasoning_levels: [{ effort: 'high' }, { effort: 'low' }, { effort: 'max' }],
                context_window: 1_000_000,
                max_output_tokens: 64_000,
            }
        );
        expect(caps).toMatchObject({ reasoning: true, reasoningLevels: ['low', 'high', 'max'], contextWindow: 1_000_000, maxOutputTokens: 64_000 });
    });

    it('accepts plain string levels, dropping ones the composer does not know', () => {
        const caps = applyGatewayModelHints({}, { id: 'x', supported_reasoning_levels: ['minimal', 'low', 'medium', 'ultra', 'none'] });
        expect(caps.reasoning).toBe(true);
        expect(caps.reasoningLevels).toEqual(['low', 'medium']);
    });

    it('a missing or false hint never takes a capability away', () => {
        const base = { reasoning: true, contextWindow: 128_000 };
        expect(applyGatewayModelHints(base, { id: 'x', reasoning: false, supported_reasoning_levels: [] })).toEqual(base);
        expect(applyGatewayModelHints(base, { id: 'x' })).toEqual(base);
        expect(applyGatewayModelHints({}, { id: 'x', reasoning: false })).toEqual({});
    });

    it('reads supports_reasoning and context_length', () => {
        expect(applyGatewayModelHints({}, { id: 'x', supports_reasoning: true, context_length: 200_000 })).toEqual({ reasoning: true, contextWindow: 200_000 });
    });

    it('takes a gateway\'s service tiers, as ids or Codex-style objects (Fast)', () => {
        expect(applyGatewayModelHints({}, { id: 'auto/gpt-6.2-astra', service_tiers: [{ id: 'priority', name: 'Fast' }, 'priority', 'flex'] })).toEqual({
            serviceTiers: ['priority', 'flex'],
        });
        expect(applyGatewayModelHints({}, { id: 'x', service_tiers: [] })).toEqual({});
    });
});
