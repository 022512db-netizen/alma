import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { hasLivePendingSubagents, parsePendingSubagents } from './subagents-active';

describe('subagents-active', () => {
    const T0 = Date.parse('2026-12-15T12:00:00.000Z');
    const ts = new Date(T0 - 5_000).toISOString();

    it('tracks Claude background Agent until task-notification or meta finished or stale', () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-subactive-'));
        const session = path.join(dir, 'sess-1.jsonl');
        const lines = [
            JSON.stringify({
                type: 'assistant',
                uuid: 'a1',
                timestamp: ts,
                message: {
                    role: 'assistant',
                    content: [{ type: 'tool_use', id: 'tu_bg', name: 'Agent', input: { description: 'Dig', prompt: 'p', run_in_background: true } }],
                },
            }),
            JSON.stringify({
                type: 'user',
                uuid: 'u1',
                timestamp: ts,
                message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: 'tu_bg', content: 'Async agent launched' }] },
                toolUseResult: { isAsync: true, status: 'async_launched', agentId: 'ag1' },
            }),
        ];

        const pending = parsePendingSubagents('claude', lines, T0);
        expect(pending).toHaveLength(1);
        expect(pending[0].callId).toBe('tu_bg');
        expect(hasLivePendingSubagents('claude', session, pending, T0)).toBe(true);

        // Background bash notification must not clear the Agent subagent.
        const bashNotif = JSON.stringify({
            type: 'user',
            uuid: 'u2',
            timestamp: ts,
            message: { role: 'user', content: '<task-notification><task-id>b1</task-id><summary>Background command "test" completed</summary></task-notification>' },
        });
        expect(parsePendingSubagents('claude', [...lines, bashNotif], T0)).toHaveLength(1);

        // Matching task-notification clears it.
        const doneNotif = JSON.stringify({
            type: 'user',
            uuid: 'u3',
            timestamp: ts,
            message: { role: 'user', content: '<task-notification><tool-use-id>tu_bg</tool-use-id><task-id>ag1</task-id><status>completed</status></task-notification>' },
        });
        expect(parsePendingSubagents('claude', [...lines, doneNotif], T0)).toHaveLength(0);

        // An agent that ended while the turn was still going is told in a
        // queued_command attachment, never a user message (Discord: Ian).
        const midTurn = JSON.stringify({
            type: 'attachment',
            timestamp: ts,
            attachment: {
                type: 'queued_command',
                commandMode: 'task-notification',
                prompt: '<task-notification>\n<task-id>ag1</task-id>\n<tool-use-id>tu_bg</tool-use-id>\n<status>completed</status>\n</task-notification>',
            },
        });
        expect(parsePendingSubagents('claude', [...lines, midTurn], T0)).toHaveLength(0);
        // Another attachment holding the same words is not that notice.
        const hook = JSON.stringify({ type: 'attachment', timestamp: ts, attachment: { type: 'hook_success', content: '<task-notification><tool-use-id>tu_bg</tool-use-id></task-notification>' } });
        expect(parsePendingSubagents('claude', [...lines, hook], T0)).toHaveLength(1);

        // Sidecar meta/jsonl check.
        const subDir = path.join(dir, 'sess-1', 'subagents');
        fs.mkdirSync(subDir, { recursive: true });
        const metaFile = path.join(subDir, 'agent-ag1.meta.json');
        const subFile = path.join(subDir, 'agent-ag1.jsonl');
        fs.writeFileSync(metaFile, JSON.stringify({ toolUseId: 'tu_bg', finished: false }));
        fs.writeFileSync(subFile, '{}\n');
        const freshSec = (T0 - 2_000) / 1000;
        fs.utimesSync(subFile, freshSec, freshSec);
        expect(hasLivePendingSubagents('claude', session, pending, T0)).toBe(true);

        fs.writeFileSync(metaFile, JSON.stringify({ toolUseId: 'tu_bg', finished: true }));
        expect(hasLivePendingSubagents('claude', session, pending, T0)).toBe(false);

        fs.writeFileSync(metaFile, JSON.stringify({ toolUseId: 'tu_bg', finished: false }));
        const staleSec = (T0 - 35 * 60_000) / 1000;
        fs.utimesSync(subFile, staleSec, staleSec);
        expect(hasLivePendingSubagents('claude', session, pending, T0)).toBe(false);
    });

    it('tracks pi subagents:record running vs completed', () => {
        const running = [
            JSON.stringify({ type: 'custom', customType: 'subagents:record', timestamp: T0 - 5_000, data: { id: 'ag1', status: 'running', startedAt: T0 - 5_000 } }),
        ];
        const pending = parsePendingSubagents('pi', running, T0);
        expect(pending).toHaveLength(1);
        expect(hasLivePendingSubagents('pi', '', pending, T0)).toBe(true);

        const completed = [
            ...running,
            JSON.stringify({ type: 'custom', customType: 'subagents:record', timestamp: T0 - 1_000, data: { id: 'ag1', status: 'completed' } }),
        ];
        expect(parsePendingSubagents('pi', completed, T0)).toHaveLength(0);
    });

    it('tracks agy invoke_subagent until message or restart notice', () => {
        const lines = [
            JSON.stringify({ step_index: 1, type: 'PLANNER_RESPONSE', created_at: ts, tool_calls: [{ name: 'invoke_subagent', args: { Role: 'Worker' } }] }),
            JSON.stringify({ step_index: 2, type: 'GENERIC', created_at: ts, status: 'DONE', content: '{"conversationId":"sub-1"}' }),
            JSON.stringify({ step_index: 3, type: 'PLANNER_RESPONSE', created_at: ts, content: 'Launched.' }),
        ];
        const pending = parsePendingSubagents('agy', lines, T0);
        expect(pending).toHaveLength(1);
        expect(hasLivePendingSubagents('agy', '', pending, T0)).toBe(true);

        const doneMsg = JSON.stringify({ step_index: 4, type: 'SYSTEM_MESSAGE', created_at: ts, content: `[Message] timestamp=${ts} sender=sub-1 content=Done` });
        expect(parsePendingSubagents('agy', [...lines, doneMsg], T0)).toHaveLength(0);
    });

    it('tracks Codex spawn_agent until close_agent or subagent_notification', () => {
        const lines = [
            JSON.stringify({ type: 'response_item', timestamp: ts, payload: { type: 'function_call', name: 'spawn_agent', call_id: 'c1', arguments: '{}' } }),
            JSON.stringify({ type: 'response_item', timestamp: ts, payload: { type: 'function_call_output', call_id: 'c1', output: '{"agent_id":"sub-cx"}' } }),
        ];
        const pending = parsePendingSubagents('codex', lines, T0);
        expect(pending).toHaveLength(1);
        expect(hasLivePendingSubagents('codex', '', pending, T0)).toBe(true);

        const closeLine = JSON.stringify({
            type: 'response_item',
            timestamp: ts,
            payload: { type: 'function_call', name: 'close_agent', call_id: 'c2', arguments: '{"id":"sub-cx"}' },
        });
        expect(parsePendingSubagents('codex', [...lines, closeLine], T0)).toHaveLength(0);
    });

    // agy's arguments are JSON text, and an agent can stop without a message of
    // its own (Discord: eon lee — "Working" for 30 minutes after the end).
    it('lets go of an agy agent that answered, was killed, was canceled or went idle', () => {
        let step = 0;
        const line = (o: Record<string, unknown>) => JSON.stringify({ step_index: step++, created_at: new Date(T0).toISOString(), ...o });
        const call = (name: string, args: Record<string, string>, content: string) => [
            line({ type: 'PLANNER_RESPONSE', tool_calls: [{ name, args }] }),
            line({ type: 'GENERIC', status: 'DONE', content }),
        ];
        const says = (sender: string, content: string) =>
            line({ type: 'SYSTEM_MESSAGE', content: `[Message] timestamp=2026-12-23T12:00:00Z sender=${sender} priority=LOW content=${content}` });
        const ids = (l: string[]) => parsePendingSubagents('agy', l, T0).map(p => p.agentId);

        const report = [says('a7f5', 'Run it'), ...call('send_message', { Recipient: '"a7f5"' }, 'Message sent')];
        expect(ids(report)).toEqual([]);
        const lines = [...report, ...call('send_message', { Recipient: '"8d5e"' }, 'Message sent')];
        expect(ids(lines)).toEqual(['8d5e']);
        for (const end of [
            [says('8d5e', 'Done')],
            call('manage_subagents', { Action: '"kill"', ConversationIds: '["8d5e"]' }, 'ok'),
            call('manage_subagents', { Action: '"kill_all"' }, 'ok'),
            [says('system', 'Subagent "8d5e" has been explicitly canceled by the user and will be idle until you send a message to it directly.')],
            [says('system', 'Subagent 8d5e has gone idle. This was the most recent response: Done')],
            [says('system', 'Subagent Researcher (8d5e) went idle without reporting anything back.')],
        ]) expect(ids([...lines, ...end])).toEqual([]);
        expect(ids([...lines, says('system', 'Subagent 77aa has gone idle.')])).toEqual(['8d5e']);
    });

    it('checks agyDirs and codexHomes child transcripts for done state', () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'sub-active-dirs-'));
        try {
            const agyId = '11111111-1111-4111-8111-111111111111';
            const agyFile = path.join(dir, 'agy', 'brain', agyId, '.system_generated', 'logs', 'transcript.jsonl');
            fs.mkdirSync(path.dirname(agyFile), { recursive: true });
            fs.writeFileSync(agyFile, '{}\n');
            const agyPending = parsePendingSubagents(
                'agy',
                [
                    JSON.stringify({ step_index: 1, type: 'PLANNER_RESPONSE', created_at: ts, tool_calls: [{ name: 'invoke_subagent', args: {} }] }),
                    JSON.stringify({ step_index: 2, type: 'GENERIC', created_at: ts, status: 'DONE', content: `{"conversationId":"${agyId}"}` }),
                ],
                T0
            );
            const agyNow = fs.statSync(agyFile).mtimeMs;
            expect(
                hasLivePendingSubagents('agy', '', agyPending, agyNow, {
                    agyDirs: () => [path.join(dir, 'agy')],
                    isSubagentTranscriptDone: () => true,
                })
            ).toBe(false);

            const cxId = '22222222-2222-4222-8222-222222222222';
            const cxFile = path.join(dir, 'codex', 'sessions', '2026', '12', '15', `rollout-2026-12-15T12-00-00-${cxId}.jsonl`);
            fs.mkdirSync(path.dirname(cxFile), { recursive: true });
            fs.writeFileSync(cxFile, '{}\n');
            const cxPending = parsePendingSubagents(
                'codex',
                [
                    JSON.stringify({ type: 'response_item', timestamp: ts, payload: { type: 'function_call', name: 'spawn_agent', call_id: 'c1', arguments: '{}' } }),
                    JSON.stringify({ type: 'response_item', timestamp: ts, payload: { type: 'function_call_output', call_id: 'c1', output: `{"agent_id":"${cxId}"}` } }),
                ],
                T0
            );
            const cxNow = fs.statSync(cxFile).mtimeMs;
            expect(
                hasLivePendingSubagents('codex', '', cxPending, cxNow, {
                    codexHomes: () => [path.join(dir, 'codex')],
                    isSubagentTranscriptDone: () => true,
                })
            ).toBe(false);
        } finally {
            fs.rmSync(dir, { recursive: true, force: true });
        }
    });
});
