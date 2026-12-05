import { describe, expect, it } from 'vitest';
import { RaftStatusReporter, raftStatusEvent, raftToolName } from './raft-status';

describe('raft status', () => {
    it('an event carries a unique id, a time and a short one-line detail', () => {
        const now = new Date('2026-12-05T10:00:00Z');
        const a = raftStatusEvent({ status: 'working', detail: 'Running\n Bash', hookEventName: 'PreToolUse', toolName: 'Bash' }, now);
        const b = raftStatusEvent({ status: 'working' }, now);
        expect(a).toMatchObject({ schema: 'raft-activity.v1', status: 'working', occurredAt: now.toISOString(), detail: 'Running Bash', hookEventName: 'PreToolUse', toolName: 'Bash' });
        expect(a.eventId).not.toBe(b.eventId);
        expect(b).not.toHaveProperty('detail');
        expect((raftStatusEvent({ status: 'error', detail: 'x'.repeat(500) }).detail as string).length).toBe(200);
    });

    it('names the tool of a streamed part', () => {
        expect(raftToolName({ type: 'tool-Bash' })).toBe('Bash');
        expect(raftToolName({ type: 'tool-invocation', toolInvocation: { toolName: 'Read' } })).toBe('Read');
        expect(raftToolName({ type: 'dynamic-tool', toolName: 'mcp__x' })).toBe('mcp__x');
        expect(raftToolName({ type: 'text' })).toBeNull();
        expect(raftToolName({ type: 'reasoning' })).toBeNull();
        expect(raftToolName(null)).toBeNull();
    });

    it('posts to the activity ingest in order, batching what came in while a request was in flight', async () => {
        const calls: { url: string; auth: string; body: any }[] = [];
        let release: () => void = () => {};
        let first = true;
        const fetchImpl = async (url: string, init: { headers: Record<string, string>; body: string }) => {
            calls.push({ url, auth: init.headers.authorization, body: JSON.parse(init.body) });
            if (first) {
                first = false;
                await new Promise<void>(r => (release = r));
            }
            return { ok: true, status: 200 };
        };
        const r = new RaftStatusReporter('https://api.raft.build/', 'sk_agent_x', fetchImpl);
        r.report({ status: 'thinking', hookEventName: 'UserPromptSubmit' });
        r.report({ status: 'working', detail: 'Running Bash', hookEventName: 'PreToolUse', toolName: 'Bash' });
        r.report({ status: 'working', detail: 'Running Bash' }); // same status, no hook: dropped
        r.report({ status: 'online', hookEventName: 'Stop' });
        release();
        await r.idle();
        expect(calls).toHaveLength(2);
        expect(calls[0].url).toBe('https://api.raft.build/internal/agent-api/activity');
        expect(calls[0].auth).toBe('Bearer sk_agent_x');
        expect(calls[0].body.schema).toBe('raft-agent-activity-ingest.v1');
        expect(calls[0].body.events.map((e: any) => e.status)).toEqual(['thinking']);
        expect(calls[1].body.events.map((e: any) => e.status)).toEqual(['working', 'online']);
    });

    it('a failed report never throws', async () => {
        const r = new RaftStatusReporter('https://raft.test', 'k', async () => {
            throw new Error('offline');
        });
        r.report({ status: 'online' });
        await expect(r.idle()).resolves.toBeUndefined();
    });
});
