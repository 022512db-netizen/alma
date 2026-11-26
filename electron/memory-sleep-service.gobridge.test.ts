import { afterEach, describe, expect, it, vi } from 'vitest';

const { healInterruptedSleepRuns } = vi.hoisted(() => ({ healInterruptedSleepRuns: vi.fn(() => 0) }));
vi.mock('./memory-service', () => ({ memoryService: { healInterruptedSleepRuns } }));
vi.mock('./database-sqlite', () => ({ databaseService: {} }));
vi.mock('./tool-model', () => ({ getMemoryToolModel: vi.fn() }));
vi.mock('./ai-model', () => ({ getAIModelByProviderId: vi.fn() }));
vi.mock('./tools/recall', () => ({ getEmbeddingProvider: vi.fn() }));
vi.mock('./headless/electron-shim', () => ({ app: { isPackaged: false, getAppPath: () => process.cwd() } }));

import { MemorySleepService } from './memory-sleep-service';

describe('MemorySleepService in go mode (B76)', () => {
    afterEach(() => {
        vi.useRealTimers();
        healInterruptedSleepRuns.mockClear();
    });

    it('schedules nothing once the Go server owns the cycle', () => {
        vi.useFakeTimers();
        const svc = new MemorySleepService();
        svc.start();
        expect(healInterruptedSleepRuns).toHaveBeenCalledTimes(1);
        expect(vi.getTimerCount()).toBe(2);
        svc.disableForGo();
        // The boot-time tick still fires, and does nothing.
        const getSettings = vi.spyOn(svc as unknown as { getSettings: () => unknown }, 'getSettings');
        vi.runAllTimers();
        expect(getSettings).not.toHaveBeenCalled();
        expect(vi.getTimerCount()).toBe(0);
        svc.start();
        expect(vi.getTimerCount()).toBe(0);
        expect(healInterruptedSleepRuns).toHaveBeenCalledTimes(1);
    });
});
