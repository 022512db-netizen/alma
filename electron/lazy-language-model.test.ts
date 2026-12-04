import type { LanguageModelV3 } from '@ai-sdk/provider';
import { describe, expect, it, vi } from 'vitest';
import { lazyLanguageModelV3 } from './lazy-language-model';
import { withUsageTracking } from './usage-tracking';

describe('lazyLanguageModelV3', () => {
    it('builds the model on its first call only, also behind usage tracking', async () => {
        const real = {
            specificationVersion: 'v3',
            provider: 'acp',
            modelId: 'm',
            supportedUrls: { 'image/*': [/^https:/] },
            doGenerate: vi.fn(async () => ({ content: [{ type: 'text', text: 'summary' }] })),
            doStream: vi.fn(),
        } as unknown as LanguageModelV3;
        const load = vi.fn(async () => real);
        const lazy = lazyLanguageModelV3({ provider: 'acp', modelId: 'm' }, load);
        withUsageTracking(lazy, { purpose: 'tool', modelString: 'p:m', threadId: 't' });
        expect(load).not.toHaveBeenCalled();

        await lazy.doGenerate({} as never);
        await lazy.doGenerate({} as never);
        expect(load).toHaveBeenCalledTimes(1);
        expect(await lazy.supportedUrls).toEqual(real.supportedUrls);
    });

    it('tries again after a failed build', async () => {
        const load = vi.fn().mockRejectedValueOnce(new Error('agent failed to start')).mockResolvedValue({ doGenerate: async () => 'ok' });
        const lazy = lazyLanguageModelV3({ provider: 'acp', modelId: 'm' }, load);
        await expect(lazy.doGenerate({} as never)).rejects.toThrow('agent failed to start');
        await expect(lazy.doGenerate({} as never)).resolves.toBe('ok');
    });
});
