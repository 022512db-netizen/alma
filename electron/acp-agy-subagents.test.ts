import { describe, expect, it } from 'vitest';
import { AGY_SUBAGENT_TASK_PREFIX, AgySubagentFolder, agyCallPrefix, agyToolTitle, oneLineTitle } from './acp-agy-subagents';

const MAIN = '11111111-1111-1111-1111-111111111111';
const SUB = '22222222-2222-2222-2222-222222222222';

describe('agy subagent tool calls (Discord: GuanM)', () => {
    it('reads the conversation prefix of a call id', () => {
        expect(agyCallPrefix(`${SUB}:3`)).toBe(SUB);
        expect(agyCallPrefix('toolu_01')).toBe('');
        expect(agyCallPrefix(':3')).toBe('');
    });

    it('folds a subagent’s calls under one Task, opened before its first call', () => {
        const f = new AgySubagentFolder();
        expect(f.fold('s1', { sessionUpdate: 'tool_call', toolCallId: `${MAIN}:1`, title: 'Browser subagent', status: 'in_progress' })).toEqual({
            updates: [{ sessionUpdate: 'tool_call', toolCallId: `${MAIN}:1`, title: 'Browser subagent', status: 'in_progress' }],
        });
        const first = f.fold('s1', { sessionUpdate: 'tool_call', toolCallId: `${SUB}:1`, title: 'Read a.ts', status: 'in_progress' });
        const task = `${AGY_SUBAGENT_TASK_PREFIX}${SUB}`;
        expect(first.parent).toEqual([`${SUB}:1`, task]);
        expect(first.updates).toHaveLength(2);
        expect(first.updates[0]).toMatchObject({ sessionUpdate: 'tool_call', toolCallId: task, title: 'Task', rawInput: { description: 'Browser subagent' } });
        expect(first.updates[1]).toMatchObject({ toolCallId: `${SUB}:1` });

        // Its later calls and updates reuse the Task.
        const second = f.fold('s1', { sessionUpdate: 'tool_call_update', toolCallId: `${SUB}:1`, status: 'completed' });
        expect(second.parent).toEqual([`${SUB}:1`, task]);
        expect(second.updates).toHaveLength(1);

        // The launching main call finishing leaves the Task running: the
        // subagent may work on in the background; the turn's end settles it.
        const done = f.fold('s1', { sessionUpdate: 'tool_call_update', toolCallId: `${MAIN}:1`, status: 'completed' });
        expect(done.parent).toBeUndefined();
        expect(done.updates).toHaveLength(1);
        const later = f.fold('s1', { sessionUpdate: 'tool_call', toolCallId: `${SUB}:2`, title: 'Read b.ts', status: 'in_progress' });
        expect(later.parent).toEqual([`${SUB}:2`, task]);
        expect(later.updates).toHaveLength(1);
    });

    it('names a background subagent after the invoke_subagent call that returned before it started', () => {
        const f = new AgySubagentFolder();
        f.fold('s1', { sessionUpdate: 'tool_call', toolCallId: `${MAIN}:1`, title: 'Codebase Researcher', status: 'in_progress' });
        f.fold('s1', { sessionUpdate: 'tool_call_update', toolCallId: `${MAIN}:1`, status: 'completed' });
        const first = f.fold('s1', { sessionUpdate: 'tool_call', toolCallId: `${SUB}:1`, title: 'Read a.ts', status: 'in_progress' });
        expect(first.updates[0]).toMatchObject({ toolCallId: `${AGY_SUBAGENT_TASK_PREFIX}${SUB}`, status: 'in_progress', rawInput: { description: 'Codebase Researcher' } });
        expect(first.updates).toHaveLength(2);
    });

    it('opens a new Task in a new turn for a subagent still calling', () => {
        const f = new AgySubagentFolder();
        f.fold('s1', { sessionUpdate: 'tool_call', toolCallId: `${MAIN}:1`, title: 'Launch', status: 'in_progress' });
        expect(f.fold('s1', { sessionUpdate: 'tool_call', toolCallId: `${SUB}:1`, title: 'a' }).parent?.[1]).toBe(`${AGY_SUBAGENT_TASK_PREFIX}${SUB}`);
        f.newTurn();
        const next = f.fold('s1', { sessionUpdate: 'tool_call', toolCallId: `${SUB}:2`, title: 'b' });
        expect(next.parent?.[1]).toBe(`${AGY_SUBAGENT_TASK_PREFIX}${SUB}~1`);
        expect(next.updates[0]).toMatchObject({ sessionUpdate: 'tool_call', toolCallId: `${AGY_SUBAGENT_TASK_PREFIX}${SUB}~1`, title: 'Task' });
    });

    it('takes a prefix naming the session as the main agent’s, even after a subagent', () => {
        const f = new AgySubagentFolder();
        expect(f.fold(MAIN, { sessionUpdate: 'tool_call', toolCallId: `${MAIN}:1`, title: 'x' }).parent).toBeUndefined();
        expect(f.fold(MAIN, { sessionUpdate: 'tool_call', toolCallId: `${SUB}:1`, title: 'y' }).parent?.[1]).toBe(`${AGY_SUBAGENT_TASK_PREFIX}${SUB}`);
        expect(f.fold(MAIN, { sessionUpdate: 'tool_call', toolCallId: `${MAIN}:2`, title: 'z' }).parent).toBeUndefined();
    });

    it('leaves a session whose calls all share one prefix alone', () => {
        const f = new AgySubagentFolder();
        for (let i = 1; i < 4; i++) {
            const u = { sessionUpdate: 'tool_call', toolCallId: `${MAIN}:${i}`, title: 'ls' };
            const r = f.fold('s', u);
            expect(r.updates).toEqual([u]);
            expect(r.parent).toBeUndefined();
        }
        const text = { sessionUpdate: 'agent_message_chunk', content: { type: 'text', text: 'hi' } };
        expect(f.fold('s', text).updates[0]).toBe(text);
    });

    it('titles a call by its toolSummary, else one cut line', () => {
        expect(agyToolTitle({ title: 'run_command', rawInput: { toolSummary: '"Listing the files"' } })).toBe('Listing the files');
        expect(agyToolTitle({ title: 'run_command', rawInput: { toolSummary: 'Build it' } })).toBe('Build it');
        expect(agyToolTitle({ title: 'cd /x && make\nmake test\nmake install' })).toBe('cd /x && make …');
        expect(agyToolTitle({ title: 'Read a.ts' })).toBeUndefined();
        const long = 'x'.repeat(300);
        expect(oneLineTitle(long)).toHaveLength(80);
        expect(oneLineTitle(long).endsWith('…')).toBe(true);
    });
});
