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

describe('functionCalling from the model name (offline fallback)', () => {
    it.each([
        'deepseek-chat',
        'deepseek-reasoner',
        'deepseek-flash',
        'deepseek-v3',
        'deepseek-v3.2',
        'deepseek-ai/DeepSeek-V3.2',
        'deepseek-v4-pro',
        'deepseek-v4-flash',
        'deepseek-v4.1-flash',
        'deepseek-3.2',
        'volcengine-2/deepseek-v4-1-flash-260910',
        'deepseek-r1-0528',
        'qwen-plus',
        'qwen-plus-latest',
        'qwen-max',
        'qwen-turbo',
        'qwen-flash',
        'qwen-coder-plus',
        'qwen-long',
        'qwen2.5-72b-instruct',
        'qwen-2.5-72b-instruct',
        'qwen2.5-coder:32b',
        'qwen2.5-vl-72b',
        'qwen3:32b',
        'qwen3-235b-a22b',
        'qwen3-coder-plus',
        'kiro/qwen3-coder-next',
        'qwen3.5-plus',
        'qwen3.8-flash',
        'aihubmix/qwen-3.8-27b',
        'qwen4-plus',
        'qwq-32b',
        'glm-4.6',
        'glm-5',
        'kimi-k2',
        'kimi-k2.5',
        'minimax-m2',
        'gpt-4o',
        'claude-sonnet-4-5',
        'gemini-2.5-pro',
    ])('%s infers native functionCalling: true', async id => {
        const c = await caps.getModelCapabilitiesForApi(id, 'custom');
        expect(c.functionCalling).toBe(true);
        expect(c.functionCallingViaXml).toBeUndefined();
    });

    it.each([
        'deepseek-r1',
        'deepseek-r1-distill-qwen-32b',
        'qwen3-tts',
        'qwen3-asr',
        'qwen-audio-turbo',
        'qwen3-embedding-8b',
        'qwen3-reranker-8b',
        'qwen-mt-plus',
        'qwen-vl-ocr',
        'qwen2.5-math-72b',
        'qwen2.5-72b-base',
        'qwen3-guard-8b',
        'qwen-image',
        'gpt-4o-audio-preview',
        'gpt-4o-mini-tts',
        'gpt-4o-realtime-preview',
        'glm-4-voice',
        'doubao-seedream-3-0',
        'my-relay-model',
        'mock-ct-hermes',
    ])('%s stays unknown (falls back to XML)', async id => {
        expect((await caps.getModelCapabilities(id, 'custom')).functionCalling).toBeUndefined();
    });

    it('keeps hardcoded functionCalling: false on chatgpt-4o-latest and image models', async () => {
        expect((await caps.getModelCapabilities('chatgpt-4o-latest', 'openai')).functionCalling).toBe(false);
        expect((await caps.getModelCapabilities('gemini-2.5-flash-image', 'google')).functionCalling).toBe(false);
        expect((await caps.getModelCapabilities('gpt-image-1', 'openai')).functionCalling).toBe(false);
    });

    it('backfills stale saved XML-only caps and clears functionCallingViaXml without overriding explicit false', async () => {
        const stale = { streaming: true, functionCallingViaXml: true };
        const asyncRes = await caps.getModelCapabilitiesWithOverrides('deepseek-v4.1-flash', 'custom', {
            autoCapabilities: stale,
            forApiResponse: true,
        });
        expect(asyncRes.functionCalling).toBe(true);
        expect(asyncRes.functionCallingViaXml).toBeUndefined();

        const syncRes = caps.getModelCapabilitiesWithOverridesSync('qwen3-coder-plus', 'custom', {
            autoCapabilities: stale,
            forApiResponse: true,
        });
        expect(syncRes.functionCalling).toBe(true);
        expect(syncRes.functionCallingViaXml).toBeUndefined();

        // Authoritative saved false stays false.
        const savedFalse = await caps.getModelCapabilitiesWithOverrides('qwen3-coder-plus', 'custom', {
            autoCapabilities: { streaming: true, functionCalling: false, functionCallingViaXml: true },
            forApiResponse: true,
        });
        expect(savedFalse.functionCalling).toBe(false);
        expect(savedFalse.functionCallingViaXml).toBe(true);

        // User override disabling function calling always wins.
        const userFalse = await caps.getModelCapabilitiesWithOverrides('qwen3-coder-plus', 'custom', {
            autoCapabilities: stale,
            userCapabilities: { functionCalling: false },
            forApiResponse: true,
        });
        expect(userFalse.functionCalling).toBe(false);
        expect(userFalse.functionCallingViaXml).toBe(true);
    });
});
