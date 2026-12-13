import { describe, expect, it, vi } from 'vitest';

const fetchedAt = new Date().toISOString();
const catalog = {
    'gpt-5.2': { vision: true, reasoning: true, contextWindow: 400_000, maxOutputTokens: 128_000, pricing: { input: 1.75 } },
    'gpt-5.1-codex-mini': { vision: true, reasoning: true, imageOutput: true, contextWindow: 400_000 },
    'claude-opus-4-8': { vision: true, reasoning: true, contextWindow: 200_000, maxOutputTokens: 64_000 },
};

vi.mock('./database-sqlite', () => ({
    databaseService: {
        getAllModelCapabilitiesCache: () => Object.entries(catalog).map(([id, capabilities]) => ({ id, capabilities, fetchedAt })),
        bulkSetModelCapabilitiesCache: vi.fn(),
    },
}));
vi.mock('./network', () => ({ networkFetch: vi.fn() }));
vi.mock('./aihubmix-model-catalog', () => ({ getAihubmixModelMetadata: vi.fn(), getCachedAihubmixModelMetadata: vi.fn() }));

import { acpCatalogCapabilities, acpCatalogModelId, getModelCapabilitiesWithOverrides, getModelCapabilitiesWithOverridesSync } from './model-capabilities';

describe('ACP model capabilities from the catalog', () => {
    it('maps agent model ids to the catalog id', () => {
        expect(acpCatalogModelId('gpt-5.2/high')).toBe('gpt-5.2');
        expect(acpCatalogModelId('gpt-5.1-codex-max/xhigh')).toBe('gpt-5.1-codex-max');
        expect(acpCatalogModelId('gpt-5.4')).toBe('gpt-5.4');
        expect(acpCatalogModelId('opus[1m]', 'Opus 4.8 with 1M context')).toBe('claude-opus-4-8');
        expect(acpCatalogModelId('default', 'Opus 4.8 with 1M context · Best for complex work')).toBe('claude-opus-4-8');
        expect(acpCatalogModelId('claude-fable-5[1m]', 'Fable 5')).toBe('claude-fable-5');
        expect(acpCatalogModelId('haiku', 'Haiku 4.5')).toBe('claude-haiku-4-5');
        // Claude Code 2.1.3xx: the version is in the name, the description is a tagline.
        expect(acpCatalogModelId('haiku', 'Fastest for quick answers', 'Haiku 5.5')).toBe('claude-haiku-5-5');
        expect(acpCatalogModelId('opus', 'For complex work and everyday tasks', 'Opus 5.5')).toBe('claude-opus-5-5');
        expect(acpCatalogModelId('default', 'Opus 5.5 · Best for everyday, complex tasks', 'Default (recommended)')).toBe('claude-opus-5-5');
        expect(acpCatalogModelId('claude-opus-4-7', 'Best for everyday, complex tasks', 'Opus 4.7')).toBe('claude-opus-4-7');
    });

    it('fills a legacy stored entry, keeping what it carries and taking no pricing', async () => {
        const caps = await getModelCapabilitiesWithOverrides('gpt-5.2/high', 'acp', {
            autoCapabilities: { streaming: true, functionCalling: true },
            forApiResponse: false,
        });
        expect(caps).toMatchObject({ streaming: true, functionCalling: true, vision: true, reasoning: true, contextWindow: 400_000, maxOutputTokens: 128_000 });
        expect(caps.pricing).toBeUndefined();
    });

    it('works on the synchronous model-list path', () => {
        expect(getModelCapabilitiesWithOverridesSync('gpt-5.2/medium', 'acp', { autoCapabilities: { streaming: true }, forApiResponse: false })).toMatchObject({
            vision: true,
            reasoning: true,
            contextWindow: 400_000,
        });
    });

    it('never copies imageOutput, so a chat model is not routed to image generation', () => {
        const caps = acpCatalogCapabilities('gpt-5.1-codex-mini/high');
        expect(caps).toEqual({ vision: true, reasoning: true, contextWindow: 400_000 });
        expect(acpCatalogCapabilities('opus[1m]', 'Opus 4.8 with 1M context')).toMatchObject({ vision: true, contextWindow: 200_000 });
    });

    it('leaves unknown agent models alone', () => {
        expect(acpCatalogCapabilities('some-agent-model')).toEqual({});
    });
});
