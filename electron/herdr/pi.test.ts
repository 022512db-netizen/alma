import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, describe, expect, it } from 'vitest';
import { HerdrImageStore, HerdrTranscript, findPiTranscript, piTool, type HerdrChatItem } from './transcript';

const PIXEL = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==';

const dirs: string[] = [];

function tmp(): string {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-pi-'));
    dirs.push(dir);
    return dir;
}

function msg(id: string, message: Record<string, unknown>): string {
    return JSON.stringify({ type: 'message', id, parentId: null, timestamp: '2026-10-29T01:00:00.000Z', message });
}

function writeSession(...lines: string[]): HerdrTranscript {
    const dir = tmp();
    const file = path.join(dir, 's.jsonl');
    fs.writeFileSync(file, lines.join('\n') + '\n');
    return new HerdrTranscript(file, new HerdrImageStore(path.join(dir, 'img')), false, 'pi');
}

afterEach(() => {
    for (const dir of dirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
});

describe('pi sessions', () => {
    it('reads messages, tool calls and their results', () => {
        const t = writeSession(
            JSON.stringify({ type: 'session', version: 3, id: 'abc', timestamp: '2026-10-29T01:00:00.000Z', cwd: '/x' }),
            JSON.stringify({ type: 'model_change', id: 'm', parentId: null, timestamp: '2026-10-29T01:00:00.000Z' }),
            msg('s0', { role: 'system', content: [{ type: 'text', text: 'you are pi' }] }),
            msg('u1', { role: 'user', content: [{ type: 'text', text: 'list files' }, { type: 'image', data: PIXEL, mimeType: 'image/png' }], timestamp: 1 }),
            msg('a1', {
                role: 'assistant',
                content: [
                    { type: 'thinking', thinking: 'easy' },
                    { type: 'text', text: 'Sure.' },
                    { type: 'toolCall', id: 'c1', name: 'bash', arguments: { command: 'ls -la' } },
                ],
            }),
            msg('r1', { role: 'toolResult', toolCallId: 'c1', toolName: 'bash', content: [{ type: 'text', text: 'a.txt' }], isError: false }),
            msg('a2', { role: 'assistant', content: [], stopReason: 'error', errorMessage: 'rate limited' }),
            msg('b1', { role: 'bashExecution', command: 'git status', output: 'clean', exitCode: 1, cancelled: false, truncated: false }),
            JSON.stringify({ type: 'compaction', id: 'k1', parentId: null, timestamp: '2026-10-29T01:00:00.000Z', summary: 's' })
        );
        const items = t.readBefore(-1, 100).items;
        expect(items.map(i => i.kind).join(',')).toBe('user,thinking,assistant,tool,notice,tool,notice');
        expect(items[0].text).toBe('list files');
        expect(items[0].images).toHaveLength(1);
        expect(items[3].tool).toMatchObject({ id: 'c1', name: 'Bash', summary: 'ls -la', result: 'a.txt', done: true });
        expect(items[3].tool!.is_error).toBeUndefined();
        expect(items[4].text).toBe('rate limited');
        expect(items[5].tool).toMatchObject({ name: 'Bash', input: { command: 'git status' }, result: 'clean', is_error: true, done: true });
        expect(items[6].text).toBe('Context compacted');
        expect(t.pendingQueue()).toEqual([]);
    });

    it('attaches a result that arrives in a later read', () => {
        const t = writeSession(msg('a1', { role: 'assistant', content: [{ type: 'toolCall', id: 'c1', name: 'read', arguments: { path: '/a.ts' } }] }));
        const tools = new Map<string, HerdrChatItem>();
        const first = t.readFrom(0, tools);
        expect(first.items[0].tool).toMatchObject({ name: 'Read', summary: '/a.ts', done: false });
        fs.appendFileSync(t.path, msg('r1', { role: 'toolResult', toolCallId: 'c1', content: [{ type: 'text', text: 'nope' }], isError: true }) + '\n');
        const next = t.readFrom(first.offset, tools);
        expect(next.items).toHaveLength(1);
        expect(next.items[0].id).toBe('a1');
        expect(next.items[0].tool).toMatchObject({ result: 'nope', is_error: true, done: true });
    });

    it('gives pi tools the names and inputs of Claude Code tools', () => {
        expect(piTool('edit', { path: '/a', edits: [{ oldText: 'x', newText: 'y' }] })).toEqual({
            name: 'Edit',
            input: { file_path: '/a', old_string: 'x', new_string: 'y' },
        });
        expect(piTool('edit', { path: '/a', edits: [{ oldText: 'x', newText: 'y' }, { oldText: 'p', newText: 'q' }] })).toEqual({
            name: 'MultiEdit',
            input: { file_path: '/a', edits: [{ old_string: 'x', new_string: 'y' }, { old_string: 'p', new_string: 'q' }] },
        });
        expect(piTool('write', { path: '/a', content: 'c' })).toEqual({ name: 'Write', input: { file_path: '/a', content: 'c' } });
        expect(piTool('find', { pattern: '*.ts' }).name).toBe('Glob');
        expect(piTool('mcp', { q: 1 })).toEqual({ name: 'mcp', input: { q: 1 } });
    });

    it('finds the session file by path or by ID, only under pi sessions', () => {
        const home = tmp();
        const dir = path.join(home, '.pi', 'agent', 'sessions', '--Users-me-proj--');
        fs.mkdirSync(dir, { recursive: true });
        const id = '019a2b3c-4d5e-7f00-8a9b-0c1d2e3f4a5b';
        const file = path.join(dir, `2026-10-29T01-00-00-000Z_${id}.jsonl`);
        fs.writeFileSync(file, '');
        const real = fs.realpathSync(file);
        expect(findPiTranscript('path', file, home)).toBe(real);
        expect(findPiTranscript('id', id, home)).toBe(path.join(dir, `2026-10-29T01-00-00-000Z_${id}.jsonl`));
        expect(findPiTranscript('id', 'ffff', home)).toBeNull();
        const outside = path.join(home, 'other.jsonl');
        fs.writeFileSync(outside, '');
        expect(findPiTranscript('path', outside, home)).toBeNull();
        expect(findPiTranscript('path', path.join(dir, '..', '..', '..', '..', 'other.jsonl'), home)).toBeNull();
    });
});
