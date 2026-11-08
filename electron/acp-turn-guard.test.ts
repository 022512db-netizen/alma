/**
 * Stop must reach the agent (Discord: jplay0647). acp-ai-provider ignores the
 * abort signal and its stream cancel is a no-op under persistSession, so a
 * stopped codex turn kept running for ~30 minutes. The guard sends
 * session/cancel on abort and reports an agent that ignores it.
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cancelAcpPrompt, guardAcpModel, hasInflightAcpPrompt } from './acp-turn-guard';

function deferred<T = unknown>() {
    let resolve!: (v: T) => void;
    let reject!: (e: unknown) => void;
    const promise = new Promise<T>((res, rej) => {
        resolve = res;
        reject = rej;
    });
    return { promise, resolve, reject };
}

/** Mimics ACPLanguageModel: lazy connectClient, doStream that calls connection.prompt synchronously. */
function fakeModel() {
    const prompts: Array<ReturnType<typeof deferred>> = [];
    const cancel = vi.fn(async (_params: { sessionId: string }) => {});
    const makeConnection = () => ({
        prompt: vi.fn((_params: { sessionId?: string | null }) => {
            const d = deferred();
            prompts.push(d);
            return d.promise;
        }),
        cancel,
    });
    const model = {
        connection: null as ReturnType<typeof makeConnection> | null,
        sessionId: null as string | null,
        connects: 0,
        async connectClient() {
            if (this.connection) return;
            this.connects++;
            this.connection = makeConnection();
            this.sessionId = `s${this.connects}`;
        },
        async doStream(_options: { abortSignal?: AbortSignal }) {
            await this.connectClient();
            const connection = this.connection!;
            const promptPromise = connection.prompt({ sessionId: this.sessionId });
            promptPromise.catch(() => {});
            return { stream: 'stream' };
        },
        forceCleanup() {
            this.connection = null;
            this.sessionId = null;
        },
    };
    return { model, prompts, cancel };
}

afterEach(() => {
    vi.useRealTimers();
});

describe('guardAcpModel', () => {
    it('sends session/cancel for the in-flight prompt when the turn is aborted', async () => {
        const { model, cancel } = fakeModel();
        guardAcpModel(model, {});
        const ac = new AbortController();
        await model.doStream({ abortSignal: ac.signal });
        expect(hasInflightAcpPrompt(model)).toBe(true);
        ac.abort();
        expect(cancel).toHaveBeenCalledWith({ sessionId: 's1' });
    });

    it('reports prompt start and settle (the idle clock)', async () => {
        const { model, prompts } = fakeModel();
        const onPromptStart = vi.fn();
        const onPromptSettled = vi.fn();
        guardAcpModel(model, { onPromptStart, onPromptSettled });
        await model.doStream({});
        expect(onPromptStart).toHaveBeenCalledOnce();
        expect(onPromptSettled).not.toHaveBeenCalled();
        prompts[0].resolve({ stopReason: 'end_turn' });
        await Promise.resolve();
        await Promise.resolve();
        expect(onPromptSettled).toHaveBeenCalledOnce();
        expect(hasInflightAcpPrompt(model)).toBe(false);
    });

    it('settles on a rejected prompt too', async () => {
        const { model, prompts } = fakeModel();
        const onPromptSettled = vi.fn();
        guardAcpModel(model, { onPromptSettled });
        await model.doStream({});
        prompts[0].reject(new Error('agent died'));
        await new Promise(r => setTimeout(r, 0));
        expect(onPromptSettled).toHaveBeenCalledOnce();
    });

    it('calls onCancelIgnored when the agent keeps the cancelled prompt open past the grace', async () => {
        vi.useFakeTimers();
        const { model } = fakeModel();
        const onCancelIgnored = vi.fn();
        guardAcpModel(model, { onCancelIgnored }, { cancelGraceMs: 5000 });
        const ac = new AbortController();
        await model.doStream({ abortSignal: ac.signal });
        ac.abort();
        vi.advanceTimersByTime(4999);
        expect(onCancelIgnored).not.toHaveBeenCalled();
        vi.advanceTimersByTime(1);
        expect(onCancelIgnored).toHaveBeenCalledOnce();
    });

    it('does not kill an agent that honoured session/cancel', async () => {
        vi.useFakeTimers();
        const { model, prompts } = fakeModel();
        const onCancelIgnored = vi.fn();
        guardAcpModel(model, { onCancelIgnored }, { cancelGraceMs: 5000 });
        const ac = new AbortController();
        await model.doStream({ abortSignal: ac.signal });
        ac.abort();
        prompts[0].resolve({ stopReason: 'cancelled' });
        await vi.advanceTimersByTimeAsync(10_000);
        expect(onCancelIgnored).not.toHaveBeenCalled();
    });

    it('an abort after the turn ended does nothing — it must not cancel a later turn', async () => {
        const { model, prompts, cancel } = fakeModel();
        guardAcpModel(model, {});
        const first = new AbortController();
        await model.doStream({ abortSignal: first.signal });
        prompts[0].resolve({ stopReason: 'end_turn' });
        await new Promise(r => setTimeout(r, 0));
        await model.doStream({ abortSignal: new AbortController().signal });
        first.abort();
        expect(cancel).not.toHaveBeenCalled();
        expect(hasInflightAcpPrompt(model)).toBe(true);
    });

    it('a signal already aborted when the prompt goes out still cancels it', async () => {
        const { model, cancel } = fakeModel();
        guardAcpModel(model, {});
        const ac = new AbortController();
        ac.abort();
        await model.doStream({ abortSignal: ac.signal });
        await Promise.resolve();
        expect(cancel).toHaveBeenCalledWith({ sessionId: 's1' });
    });

    it('re-patches the new connection after forceCleanup reconnects', async () => {
        const { model, cancel } = fakeModel();
        guardAcpModel(model, {});
        await model.doStream({});
        model.forceCleanup();
        const ac = new AbortController();
        await model.doStream({ abortSignal: ac.signal });
        ac.abort();
        expect(cancel).toHaveBeenCalledWith({ sessionId: 's2' });
    });

    it('wraps a model once', async () => {
        const { model } = fakeModel();
        const onPromptStart = vi.fn();
        expect(guardAcpModel(model, {})).toBe(true);
        expect(guardAcpModel(model, { onPromptStart })).toBe(true);
        await model.doStream({});
        expect(onPromptStart).toHaveBeenCalledOnce();
    });

    it('tells the owner on Stop, after session/cancel, so the running command is killed too', async () => {
        const { model, cancel } = fakeModel();
        const order: string[] = [];
        cancel.mockImplementation(async () => {
            order.push('cancel');
        });
        const onCancel = vi.fn(() => order.push('onCancel'));
        guardAcpModel(model, { onCancel });
        const ac = new AbortController();
        await model.doStream({ abortSignal: ac.signal });
        ac.abort();
        expect(onCancel).toHaveBeenCalledOnce();
        expect(order).toEqual(['cancel', 'onCancel']);
    });

    it('a throwing onCancel does not undo the cancel', async () => {
        vi.useFakeTimers();
        const { model } = fakeModel();
        const onCancelIgnored = vi.fn();
        guardAcpModel(
            model,
            {
                onCancel: () => {
                    throw new Error('ps failed');
                },
                onCancelIgnored,
            },
            { cancelGraceMs: 1000 }
        );
        const ac = new AbortController();
        await model.doStream({ abortSignal: ac.signal });
        expect(() => ac.abort()).not.toThrow();
        vi.advanceTimersByTime(1000);
        expect(onCancelIgnored).toHaveBeenCalledOnce();
    });

    it('no onCancel without a prompt in flight', async () => {
        const { model } = fakeModel();
        const onCancel = vi.fn();
        guardAcpModel(model, { onCancel });
        cancelAcpPrompt(model);
        expect(onCancel).not.toHaveBeenCalled();
    });

    it('cancelAcpPrompt is false with nothing in flight, and ignores non-models', () => {
        const { model } = fakeModel();
        guardAcpModel(model, {});
        expect(cancelAcpPrompt(model)).toBe(false);
        expect(cancelAcpPrompt(null)).toBe(false);
        expect(guardAcpModel({}, {})).toBe(false);
    });
});
