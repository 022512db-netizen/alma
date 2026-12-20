/**
 * With 200K set on a Claude Code model, the bundled Claude Code (2.1.197)
 * ignored CLAUDE_CODE_AUTO_COMPACT_WINDOW and a thread grew to 305,922
 * tokens (Discord: xiaoyumuxi). Past the set window, the next prompt is
 * preceded by /compact.
 */
import { describe, expect, it, vi } from 'vitest';
import { acpCompactDue, acpCompactWindowOf, acpUsedOf } from './acp-compact-guard';
import { cancelAcpPrompt, guardAcpModel } from './acp-turn-guard';

function deferred<T = unknown>() {
    let resolve!: (v: T) => void;
    const promise = new Promise<T>(res => {
        resolve = res;
    });
    return { promise, resolve };
}

function fakeModel() {
    const sent: Array<{ params: any; d: ReturnType<typeof deferred> }> = [];
    const connection = {
        prompt: vi.fn((params: any) => {
            const d = deferred();
            sent.push({ params, d });
            return d.promise;
        }),
        cancel: vi.fn(async () => {}),
    };
    const model = {
        connection,
        async connectClient() {},
        async doStream(_options: { abortSignal?: AbortSignal }) {
            const result = connection.prompt({ sessionId: 's1', prompt: [{ type: 'text', text: 'hi' }] });
            return { stream: 'stream', result };
        },
    };
    return { model, sent };
}

const flush = () => new Promise(r => setTimeout(r, 0));

describe('acp-compact-guard', () => {
    it('reads the window and the context, and is due at 90% of the window', () => {
        expect(acpCompactWindowOf({ CLAUDE_CODE_AUTO_COMPACT_WINDOW: '200000' })).toBe(200_000);
        expect(acpCompactWindowOf({ CLAUDE_CODE_AUTO_COMPACT_WINDOW: '200k' })).toBe(200_000);
        expect(acpCompactWindowOf({ CLAUDE_CODE_AUTO_COMPACT_WINDOW: '1M' })).toBe(1_000_000);
        expect(acpCompactWindowOf({ CLAUDE_CODE_AUTO_COMPACT_WINDOW: 'auto' })).toBeUndefined();
        expect(acpCompactWindowOf(undefined)).toBeUndefined();
        expect(acpUsedOf({ sessionUpdate: 'usage_update', used: 305_922, size: 1_000_000 })).toBe(305_922);
        expect(acpUsedOf({ sessionUpdate: 'usage_update', used: 0 })).toBe(0);
        expect(acpUsedOf({ sessionUpdate: 'agent_message_chunk' })).toBeUndefined();
        expect(acpCompactDue(305_922, 200_000)).toBe(true);
        expect(acpCompactDue(180_000, 200_000)).toBe(true);
        expect(acpCompactDue(150_000, 200_000)).toBe(false);
        expect(acpCompactDue(305_922, undefined)).toBe(false);
        expect(acpCompactDue(undefined, 200_000)).toBe(false);
    });

    it('sends /compact, then the prompt, as one turn', async () => {
        const { model, sent } = fakeModel();
        let due = true;
        guardAcpModel(model, { compactFirst: () => due });
        const out = (await model.doStream({})) as { result: Promise<unknown> };
        expect(sent).toHaveLength(1);
        expect(sent[0].params).toEqual({ sessionId: 's1', prompt: [{ type: 'text', text: '/compact' }] });
        due = false;
        sent[0].d.resolve({ stopReason: 'end_turn' });
        await flush();
        expect(sent).toHaveLength(2);
        expect(sent[1].params.prompt[0].text).toBe('hi');
        sent[1].d.resolve({ stopReason: 'end_turn', usage: { inputTokens: 1 } });
        expect(await out.result).toEqual({ stopReason: 'end_turn', usage: { inputTokens: 1 } });
    });

    it('sends the prompt even when /compact fails', async () => {
        const { model, sent } = fakeModel();
        guardAcpModel(model, { compactFirst: () => true });
        await model.doStream({});
        sent[0].d.resolve(Promise.reject(new Error('nope')));
        await flush();
        expect(sent).toHaveLength(2);
        expect(sent[1].params.prompt[0].text).toBe('hi');
    });

    it('a Stop during /compact keeps the prompt back', async () => {
        const { model, sent } = fakeModel();
        guardAcpModel(model, { compactFirst: () => true });
        const out = (await model.doStream({})) as { result: Promise<unknown> };
        expect(cancelAcpPrompt(model)).toBe(true);
        sent[0].d.resolve({ stopReason: 'cancelled' });
        expect(await out.result).toEqual({ stopReason: 'cancelled' });
        expect(sent).toHaveLength(1);
    });

    it('below the window the prompt goes alone', async () => {
        const { model, sent } = fakeModel();
        guardAcpModel(model, { compactFirst: () => false });
        await model.doStream({});
        expect(sent).toHaveLength(1);
        expect(sent[0].params.prompt[0].text).toBe('hi');
    });
});
