import { describe, expect, it, vi } from 'vitest';

const getAllThreads = vi.fn();

vi.mock('@/services', () => ({
    chatApiClient: {
        initialize: vi.fn(() => new Promise(() => {})),
        getAllThreads: (...args: unknown[]) => getAllThreads(...args),
    },
}));
vi.mock('@/services/settingsApiService', () => ({ settingsApiService: {} }));
vi.mock('@/lib/lastReasoningEffort', () => ({ getLastReasoningEffort: () => undefined }));
vi.mock('posthog-js', () => ({ default: { capture: vi.fn() } }));
vi.mock('@/hooks/useAnalytics', () => ({ AnalyticsEvents: {} }));

const { newChatThreadManager } = await import('./newChatThreads');

describe('newChatThreadManager.getThreads', () => {
    it('rethrows a failed fetch so SWR keeps retrying instead of caching an empty list', async () => {
        vi.spyOn(console, 'error').mockImplementation(() => {});
        getAllThreads.mockRejectedValueOnce(new Error('HTTP 500'));
        await expect(newChatThreadManager.getThreads()).rejects.toThrow('HTTP 500');
    });

    it('returns the threads when the fetch succeeds', async () => {
        getAllThreads.mockResolvedValueOnce([
            { id: 'a', updatedAt: '2026-09-01T00:00:00Z' },
            { id: 'b', updatedAt: '2026-09-02T00:00:00Z' },
        ]);
        const threads = await newChatThreadManager.getThreads();
        expect(threads.map(t => t.id)).toEqual(['b', 'a']);
    });
});
