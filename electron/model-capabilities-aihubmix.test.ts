import { beforeEach, describe, expect, it, vi } from 'vitest';

const { getAihubmixModelMetadata, getCachedAihubmixModelMetadata } = vi.hoisted(() => ({
    getAihubmixModelMetadata: vi.fn(),
    getCachedAihubmixModelMetadata: vi.fn(),
}));

vi.mock('./database-sqlite', () => ({
    databaseService: {
        getAllModelCapabilitiesCache: () => [],
        getModelCapabilitiesFromCache: () => undefined,
        bulkSetModelCapabilitiesCache: () => undefined,
    },
}));
vi.mock('./network', () => ({ networkFetch: () => Promise.reject(new TypeError('fetch failed')) }));
vi.mock('./aihubmix-model-catalog', () => ({ getAihubmixModelMetadata, getCachedAihubmixModelMetadata }));

import { getModelCapabilitiesWithOverrides, getModelCapabilitiesWithOverridesSync } from './model-capabilities';

describe('AIHubMix authoritative model capabilities', () => {
    beforeEach(() => {
        getAihubmixModelMetadata.mockReset();
        getAihubmixModelMetadata.mockResolvedValue({ capabilities: { vision: true, contextWindow: 1_000_000, maxOutputTokens: 384_000 } });
        getCachedAihubmixModelMetadata.mockReset();
        getCachedAihubmixModelMetadata.mockReturnValue({ capabilities: { vision: true, contextWindow: 1_000_000, maxOutputTokens: 384_000 } });
    });

    it('repairs stale stored capabilities from the provider catalog', async () => {
        await expect(
            getModelCapabilitiesWithOverrides('deepseek-v4.1-flash', 'aihubmix', {
                autoCapabilities: { vision: false, contextWindow: 128_000 },
                forApiResponse: false,
            })
        ).resolves.toMatchObject({ vision: true, contextWindow: 1_000_000, maxOutputTokens: 384_000 });
        expect(getAihubmixModelMetadata).toHaveBeenCalledWith('deepseek-v4.1-flash');
    });

    it('still lets an explicit user override win', async () => {
        await expect(
            getModelCapabilitiesWithOverrides('deepseek-v4.1-flash', 'aihubmix', {
                autoCapabilities: { vision: false },
                userCapabilities: { vision: false },
                forApiResponse: false,
            })
        ).resolves.toMatchObject({ vision: false });
    });

    it('repairs stale capabilities on synchronous model-list paths after prewarm', () => {
        expect(
            getModelCapabilitiesWithOverridesSync('future-vision-model', 'aihubmix', {
                autoCapabilities: { vision: false, contextWindow: 128_000 },
                forApiResponse: false,
            })
        ).toMatchObject({ vision: true, contextWindow: 1_000_000, maxOutputTokens: 384_000 });
        expect(getCachedAihubmixModelMetadata).toHaveBeenCalledWith('future-vision-model');
    });

    it('does not query AIHubMix metadata for another provider', async () => {
        await expect(
            getModelCapabilitiesWithOverrides('custom-model', 'openai', {
                autoCapabilities: { vision: false },
                forApiResponse: false,
            })
        ).resolves.toMatchObject({ vision: false });
        expect(getAihubmixModelMetadata).not.toHaveBeenCalled();
    });
});
