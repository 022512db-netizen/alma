import { describe, expect, it, vi } from 'vitest';

vi.mock('../memory-service', () => ({ memoryService: { isReady: () => false } }));
vi.mock('../local-embedding-service', () => ({ localEmbeddingService: {} }));
vi.mock('../tool-model', () => ({ getEffectiveToolModel: vi.fn(async () => ({ model: '' })) }));
vi.mock('../ai-model', () => ({ getAIModelByProviderId: vi.fn(async () => null) }));

import { ACTIVITY_GO_PATH, goAnalyzeSession } from './activityGoBridge';
import { ActivityAnalyzer } from './activityAnalyzer';

describe('goAnalyzeSession', () => {
    it('is null without a Go URL, and never posts', async () => {
        const post = vi.fn();
        expect(await goAnalyzeSession('', post, 's1')).toBeNull();
        expect(post).not.toHaveBeenCalled();
    });

    it('posts the op and returns Go’s outcome', async () => {
        const post = vi.fn(async () => ({ result: 'analyzed' }));
        expect(await goAnalyzeSession('http://go', post, 's1')).toBe('analyzed');
        expect(post).toHaveBeenCalledWith('http://go', ACTIVITY_GO_PATH, { op: 'process', sessionId: 's1' });
    });

    it('is null when Go defers', async () => {
        expect(await goAnalyzeSession('http://go', async () => ({ defer: true }), 's1')).toBeNull();
    });

    it('throws for an error after Go’s write and for a bad answer', async () => {
        await expect(goAnalyzeSession('http://go', async () => ({ error: 'disk I/O' }), 's1')).rejects.toThrow('disk I/O');
        await expect(goAnalyzeSession('http://go', async () => ({ result: 'nope' }), 's1')).rejects.toThrow('bad answer');
    });
});

describe('ActivityAnalyzer delegate', () => {
    const session = { id: 's1', durationMs: 0, eventCount: 0, snapshotCount: 0, appNames: [] };
    const fakeStore = () => ({
        getSession: vi.fn(() => session),
        setSessionAnalysis: vi.fn(),
        clearAnalysisRetry: vi.fn(),
        recordAnalysisFailure: vi.fn(),
    });

    it('takes Go’s outcome without touching the store', async () => {
        const store = fakeStore();
        const delegate = vi.fn(async () => 'analyzed' as const);
        await new ActivityAnalyzer(store as any, undefined, undefined, delegate).analyzeSession('s1');
        expect(delegate).toHaveBeenCalledWith('s1');
        expect(store.setSessionAnalysis).not.toHaveBeenCalled();
    });

    it('analyzes here when Go defers', async () => {
        const store = fakeStore();
        await new ActivityAnalyzer(store as any, undefined, undefined, async () => null).analyzeSession('s1');
        expect(store.setSessionAnalysis).toHaveBeenCalledWith('s1', {
            status: 'skipped',
            title: null,
            description: 'Below threshold — not analyzed.',
        });
    });
});
