import { beforeAll, describe, expect, it, vi } from 'vitest';

/**
 * Vision is a gate on what reaches the model, so an unknown answer must not
 * hide what the name or models.dev knows. models.dev is unreachable here: the
 * name heuristic is all there is, as on an offline host.
 */

vi.mock('./database-sqlite', () => ({
    databaseService: {
        getAllModelCapabilitiesCache: () => [],
        getModelCapabilitiesFromCache: () => undefined,
        bulkSetModelCapabilitiesCache: () => undefined,
    },
}));
vi.mock('./network', () => ({ networkFetch: () => Promise.reject(new TypeError('fetch failed')) }));
vi.mock('./aihubmix-model-catalog', () => ({ getAihubmixModelMetadata: vi.fn(), getCachedAihubmixModelMetadata: vi.fn() }));

type Caps = typeof import('./model-capabilities');
let caps: Caps;

beforeAll(async () => {
    vi.spyOn(console, 'log').mockImplementation(() => undefined);
    vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
    caps = await import('./model-capabilities');
    await caps.initializeCapabilitiesCache();
});

describe('vision from the model name', () => {
    it.each([
        'qwen3.5-plus',
        'kimi-k2.5',
        'doubao-seed-1-6-250615',
        'doubao-1.5-vision-pro',
        'glm-4.6v',
        'glm-4.5v',
        'o3',
        'o4-mini',
        'grok-4',
        'gemini-flash-latest',
        'llama-4-scout',
        'qwen3-omni-flash',
        'minimax-vl-01',
        'step-1v-8k',
        'step-1.5v-mini',
        'step-r1-v-mini',
        'deepseek-flash',
        'deepseek-v4-flash',
    ])('%s can see', async id => {
        expect((await caps.getModelCapabilities(id)).vision).toBe(true);
    });

    it.each(['o3-mini', 'deepseek-chat', 'deepseek-v4-pro', 'glm-4.6', 'kimi-k2', 'qwen3-coder-plus', 'minimax-m2', 'step-2-16k', 'doubao-1.5-pro-32k'])(
        '%s stays unknown',
        async id => {
            expect((await caps.getModelCapabilities(id)).vision).toBeUndefined();
        }
    );
});

describe('saved capabilities without a vision key', () => {
    const saved = { streaming: true, functionCallingViaXml: true };

    it('take vision from the name, async and sync', async () => {
        const opts = { autoCapabilities: saved, forApiResponse: false };
        expect((await caps.getModelCapabilitiesWithOverrides('qwen3.5-plus', 'openai', opts)).vision).toBe(true);
        expect(caps.getModelCapabilitiesWithOverridesSync('kimi-k2.5', 'openai', opts).vision).toBe(true);
        // The rest of the saved set is kept.
        expect(caps.getModelCapabilitiesWithOverridesSync('kimi-k2.5', 'openai', opts)).toMatchObject({ streaming: true });
    });

    it('leave an unknown model unknown', async () => {
        const opts = { autoCapabilities: saved, forApiResponse: false };
        expect((await caps.getModelCapabilitiesWithOverrides('my-relay-model', 'openai', opts)).vision).toBeUndefined();
    });

    it('never override a saved vision answer', async () => {
        const opts = { autoCapabilities: { ...saved, vision: false }, forApiResponse: false };
        expect((await caps.getModelCapabilitiesWithOverrides('qwen3.5-plus', 'openai', opts)).vision).toBe(false);
        expect(caps.getModelCapabilitiesWithOverridesSync('qwen3.5-plus', 'openai', opts).vision).toBe(false);
    });

    it('let a user override win', async () => {
        const opts = { autoCapabilities: saved, userCapabilities: { vision: false }, forApiResponse: false };
        expect((await caps.getModelCapabilitiesWithOverrides('qwen3.5-plus', 'openai', opts)).vision).toBe(false);
    });
});
