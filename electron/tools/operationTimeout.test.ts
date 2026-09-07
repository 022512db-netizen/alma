import { describe, expect, it, vi } from 'vitest';
import { OperationTimeoutError, withOperationTimeout } from './operationTimeout';

describe('withOperationTimeout', () => {
    it('returns a promptly completed operation', async () => {
        await expect(withOperationTimeout(Promise.resolve('ok'), 100, 'navigation')).resolves.toBe('ok');
    });

    it('rejects and runs cleanup when an operation never settles', async () => {
        vi.useFakeTimers();
        const cleanup = vi.fn();
        const pending = withOperationTimeout(new Promise<never>(() => {}), 20_000, 'in-app browser navigation', cleanup);
        const assertion = expect(pending).rejects.toEqual(expect.any(OperationTimeoutError));

        await vi.advanceTimersByTimeAsync(20_000);
        await assertion;
        expect(cleanup).toHaveBeenCalledOnce();
        vi.useRealTimers();
    });
});
