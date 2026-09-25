import { EventEmitter } from 'node:events';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { armIdleTimeout } from './updater-idle-timeout-patch';

class FakeRequest extends EventEmitter {
    aborted = false;
    abort() {
        this.aborted = true;
    }
}

describe('armIdleTimeout', () => {
    beforeEach(() => vi.useFakeTimers());
    afterEach(() => vi.useRealTimers());

    it('rejects and aborts a request that never responds', () => {
        const request = new FakeRequest();
        const callback = vi.fn();
        armIdleTimeout(request, callback, 60_000);
        vi.advanceTimersByTime(59_999);
        expect(callback).not.toHaveBeenCalled();
        vi.advanceTimersByTime(1);
        expect(callback).toHaveBeenCalledTimes(1);
        expect(callback.mock.calls[0][0].message).toMatch(/no data received for 60s/);
        expect(request.aborted).toBe(true);
    });

    it('rejects a response that goes silent after the headers (the stuck range request)', () => {
        const request = new FakeRequest();
        const response = new EventEmitter();
        const callback = vi.fn();
        armIdleTimeout(request, callback, 60_000);
        request.emit('response', response);
        response.emit('data', Buffer.alloc(1000));
        vi.advanceTimersByTime(60_000);
        expect(callback).toHaveBeenCalledTimes(1);
        expect(request.aborted).toBe(true);
    });

    it('keeps a slow but flowing download alive: it is an idle timeout, not a duration cap', () => {
        const request = new FakeRequest();
        const response = new EventEmitter();
        const callback = vi.fn();
        armIdleTimeout(request, callback, 60_000);
        request.emit('response', response);
        for (let i = 0; i < 10; i++) {
            vi.advanceTimersByTime(50_000);
            response.emit('data', Buffer.alloc(10));
        }
        expect(callback).not.toHaveBeenCalled();
        response.emit('end');
        vi.advanceTimersByTime(600_000);
        expect(callback).not.toHaveBeenCalled();
        expect(request.aborted).toBe(false);
    });

    it('stands down once the request has already failed', () => {
        const request = new FakeRequest();
        const callback = vi.fn();
        armIdleTimeout(request, callback, 60_000);
        request.emit('error', new Error('net::ERR_CONNECTION_RESET'));
        vi.advanceTimersByTime(120_000);
        expect(callback).not.toHaveBeenCalled();
    });
});
