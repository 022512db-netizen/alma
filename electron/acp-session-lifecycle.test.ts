/**
 * ACP agent lifecycle (Discord: jplay0647, codex-acp).
 *
 * Every personal dispatch run and herdr follow wake-up is its own thread, and
 * sessions were only torn down when a thread was deleted — so each left a
 * codex-acp tree running until quit (33 sets, 6.8 GB overnight). And Stop
 * never reached the agent. The spawn is mocked: createACPProvider returns a
 * fake whose model mimics ACPLanguageModel.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const { disposeAcpProvider } = vi.hoisted(() => ({ disposeAcpProvider: vi.fn() }));

vi.mock('./acp-dispose', () => ({ disposeAcpProvider }));
vi.mock('./tool-approval', () => ({ requestToolApproval: vi.fn() }));
vi.mock('./user-question', () => ({ cancelPendingQuestionsForThread: vi.fn(), requestUserQuestion: vi.fn() }));
vi.mock('./tools/toolHooks', () => ({ toolHooksContext: { getContext: () => undefined } }));
vi.mock('./contextLimits', () => ({ recordReportedContextWindow: vi.fn(), getReportedContextWindow: vi.fn(), IMPLAUSIBLE_WINDOW: 0 }));

interface Deferred {
    promise: Promise<unknown>;
    resolve: (v: unknown) => void;
}

const prompts: Deferred[] = [];
const cancels: Array<{ sessionId: string }> = [];

function fakeProvider() {
    let n = 0;
    const model = {
        connection: null as null | { prompt: (p: { sessionId: string | null }) => Promise<unknown>; cancel: (p: { sessionId: string }) => Promise<void> },
        sessionId: null as string | null,
        async connectClient() {
            if (this.connection) return;
            n++;
            this.sessionId = `sess-${n}`;
            this.connection = {
                prompt: () => {
                    let resolve!: (v: unknown) => void;
                    const promise = new Promise(r => (resolve = r));
                    prompts.push({ promise, resolve });
                    return promise;
                },
                cancel: async (p: { sessionId: string }) => {
                    cancels.push(p);
                },
            };
        },
        async doStream(_options: { abortSignal?: AbortSignal }) {
            await this.connectClient();
            void this.connection!.prompt({ sessionId: this.sessionId });
            return { stream: null };
        },
    };
    return {
        model,
        languageModel: () => model,
        initSession: async () => {
            await model.connectClient();
            return {};
        },
        cleanup: vi.fn(),
    };
}

vi.mock('@mcpc-tech/acp-ai-provider', () => ({ createACPProvider: vi.fn(() => fakeProvider()) }));

import { ACP_IDLE_TTL_MS, ACP_MAX_IDLE_SESSIONS, ACP_MIN_IDLE_FOR_CAP_MS, acpSessionManager, type ACPSessionConfig } from './acp-session-manager';

const config = (cwd = '/tmp/w'): ACPSessionConfig => ({ command: 'codex-acp', args: [], cwd, mcpServers: [] });

async function flush() {
    for (let i = 0; i < 5; i++) await Promise.resolve();
}

beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-11-07T00:00:00Z'));
    prompts.length = 0;
    cancels.length = 0;
});

afterEach(async () => {
    await acpSessionManager.cleanupAllSessions();
    disposeAcpProvider.mockClear();
    vi.useRealTimers();
});

describe('idle reaping', () => {
    it('kills an agent left idle past the TTL — a finished run does not keep its codex tree', async () => {
        const provider = await acpSessionManager.getOrCreateSession('run-1', 'codex', config());
        vi.advanceTimersByTime(ACP_IDLE_TTL_MS - 1000);
        acpSessionManager.reapIdleSessions();
        expect(acpSessionManager.hasSession('run-1', 'codex')).toBe(true);
        vi.advanceTimersByTime(1000);
        acpSessionManager.reapIdleSessions();
        expect(disposeAcpProvider).toHaveBeenCalledWith(provider, expect.anything());
        expect(acpSessionManager.hasSession('run-1', 'codex')).toBe(false);
    });

    it('the periodic sweep does it without anyone asking', async () => {
        await acpSessionManager.getOrCreateSession('run-2', 'codex', config());
        vi.advanceTimersByTime(ACP_IDLE_TTL_MS + 60_000);
        expect(acpSessionManager.hasSession('run-2', 'codex')).toBe(false);
    });

    it('never reaps an agent with a prompt in flight, however long it runs', async () => {
        const provider = await acpSessionManager.getOrCreateSession('long', 'codex', config());
        await (provider.languageModel() as unknown as { doStream: (o: object) => Promise<unknown> }).doStream({});
        vi.advanceTimersByTime(ACP_IDLE_TTL_MS * 5);
        expect(acpSessionManager.hasSession('long', 'codex')).toBe(true);
        expect(disposeAcpProvider).not.toHaveBeenCalled();

        // Once the turn ends, the idle clock starts from then.
        prompts[0].resolve({ stopReason: 'end_turn' });
        await flush();
        vi.advanceTimersByTime(ACP_IDLE_TTL_MS - 1000);
        acpSessionManager.reapIdleSessions();
        expect(acpSessionManager.hasSession('long', 'codex')).toBe(true);
        vi.advanceTimersByTime(1000);
        acpSessionManager.reapIdleSessions();
        expect(acpSessionManager.hasSession('long', 'codex')).toBe(false);
    });

    it('reusing a session restarts its idle clock', async () => {
        await acpSessionManager.getOrCreateSession('chat', 'codex', config());
        vi.advanceTimersByTime(ACP_IDLE_TTL_MS - 1000);
        await acpSessionManager.getOrCreateSession('chat', 'codex', config());
        vi.advanceTimersByTime(2000);
        acpSessionManager.reapIdleSessions();
        expect(acpSessionManager.hasSession('chat', 'codex')).toBe(true);
    });

    it('keeps at most the cap of idle agents warm, oldest out first', async () => {
        const total = ACP_MAX_IDLE_SESSIONS + 2;
        for (let i = 0; i < total; i++) {
            await acpSessionManager.getOrCreateSession(`t${i}`, 'codex', config());
            vi.advanceTimersByTime(1000);
        }
        vi.advanceTimersByTime(ACP_MIN_IDLE_FOR_CAP_MS);
        acpSessionManager.reapIdleSessions();
        const alive = Array.from({ length: total }, (_, i) => acpSessionManager.hasSession(`t${i}`, 'codex'));
        expect(alive).toEqual([false, false, ...Array(ACP_MAX_IDLE_SESSIONS).fill(true)]);
    });

    it('the cap never takes an agent that was just created (its first prompt may still be starting)', async () => {
        for (let i = 0; i < ACP_MAX_IDLE_SESSIONS + 3; i++) {
            await acpSessionManager.getOrCreateSession(`n${i}`, 'codex', config());
        }
        expect(acpSessionManager.reapIdleSessions()).toEqual([]);
    });
});

describe('stop', () => {
    it('an aborted turn sends session/cancel to the agent', async () => {
        const provider = await acpSessionManager.getOrCreateSession('dispatch', 'codex', config());
        const ac = new AbortController();
        await (provider.languageModel() as unknown as { doStream: (o: object) => Promise<unknown> }).doStream({ abortSignal: ac.signal });
        ac.abort();
        expect(cancels).toEqual([{ sessionId: 'sess-1' }]);
        expect(disposeAcpProvider).not.toHaveBeenCalled();
    });

    it('an agent that ignores session/cancel is killed', async () => {
        const provider = await acpSessionManager.getOrCreateSession('stubborn', 'codex', config());
        const ac = new AbortController();
        await (provider.languageModel() as unknown as { doStream: (o: object) => Promise<unknown> }).doStream({ abortSignal: ac.signal });
        ac.abort();
        vi.advanceTimersByTime(10_000);
        expect(disposeAcpProvider).toHaveBeenCalledWith(provider, expect.anything());
        expect(acpSessionManager.hasSession('stubborn', 'codex')).toBe(false);
    });

    it('an agent that honours session/cancel keeps its session', async () => {
        const provider = await acpSessionManager.getOrCreateSession('polite', 'codex', config());
        const ac = new AbortController();
        await (provider.languageModel() as unknown as { doStream: (o: object) => Promise<unknown> }).doStream({ abortSignal: ac.signal });
        ac.abort();
        prompts[0].resolve({ stopReason: 'cancelled' });
        await flush();
        vi.advanceTimersByTime(10_000);
        expect(acpSessionManager.hasSession('polite', 'codex')).toBe(true);
    });
});

describe('teardown', () => {
    it('quit kills every agent tree immediately', async () => {
        await acpSessionManager.getOrCreateSession('a', 'codex', config());
        await acpSessionManager.getOrCreateSession('b', 'codex', config());
        await acpSessionManager.cleanupAllSessions();
        expect(disposeAcpProvider).toHaveBeenCalledTimes(2);
        for (const call of disposeAcpProvider.mock.calls) expect(call[1]).toMatchObject({ immediate: true });
    });

    it('a cwd change disposes the old agent tree, not provider.cleanup()', async () => {
        const old = await acpSessionManager.getOrCreateSession('cwd', 'codex', config('/tmp/a'));
        await acpSessionManager.getOrCreateSession('cwd', 'codex', config('/tmp/b'));
        expect(disposeAcpProvider).toHaveBeenCalledWith(old, expect.anything());
        expect((old as unknown as { cleanup: ReturnType<typeof vi.fn> }).cleanup).not.toHaveBeenCalled();
    });
});
