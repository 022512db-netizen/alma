import { describe, expect, it } from 'vitest';
import { StreamInactivityTimeoutError, withInactivityTimeout, type InactivityTimerResetRef } from './stream-inactivity';

function sleep(ms: number): Promise<void> {
    return new Promise(resolve => setTimeout(resolve, ms));
}

function controlledSource<T>() {
    const queue: Array<IteratorResult<T>> = [];
    let wake: ((r: IteratorResult<T>) => void) | null = null;
    const push = (value: T) => {
        if (wake) {
            const w = wake;
            wake = null;
            w({ value, done: false });
        } else {
            queue.push({ value, done: false });
        }
    };
    const end = () => {
        if (wake) {
            const w = wake;
            wake = null;
            w({ value: undefined as unknown as T, done: true });
        } else {
            queue.push({ value: undefined as unknown as T, done: true });
        }
    };
    const iterable: AsyncIterable<T> = {
        [Symbol.asyncIterator]() {
            return {
                next() {
                    if (queue.length > 0) return Promise.resolve(queue.shift()!);
                    return new Promise<IteratorResult<T>>(resolve => {
                        wake = resolve;
                    });
                },
                return() {
                    end();
                    return Promise.resolve({ value: undefined as unknown as T, done: true });
                },
            };
        },
    };
    return { iterable, push, end };
}

describe('withInactivityTimeout — keepalive vs model output separation', () => {
    it('(a) reasoning model preamble data then silent thinking > chattyMs (< timeoutMs) does NOT time out at chattyMs', async () => {
        const src = controlledSource<string>();
        const ac = new AbortController();
        const resetRef: InactivityTimerResetRef = { current: null };
        const keepaliveRef: InactivityTimerResetRef = { current: null };

        const seen: string[] = [];
        const run = (async () => {
            for await (const item of withInactivityTimeout(src.iterable, 320, ac, 'test-a', {
                externalResetRef: resetRef,
                externalKeepaliveRef: keepaliveRef,
                chattyTransportTimeoutMs: 70,
            })) {
                seen.push(item);
            }
        })();

        // Model emits preamble data (no keepalives on the wire).
        src.push('正在生成 Excel...');
        await sleep(10);
        resetRef.current?.();

        // Model thinks silently for 150ms (> chattyMs=70ms, < timeoutMs=320ms).
        await sleep(150);
        expect(ac.signal.aborted).toBe(false);

        src.push('done');
        src.end();
        await run;
        expect(seen).toEqual(['正在生成 Excel...', 'done']);
    });

    it('(b1) preamble data + periodic keepalives while upstream thinks > chattyMs (< timeoutMs) stays alive', async () => {
        const src = controlledSource<string>();
        const ac = new AbortController();
        const resetRef: InactivityTimerResetRef = { current: null };
        const keepaliveRef: InactivityTimerResetRef = { current: null };

        const seen: string[] = [];
        const run = (async () => {
            for await (const item of withInactivityTimeout(src.iterable, 360, ac, 'test-b1', {
                externalResetRef: resetRef,
                externalKeepaliveRef: keepaliveRef,
                chattyTransportTimeoutMs: 70,
            })) {
                seen.push(item);
            }
        })();

        src.push('正在生成 Excel...');
        await sleep(10);
        resetRef.current?.();

        // Magpie sends `: keepalive` every 25ms for 150ms (> chattyMs=70ms, < timeoutMs=360ms).
        for (let i = 0; i < 6; i++) {
            await sleep(25);
            keepaliveRef.current?.();
        }
        expect(ac.signal.aborted).toBe(false);

        src.push('tool-call');
        src.end();
        await run;
        expect(seen).toEqual(['正在生成 Excel...', 'tool-call']);
    });

    it('(b2) upstream hung forever while keepalives keep arriving STILL times out at timeoutMs (0140dcd95)', async () => {
        const src = controlledSource<string>();
        const ac = new AbortController();
        const keepaliveRef: InactivityTimerResetRef = { current: null };

        const iv = setInterval(() => {
            keepaliveRef.current?.();
        }, 20);

        let caught: unknown;
        try {
            for await (const _item of withInactivityTimeout(src.iterable, 160, ac, 'test-b2', {
                externalKeepaliveRef: keepaliveRef,
                chattyTransportTimeoutMs: 60,
            })) {
                // never yields
            }
        } catch (err) {
            caught = err;
        } finally {
            clearInterval(iv);
        }

        expect(caught).toBeInstanceOf(StreamInactivityTimeoutError);
        const te = caught as StreamInactivityTimeoutError;
        expect(te.thresholdMs).toBe(160);
        expect(te.duringTool).toBe(false);
        expect(te.reason).toContain('No LLM streaming data for 160ms');
    });

    it('(c) transport that WAS emitting keepalives then goes completely silent times out at chattyMs', async () => {
        const src = controlledSource<string>();
        const ac = new AbortController();
        const keepaliveRef: InactivityTimerResetRef = { current: null };

        const run = (async () => {
            for await (const _item of withInactivityTimeout(src.iterable, 500, ac, 'test-c', {
                externalKeepaliveRef: keepaliveRef,
                chattyTransportTimeoutMs: 70,
            })) {
                // wait for silence
            }
        })();

        await sleep(10);
        keepaliveRef.current?.();

        let caught: unknown;
        try {
            await run;
        } catch (err) {
            caught = err;
        }

        expect(caught).toBeInstanceOf(StreamInactivityTimeoutError);
        const te = caught as StreamInactivityTimeoutError;
        expect(te.thresholdMs).toBe(70);
        expect(te.duringTool).toBe(false);
        expect(te.reason).toContain('had been sending keepalives');
    });

    it('(d) tool execution and step reset disarm the keepalive timer', async () => {
        const src = controlledSource<{ inTool: boolean }>();
        const ac = new AbortController();
        const keepaliveRef: InactivityTimerResetRef = { current: null };
        const stepResetRef: InactivityTimerResetRef = { current: null };

        const run = (async () => {
            for await (const _item of withInactivityTimeout(src.iterable, 350, ac, 'test-d', {
                externalKeepaliveRef: keepaliveRef,
                externalStepResetRef: stepResetRef,
                chattyTransportTimeoutMs: 70,
                toolTimeoutMs: 500,
                shouldPauseTimer: item => item.inTool,
            })) {
                // keep going
            }
        })();

        // Arm keepalive, then enter tool execution -> must not fire at 70ms.
        await sleep(10);
        keepaliveRef.current?.();
        src.push({ inTool: true });
        await sleep(130);
        expect(ac.signal.aborted).toBe(false);

        // Exit tool, arm keepalive, then step reset -> must not fire at 70ms.
        src.push({ inTool: false });
        await sleep(10);
        keepaliveRef.current?.();
        stepResetRef.current?.();
        await sleep(130);
        expect(ac.signal.aborted).toBe(false);

        src.end();
        await run;
    });
});
