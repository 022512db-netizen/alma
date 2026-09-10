import { describe, expect, it, vi } from 'vitest';
import { OperationTimeoutError } from './operationTimeout';
import { sendDebuggerCommandWithTimeout } from './debuggerCommand';

describe('sendDebuggerCommandWithTimeout', () => {
    it('returns a completed CDP command', async () => {
        const transport = { sendCommand: vi.fn().mockResolvedValue({ value: 1 }) };
        await expect(sendDebuggerCommandWithTimeout(transport, 'Runtime.evaluate', {}, 100)).resolves.toEqual({ value: 1 });
    });

    it('rejects a debugger command that never settles', async () => {
        vi.useFakeTimers();
        const transport = { sendCommand: vi.fn(() => new Promise<never>(() => {})) };
        const pending = sendDebuggerCommandWithTimeout(transport, 'Page.captureScreenshot', {}, 20_000);
        const assertion = expect(pending).rejects.toEqual(expect.any(OperationTimeoutError));

        await vi.advanceTimersByTimeAsync(20_000);
        await assertion;
        vi.useRealTimers();
    });
});
