import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { findSubagentTranscript, readSubagentRun, resetSubagentRuns, SubagentTranscriptReader } from './acp-subagent-transcript';

// Discord (ferock): in Claude Code ACP mode a subagent's Task card showed
// "used 8 tools" and none of its thinking — acp-extension-claude drops a
// subagent's text and thinking. Claude Code keeps them in the subagent transcript.
describe('ACP subagent transcripts', () => {
    let home: string;
    let dir: string;
    const SESSION = '11111111-2222-3333-4444-555555555555';
    const assistant = (uuid: string, content: unknown[]) => JSON.stringify({ type: 'assistant', uuid, isSidechain: true, message: { content } }) + '\n';

    beforeEach(() => {
        home = fs.mkdtempSync(path.join(os.tmpdir(), 'acp-sub-'));
        dir = path.join(home, '.claude', 'projects', '-work-app', SESSION, 'subagents');
        fs.mkdirSync(dir, { recursive: true });
        fs.writeFileSync(path.join(dir, 'agent-a1.meta.json'), JSON.stringify({ toolUseId: 'toolu_other' }));
        fs.writeFileSync(path.join(dir, 'agent-a1.jsonl'), '');
        fs.writeFileSync(path.join(dir, 'agent-a2.meta.json'), JSON.stringify({ toolUseId: 'toolu_task' }));
    });
    afterEach(() => fs.rmSync(home, { recursive: true, force: true }));

    it('finds the transcript of the Task by its tool call id', () => {
        expect(findSubagentTranscript(SESSION, 'toolu_task', home)).toBeNull();
        fs.writeFileSync(path.join(dir, 'agent-a2.jsonl'), '');
        expect(findSubagentTranscript(SESSION, 'toolu_task', home)).toBe(path.join(dir, 'agent-a2.jsonl'));
        expect(findSubagentTranscript('../x', 'toolu_task', home)).toBeNull();
    });

    it('returns each thinking and text block once, in order, and waits for whole lines', () => {
        const file = path.join(dir, 'agent-a2.jsonl');
        fs.writeFileSync(
            file,
            JSON.stringify({ type: 'user', message: { content: 'do it' } }) +
                '\n' +
                assistant('u1', [
                    { type: 'thinking', thinking: 'First check the backend.' },
                    { type: 'tool_use', id: 't1', name: 'Bash', input: {} },
                ])
        );
        const reader = new SubagentTranscriptReader(SESSION, 'toolu_task', home);
        expect(reader.read(1000)).toEqual([{ key: 'u1:0', type: 'reasoning', text: 'First check the backend.' }]);
        expect(reader.read(2000)).toEqual([]);

        const next = assistant('u2', [
            { type: 'text', text: 'Deployed and verified.' },
            { type: 'text', text: '  ' },
        ]);
        fs.appendFileSync(file, next.slice(0, 20));
        expect(reader.read(3000)).toEqual([]);
        fs.appendFileSync(file, next.slice(20));
        expect(reader.read(4000)).toEqual([{ key: 'u2:0', type: 'text', text: 'Deployed and verified.' }]);
    });

    // Discord (Kotori0629): a background subagent goes on after the turn ends,
    // and its Task card showed nothing of what it did after that.
    it('reads a background run from its transcript, by the Task call id alone, as it grows', () => {
        resetSubagentRuns();
        const file = path.join(dir, 'agent-a2.jsonl');
        const user = (content: unknown[]) => JSON.stringify({ type: 'user', isSidechain: true, message: { content } }) + '\n';
        fs.writeFileSync(
            file,
            JSON.stringify({ type: 'user', message: { content: 'look around' } }) +
                '\n' +
                JSON.stringify({ type: 'api-request-blob', message: { content: [{ type: 'text', text: 'system prompt' }] } }) +
                '\n' +
                assistant('u1', [{ type: 'thinking', thinking: 'List first.' }]) +
                assistant('u2', [{ type: 'tool_use', id: 'toolu_ls', name: 'Bash', input: { command: 'ls' } }])
        );
        const t0 = Date.now();
        let run = readSubagentRun('toolu_task', t0, home, t0);
        expect(run.found).toBe(true);
        expect(run.finished).toBe(false);
        expect(run.parts).toEqual([
            { type: 'reasoning', text: 'List first.' },
            { type: 'dynamic-tool', toolName: 'Bash', toolCallId: 'toolu_ls', state: 'input-available', input: { command: 'ls' } },
        ]);

        fs.appendFileSync(file, user([{ type: 'tool_result', tool_use_id: 'toolu_ls', content: [{ type: 'text', text: 'a.txt' }] }]) + assistant('u3', [{ type: 'text', text: 'Found a.txt.' }]));
        fs.writeFileSync(path.join(dir, 'agent-a2.meta.json'), JSON.stringify({ toolUseId: 'toolu_task', finished: true }));
        run = readSubagentRun('toolu_task', t0, home, t0 + 3000);
        expect(run.finished).toBe(true);
        expect(run.parts[1]).toMatchObject({ state: 'output-available', output: 'a.txt' });
        expect(run.parts[2]).toEqual({ type: 'text', text: 'Found a.txt.' });

        // Unknown ids and ids that are not ids find nothing.
        expect(readSubagentRun('toolu_none', t0, home, t0).found).toBe(false);
        expect(readSubagentRun('../x', 0, home, t0).found).toBe(false);
        resetSubagentRuns();
    });

    it('skips subagent folders older than the message', () => {
        resetSubagentRuns();
        fs.writeFileSync(path.join(dir, 'agent-a2.jsonl'), assistant('u1', [{ type: 'text', text: 'hi' }]));
        const old = new Date(Date.now() - 3_600_000);
        fs.utimesSync(dir, old, old);
        expect(readSubagentRun('toolu_task', Date.now(), home).found).toBe(false);
        resetSubagentRuns();
        expect(readSubagentRun('toolu_task', 0, home).parts).toEqual([{ type: 'text', text: 'hi' }]);
        resetSubagentRuns();
    });
});
