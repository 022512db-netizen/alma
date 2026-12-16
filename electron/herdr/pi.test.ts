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

    it("shows a /skill: message as the skill's name and what the user typed, not the whole SKILL.md (Discord: czr)", () => {
        const skill = '<skill name="czr-mode" location="C:\\Users\\c\\.pi\\agent\\skills\\czr-mode\\SKILL.md">\nReferences are relative to C:\\x.\n\n# czr mode\n\nA long body.\n</skill>';
        const t = writeSession(
            msg('u1', { role: 'user', content: [{ type: 'text', text: skill + '\n\nfix the build' }] }),
            msg('u2', { role: 'user', content: [{ type: 'text', text: skill }] })
        );
        const items = t.readBefore(-1, 100).items;
        expect(items.map(i => [i.id, i.kind, i.text, i.command])).toEqual([
            ['u1:skill', 'notice', '/skill:czr-mode', 'input'],
            ['u1', 'user', 'fix the build', undefined],
            ['u2:skill', 'notice', '/skill:czr-mode', 'input'],
        ]);
    });

    it('keeps the talk around a /skill: run and a model switch mid-session (X: @Oxidane1)', () => {
        const at = (n: number) => `2026-12-14T01:00:0${n}.000Z`;
        const skill = '<skill name="review" location="/Users/u/.pi/agent/skills/review/SKILL.md">\nReview the diff.\n</skill>';
        const t = writeSession(
            JSON.stringify({ type: 'session', version: 3, id: 'abc', timestamp: at(0), cwd: '/x' }),
            JSON.stringify({ type: 'model_change', id: 'm1', parentId: null, timestamp: at(0), provider: 'anthropic', modelId: 'claude-sonnet-4-5' }),
            JSON.stringify({ type: 'thinking_level_change', id: 'l1', parentId: 'm1', timestamp: at(0), thinkingLevel: 'medium' }),
            msg('u1', { role: 'user', content: [{ type: 'text', text: 'hi' }], timestamp: 1 }),
            msg('a1', { role: 'assistant', content: [{ type: 'text', text: 'Hello.' }], timestamp: 2, model: 'claude-sonnet-4-5' }),
            msg('u2', { role: 'user', content: [{ type: 'text', text: skill + '\n\nthe last commit' }], timestamp: 3 }),
            msg('a2', { role: 'assistant', content: [{ type: 'text', text: 'Looks fine.' }], timestamp: 4, model: 'claude-sonnet-4-5' }),
            JSON.stringify({ type: 'model_change', id: 'm2', parentId: 'a2', timestamp: at(5), provider: 'openai', modelId: 'gpt-5.2' }),
            JSON.stringify({ type: 'thinking_level_change', id: 'l2', parentId: 'm2', timestamp: at(5), thinkingLevel: 'high' }),
            msg('u3', { role: 'user', content: [{ type: 'text', text: 'again' }], timestamp: 6 }),
            msg('a3', { role: 'assistant', content: [{ type: 'text', text: 'Still fine.' }], timestamp: 7, model: 'gpt-5.2' })
        );
        const items = t.readBefore(-1, 100).items;
        expect(items.map(i => [i.kind, i.text])).toEqual([
            ['user', 'hi'],
            ['assistant', 'Hello.'],
            ['notice', '/skill:review'],
            ['user', 'the last commit'],
            ['assistant', 'Looks fine.'],
            ['user', 'again'],
            ['assistant', 'Still fine.'],
        ]);
        expect(t.agentSettings()).toMatchObject({ model: 'gpt-5.2', effort: 'high' });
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

    it("names a reply's items for its start time, as the reply being written has them", () => {
        const t = writeSession(
            msg('a1', {
                role: 'assistant',
                timestamp: 1764443264338,
                content: [
                    { type: 'thinking', thinking: 'hmm' },
                    { type: 'text', text: 'Done.' },
                ],
                stopReason: 'aborted',
            })
        );
        const done = t.readBefore(-1, 100).items;
        expect(done.map(i => i.id)).toEqual(['pi:1764443264338', 'pi:1764443264338:1', 'pi:1764443264338:aborted']);
        expect(done.every(i => i.streaming === undefined)).toBe(true);
        const live = t.parsePiLive({ role: 'assistant', timestamp: 1764443264338, content: [{ type: 'thinking', thinking: 'hm' }, { type: 'text', text: 'Do' }] } as never);
        expect(live.map(i => [i.id, i.kind, i.text, i.streaming])).toEqual([
            ['pi:1764443264338', 'thinking', 'hm', true],
            ['pi:1764443264338:1', 'assistant', 'Do', true],
        ]);
        expect(live[0].time).toBe(new Date(1764443264338).toISOString());
        expect(t.parsePiLive({ role: 'assistant', content: [{ type: 'text', text: 'x' }] } as never)).toEqual([]);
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

    it("draws omp's tools as Claude Code's, completed from their results", () => {
        expect(piTool('glob', { path: '*.py' })).toEqual({ name: 'Glob', input: { pattern: '*.py', path: undefined } });
        expect(piTool('read', { path: 'https://example.com' })).toEqual({ name: 'WebFetch', input: { url: 'https://example.com' } });
        expect(piTool('web_search', { query: 'q' })).toEqual({ name: 'WebSearch', input: { query: 'q' } });
        expect(piTool('edit', { input: '[src/a.txt#7F3A]\nPUT 2.=2:\n+two' })).toEqual({
            name: 'Edit',
            input: { file_path: 'src/a.txt', old_string: '', new_string: '' },
        });
        const t = writeSession(
            msg('a1', {
                role: 'assistant',
                content: [
                    { type: 'toolCall', id: 'c1', name: 'edit', arguments: { input: '[a.txt#7F3A]\nPUT 2.=2:\n+two' } },
                    { type: 'toolCall', id: 'c2', name: 'todo', arguments: { op: 'init', items: ['one', 'two'] } },
                    { type: 'toolCall', id: 'c3', name: 'read', arguments: { path: 'a.txt' } },
                ],
            }),
            msg('r1', {
                role: 'toolResult',
                toolCallId: 'c1',
                toolName: 'edit',
                content: [{ type: 'text', text: '[a.txt#396C]\n1:one\n2:two' }],
                details: { path: '/w/a.txt', oldText: 'one\nline\n', newText: 'one\ntwo\n', diff: '' },
            }),
            msg('r2', {
                role: 'toolResult',
                toolCallId: 'c2',
                toolName: 'todo',
                content: [{ type: 'text', text: 'Remaining items (2)' }],
                details: {
                    phases: [
                        {
                            name: 'Tasks',
                            tasks: [
                                { content: 'one', status: 'in_progress' },
                                { content: 'two', status: 'abandoned' },
                            ],
                        },
                    ],
                },
            }),
            msg('r3', {
                role: 'toolResult',
                toolCallId: 'c3',
                toolName: 'read',
                content: [{ type: 'text', text: '[a.txt#396C]\n1:one\n2:two' }],
                details: { rowPrefixes: true, displayContent: { text: 'one\ntwo', startLine: 1 } },
            })
        );
        const tools = t.readFrom(0, new Map()).items.map(i => i.tool);
        expect(tools[0]).toMatchObject({
            name: 'Edit',
            summary: 'a.txt',
            input: { file_path: '/w/a.txt', old_string: 'one\nline\n', new_string: 'one\ntwo\n' },
        });
        expect(tools[1]).toMatchObject({
            name: 'TodoWrite',
            input: {
                todos: [
                    { content: 'one', status: 'in_progress' },
                    { content: 'two', status: 'pending' },
                ],
            },
        });
        expect(tools[2]).toMatchObject({ name: 'Read', result: 'one\ntwo', done: true });
    });

    it('reads top-level custom_message entries with display: true and skips hidden ones', () => {
        const t = writeSession(
            JSON.stringify({ type: 'custom_message', id: 'cm1', parentId: null, timestamp: '2026-10-29T01:00:00.000Z', customType: 'ext', content: 'Extension note', display: true }),
            JSON.stringify({
                type: 'custom_message',
                id: 'cm2',
                parentId: 'cm1',
                timestamp: '2026-10-29T01:00:01.000Z',
                customType: 'ext',
                content: [{ type: 'text', text: 'Line 1' }, { type: 'text', text: 'Line 2' }],
                display: true,
            }),
            JSON.stringify({ type: 'custom_message', id: 'cm3', parentId: 'cm2', timestamp: '2026-10-29T01:00:02.000Z', customType: 'ext', content: 'Hidden', display: false })
        );
        expect(t.readBefore(-1, 20).items).toEqual([
            { id: 'cm1', kind: 'notice', time: '2026-10-29T01:00:00.000Z', text: 'Extension note' },
            { id: 'cm2', kind: 'notice', time: '2026-10-29T01:00:01.000Z', text: 'Line 1\nLine 2' },
        ]);
    });

    it('turns omp async-result, irc, diagnostics, notify, launch, advisor, and generic system-notice custom_messages into structured items', () => {
        const t = writeSession(
            JSON.stringify({
                type: 'custom_message',
                id: 'a1',
                parentId: null,
                timestamp: '2026-12-16T10:02:31.859Z',
                customType: 'async-result',
                display: true,
                content:
                    '<system-notice>\nBackground job Wave1Systemd has completed.\nResume your work using the result below.\n' +
                    '<task-result id="Wave1Systemd" agent="task" status="completed" model="magpie/auto/gemini-4-neon:high" duration="26m57s">\n' +
                    '<output>\n### Root Cause\nFixed systemd quoting.\n</output>\n</task-result>\n\n' +
                    'Wave1Systemd is now idle — message it via `write agent://Wave1Systemd` to follow up; transcript at history://Wave1Systemd\n</system-notice>',
                details: {
                    jobs: [{ jobId: 'Wave1Systemd', type: 'task', status: 'completed', agentId: 'Wave1Systemd', label: 'Wave1Systemd', durationMs: 1617145 }],
                },
            }),
            JSON.stringify({
                type: 'custom_message',
                id: 'a2',
                parentId: 'a1',
                timestamp: '2026-12-16T09:30:47.525Z',
                customType: 'async-result',
                display: true,
                content:
                    '<system-notice>\nBackground job xcodebuild-build (xcodebuild build -scheme Alma 2>&1 | grep "error:") has completed.\n' +
                    'Resume your work using the result below.\n(no output, exit code 0)\n</system-notice>',
                details: {
                    jobs: [
                        {
                            jobId: 'xcodebuild-build',
                            type: 'bash',
                            status: 'completed',
                            label: 'xcodebuild...',
                            intent: 'Check "Swift" build',
                            durationMs: 122882,
                        },
                    ],
                },
            }),
            JSON.stringify({
                type: 'custom_message',
                id: 'a3',
                parentId: 'a2',
                timestamp: '2026-12-16T10:30:17.471Z',
                customType: 'async-result',
                display: true,
                content:
                    '<system-notice>\nBackground job send-real has completed.\nResume your work using the result below.\n[timed out after 180s]\n</system-notice>',
                details: {
                    jobs: [{ jobId: 'send-real', type: 'eval', status: 'failed', label: 'Send ack replies', intent: 'Send ack replies', durationMs: 180010 }],
                },
            }),
            JSON.stringify({
                type: 'custom_message',
                id: 'a4',
                parentId: 'a3',
                timestamp: '2026-12-16T10:35:00.000Z',
                customType: 'async-result',
                display: true,
                content:
                    '<system-notice>\n2 background jobs have completed. Resume your work using the results below.\n\n' +
                    '── Job j1 (echo one) ──\none\n\n── Job j2 (echo two) ──\ncancelled\n</system-notice>',
                details: {
                    jobs: [
                        { jobId: 'j1', type: 'bash', status: 'failed', label: 'echo one', exitCode: 2, durationMs: 5000 },
                        { jobId: 'j2', type: 'bash', status: 'cancelled', label: 'echo two', durationMs: 2000 },
                    ],
                },
            }),
            JSON.stringify({
                type: 'custom_message',
                id: 'a5',
                parentId: 'a4',
                timestamp: '2026-12-16T10:40:00.000Z',
                customType: 'irc:incoming',
                display: true,
                content: '<irc>\nIncoming IRC message from agent `35418`:\n\nHello\n</irc>',
                details: { from: '35418', fromLabel: 'Sponsor loop', message: 'DM handoff' },
            }),
            JSON.stringify({
                type: 'custom_message',
                id: 'a6',
                parentId: 'a5',
                timestamp: '2026-12-16T10:41:00.000Z',
                customType: 'other',
                display: true,
                content: '<system-notice>\nPlain notice body\n</system-notice>',
            })
        );
        const items = t.readBefore(-1, 30).items;
        expect(items).toEqual([
            {
                id: 'a1',
                kind: 'notice',
                time: '2026-12-16T10:02:31.859Z',
                text: 'Agent "Wave1Systemd" finished',
                tool: {
                    id: 'Wave1Systemd',
                    name: 'Agent',
                    input: { agent: 'task', model: 'magpie/auto/gemini-4-neon:high' },
                    result: '### Root Cause\nFixed systemd quoting.',
                    done: true,
                    started_at: '2026-12-16T09:35:34.714Z',
                },
            },
            {
                id: 'a2',
                kind: 'notice',
                time: '2026-12-16T09:30:47.525Z',
                text: `Background command "Check 'Swift' build" completed`,
                tool: {
                    id: 'xcodebuild-build',
                    name: 'Bash',
                    input: { command: 'xcodebuild build -scheme Alma 2>&1 | grep "error:"' },
                    result: '(no output, exit code 0)',
                    done: true,
                    started_at: '2026-12-16T09:28:44.643Z',
                },
            },
            {
                id: 'a3',
                kind: 'notice',
                time: '2026-12-16T10:30:17.471Z',
                text: 'Background task "Send ack replies" failed',
                tool: {
                    id: 'send-real',
                    name: 'Eval',
                    result: '[timed out after 180s]',
                    is_error: true,
                    done: true,
                    started_at: '2026-12-16T10:27:17.461Z',
                },
            },
            {
                id: 'a4',
                kind: 'notice',
                time: '2026-12-16T10:35:00.000Z',
                text: 'Background command "echo one" failed (exit code 2)',
                tool: {
                    id: 'j1',
                    name: 'Bash',
                    input: { command: 'echo one' },
                    result: 'one',
                    is_error: true,
                    done: true,
                    started_at: '2026-12-16T10:34:55.000Z',
                },
            },
            {
                id: 'a4:1',
                kind: 'notice',
                time: '2026-12-16T10:35:00.000Z',
                text: 'Background command "echo two" stopped',
                tool: {
                    id: 'j2',
                    name: 'Bash',
                    input: { command: 'echo two' },
                    result: 'cancelled',
                    done: true,
                    started_at: '2026-12-16T10:34:58.000Z',
                },
            },
            {
                id: 'a5',
                kind: 'teammate',
                time: '2026-12-16T10:40:00.000Z',
                from: 'Sponsor loop',
                text: 'DM handoff',
            },
            {
                id: 'a6',
                kind: 'notice',
                time: '2026-12-16T10:41:00.000Z',
                text: 'Plain notice body',
            },
        ]);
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

    it('resolves omp blob:sha256 images, pruned/multi-file edits, find/todo/bash/eval tools, custom notices, and skips synthetic 1-token usage', () => {
        const home = tmp();
        const sessionsDir = path.join(home, '.omp', 'agent', 'sessions', '-proj');
        const blobsDir = path.join(home, '.omp', 'agent', 'blobs');
        fs.mkdirSync(sessionsDir, { recursive: true });
        fs.mkdirSync(blobsDir, { recursive: true });
        const rawPng = Buffer.from(PIXEL, 'base64');
        const hash = 'a'.repeat(64);
        fs.writeFileSync(path.join(blobsDir, hash), rawPng);
        const missingHash = 'b'.repeat(64);
        const file = path.join(sessionsDir, '2026-12-16T07-37-35-903Z_01a27dc9-059f-77de-aa4a-acc36aa62d26.jsonl');
        const lines = [
            JSON.stringify({ type: 'title', v: 1, title: '', updatedAt: '2026-12-16T07:37:35.903Z' }),
            JSON.stringify({ type: 'session', version: 3, id: '01a27dc9-059f-77de-aa4a-acc36aa62d26', timestamp: '2026-12-16T07:37:35.903Z', cwd: '/work/proj' }),
            JSON.stringify({ type: 'model_change', id: 'm1', timestamp: '2026-12-16T07:37:36.000Z', model: 'magpie/auto/gemini-4-neon' }),
            JSON.stringify({ type: 'thinking_level_change', id: 't1', timestamp: '2026-12-16T07:37:36.001Z', thinkingLevel: 'high' }),
            // Image-only user message with blob ref (whitespace text)
            msg('u-blob', {
                role: 'user',
                content: [
                    { type: 'text', text: ' ' },
                    { type: 'image', data: `blob:sha256:${hash}`, mimeType: 'image/png' },
                    { type: 'image', data: `blob:sha256:${missingHash}`, mimeType: 'image/png' },
                ],
            }),
            msg('a1', {
                role: 'assistant',
                model: 'auto/gemini-4-neon',
                usage: { input: 30476, output: 654, cacheRead: 12000, cacheWrite: 0 },
                stopReason: 'toolUse',
                content: [
                    { type: 'toolCall', id: 'c-edit', name: 'edit', arguments: { i: 'Fix a.ts', input: '@@:open src/a.ts\n@@:find\nold\n@@:rep\nnew' } },
                    { type: 'toolCall', id: 'c-multi', name: 'edit', arguments: { input: '@@:open src/x.ts\n@@:find\na\n@@:rep\nb' } },
                    { type: 'toolCall', id: 'c-find', name: 'find', arguments: { query: 'herdr chat render', path: 'src' } },
                    { type: 'toolCall', id: 'c-todo', name: 'todo', arguments: { op: 'init', list: [{ phase: 'Fix', items: ['Step A', 'Step B'] }] } },
                    { type: 'toolCall', id: 'c-bash', name: 'bash', arguments: { i: 'Run unit tests', command: 'go test ./...' } },
                    { type: 'toolCall', id: 'c-eval', name: 'eval', arguments: { language: 'py', title: 'Inspect session', code: 'print(1)' } },
                ],
            }),
            msg('r-edit', {
                role: 'toolResult',
                toolCallId: 'c-edit',
                toolName: 'edit',
                content: [{ type: 'text', text: 'ok' }],
                details: { path: '/work/proj/src/a.ts', diff: ' 1|ctx\n-2|old\n+2|new\n 3|end', snapshotsPruned: true },
            }),
            msg('r-multi', {
                role: 'toolResult',
                toolCallId: 'c-multi',
                toolName: 'edit',
                content: [{ type: 'text', text: 'ok' }],
                details: {
                    perFileResults: [
                        { path: '/work/proj/src/x.ts', diff: ' 1|k\n-2|a\n+2|b' },
                        { path: '/work/proj/src/y.ts', diff: ' 10|m\n-11|c\n+11|d' },
                    ],
                },
            }),
            // Split tool-call assistant record with synthetic cacheRead: 1 placeholder
            msg('a2', {
                role: 'assistant',
                model: 'auto/gemini-4-neon',
                usage: { input: 0, output: 0, cacheRead: 1, cacheWrite: 0, totalTokens: 1 },
                stopReason: 'toolUse',
                content: [{ type: 'toolCall', id: 'c-read', name: 'read', arguments: { path: 'src/a.ts' } }],
            }),
            JSON.stringify({
                type: 'custom_message',
                id: 'cm-bg',
                timestamp: '2026-12-16T07:38:00.000Z',
                customType: 'async-result',
                display: true,
                content: '<system-notice>\nBackground job go-test (go test ./...) has completed.\nResume your work.\n</system-notice>',
            }),
            JSON.stringify({
                type: 'custom_message',
                id: 'cm-fail',
                timestamp: '2026-12-16T07:38:01.000Z',
                customType: 'async-result',
                display: true,
                details: { jobs: [{ jobId: 'build-1', type: 'bash', status: 'failed', exitCode: 2 }] },
                content: '<system-notice>\nBackground job build-1 (pnpm build) has completed.\n[exit code 2]\n</system-notice>',
            }),
        ];
        fs.writeFileSync(file, lines.join('\n') + '\n');
        const imgStore = new HerdrImageStore(path.join(home, 'img'));
        const t = new HerdrTranscript(file, imgStore, false, 'pi');
        const items = t.readBefore(-1, 100).items;
        // User image-only message preserved with resolved blob image (missing blob skipped cleanly)
        expect(items[0].kind).toBe('user');
        expect(items[0].images).toHaveLength(1);
        const storedFile = imgStore.file(items[0].images![0].url.replace('/api/herdr/image/', ''));
        expect(storedFile && fs.readFileSync(storedFile).equals(rawPng)).toBe(true);
        // Edit with pruned snapshots reconstructed from diff
        const tools = items.filter(i => i.kind === 'tool').map(i => i.tool!);
        expect(tools[0]).toMatchObject({
            name: 'Edit',
            summary: 'src/a.ts',
            input: { file_path: '/work/proj/src/a.ts', old_string: 'ctx\nold\nend', new_string: 'ctx\nnew\nend' },
        });
        // Multi-file edit upgraded to MultiEdit with per-edit file_path
        expect(tools[1]).toMatchObject({
            name: 'MultiEdit',
            input: {
                file_path: '/work/proj/src/x.ts',
                edits: [
                    { file_path: '/work/proj/src/x.ts', old_string: 'k\na', new_string: 'k\nb' },
                    { file_path: '/work/proj/src/y.ts', old_string: 'm\nc', new_string: 'm\nd' },
                ],
            },
        });
        expect(tools[2]).toMatchObject({ name: 'Glob', summary: 'herdr chat render' });
        expect(tools[3]).toMatchObject({ name: 'TodoWrite', input: { todos: [{ content: 'Step A', status: 'pending' }, { content: 'Step B', status: 'pending' }] } });
        expect(tools[4]).toMatchObject({ name: 'Bash', summary: 'Run unit tests', input: { command: 'go test ./...', description: 'Run unit tests' } });
        expect(tools[5]).toMatchObject({ name: 'eval', summary: 'Inspect session' });
        // Async background job custom messages normalized to clean notice events
        const notices = items.filter(i => i.kind === 'notice').map(i => i.text);
        expect(notices).toEqual(['Background command "go-test" completed', 'Background command "build-1" failed (exit code 2)']);
        // Settings skip cacheRead: 1 synthetic placeholder and report real 42476 tokens
        expect(t.agentSettings()).toMatchObject({
            cwd: '/work/proj',
            model: 'auto/gemini-4-neon',
            effort: 'high',
            contextTokens: 42476,
        });
    });
});
