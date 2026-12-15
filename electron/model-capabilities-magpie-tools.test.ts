import { beforeAll, describe, expect, it, vi } from 'vitest';

/**
 * A Magpie routing group (`group/hydrogen`) is named by the user, so models.dev
 * and the name inference know nothing of it. Magpie takes tools for every chat
 * model, so such a model gets native tools instead of the XML middleware
 * (X: @iamforu_); other providers keep the old answer, and the user's own Tool
 * Calling setting still wins.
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
type Hints = typeof import('./gateway-model-hints');
let caps: Caps;
let hints: Hints;

beforeAll(async () => {
    vi.spyOn(console, 'log').mockImplementation(() => undefined);
    vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
    caps = await import('./model-capabilities');
    hints = await import('./gateway-model-hints');
    await caps.initializeCapabilitiesCache();
});

// What an older refresh stored for group/hydrogen: no functionCalling, the XML stub.
const stale = { streaming: true, reasoning: true, contextWindow: 1_048_576, maxOutputTokens: 65_536, functionCallingViaXml: true };

describe('a Magpie routing group', () => {
    it('is unknown to the catalog, as reported', async () => {
        const looked = await caps.getModelCapabilitiesForApi('group/hydrogen', 'custom');
        expect(looked.functionCalling).toBeUndefined();
        expect(looked.functionCallingViaXml).toBe(true);
    });

    it('refreshed from Magpie\'s list gets native tools and vision', async () => {
        const item = {
            id: 'group/hydrogen',
            magpie_by: 'routing group',
            reasoning: true,
            tool_call: true,
            supported_parameters: ['tools', 'tool_choice', 'reasoning'],
            modalities: { input: ['text', 'image', 'pdf'], output: ['text'] },
            context_window: 1_048_576,
        };
        const base = await caps.getModelCapabilitiesForApi('group/hydrogen', 'custom');
        const out = hints.applyGatewayModelHints(base, item, { magpie: true });
        expect(out).toMatchObject({ functionCalling: true, vision: true, reasoning: true, contextWindow: 1_048_576 });
        expect(out.functionCallingViaXml).toBeUndefined();
    });

    it('stored stale resolves to native tools, async and sync', async () => {
        for (const forApiResponse of [true, false]) {
            const opts = { autoCapabilities: stale, forApiResponse, gatewayTakesTools: true };
            const a = await caps.getModelCapabilitiesWithOverrides('group/hydrogen', 'custom', opts);
            const s = caps.getModelCapabilitiesWithOverridesSync('group/hydrogen', 'custom', opts);
            for (const c of [a, s]) {
                expect(c.functionCalling).toBe(true);
                expect(c.functionCallingViaXml).toBeUndefined();
                expect(c).toMatchObject({ reasoning: true, contextWindow: 1_048_576 });
            }
        }
    });

    it('with nothing stored resolves to native tools too', async () => {
        const c = await caps.getModelCapabilitiesWithOverrides('group/hydrogen', 'custom', { forApiResponse: true, gatewayTakesTools: true });
        expect(c.functionCalling).toBe(true);
        expect(c.functionCallingViaXml).toBeUndefined();
    });

    it('keeps the user\'s Tool Calling off', async () => {
        const opts = { autoCapabilities: stale, forApiResponse: true, gatewayTakesTools: true, userCapabilities: { functionCalling: false } };
        const a = await caps.getModelCapabilitiesWithOverrides('group/hydrogen', 'custom', opts);
        const s = caps.getModelCapabilitiesWithOverridesSync('group/hydrogen', 'custom', opts);
        for (const c of [a, s]) {
            expect(c.functionCalling).toBe(false);
            expect(c.functionCallingViaXml).toBe(true);
        }
    });

    it('keeps a known false and an image model as they are', async () => {
        const known = caps.getModelCapabilitiesWithOverridesSync('group/x', 'custom', {
            autoCapabilities: { ...stale, functionCalling: false, vision: false },
            gatewayTakesTools: true,
        });
        expect(known.functionCalling).toBe(false);
        expect(known.functionCallingViaXml).toBe(true);
        const drawer = caps.getModelCapabilitiesWithOverridesSync('aihubmix/gpt-image-2', 'custom', {
            autoCapabilities: { imageOutput: true, streaming: false, vision: true },
            gatewayTakesTools: true,
        });
        expect(drawer.functionCalling).toBeUndefined();
        const drawerOverride = caps.getModelCapabilitiesWithOverridesSync('custom/doubao-seedream-5.5', 'custom', {
            userCapabilities: { imageOutput: true },
            gatewayTakesTools: true,
        });
        expect(drawerOverride.imageOutput).toBe(true);
        expect(drawerOverride.functionCalling).toBeUndefined();
    });
});

describe('another provider', () => {
    it('leaves an unknown model on the XML middleware', async () => {
        for (const forApiResponse of [true, false]) {
            const opts = { autoCapabilities: stale, forApiResponse };
            const a = await caps.getModelCapabilitiesWithOverrides('group/hydrogen', 'custom', opts);
            const s = caps.getModelCapabilitiesWithOverridesSync('group/hydrogen', 'custom', opts);
            for (const c of [a, s]) {
                expect(c.functionCalling).toBeUndefined();
                expect(c.functionCallingViaXml).toBe(true);
            }
        }
    });

    it('is not taken for Magpie', () => {
        expect(hints.isMagpieProvider({ id: 'magpie' })).toBe(true);
        expect(hints.isMagpieProvider({ id: 'p1', baseURL: 'http://127.0.0.1:3425/v1' })).toBe(true);
        expect(hints.isMagpieProvider({ id: 'p2', baseURL: 'https://mac.lan:3425/v1', apiKey: 'sk-magpie-abc' })).toBe(true);
        expect(hints.isMagpieProvider({ id: 'p3', baseURL: 'http://127.0.0.1:4000/v1', apiKey: 'sk-litellm' })).toBe(false);
        expect(hints.isMagpieProvider({ id: 'openai', baseURL: 'https://api.openai.com/v1' })).toBe(false);
        expect(hints.isMagpieProvider(null)).toBe(false);
    });
});
