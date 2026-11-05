import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, describe, expect, it } from 'vitest';
import { HERDR_IMAGE_PREFIX, HerdrImageStore, HerdrTranscript, codexTool, findCodexTranscript, type HerdrChatItem } from './transcript';

const PIXEL = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==';
const dirs: string[] = [];

afterEach(() => {
    for (const d of dirs.splice(0)) fs.rmSync(d, { recursive: true, force: true });
});

function tmp(prefix: string): string {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), prefix));
    dirs.push(dir);
    return dir;
}

function rollout(...payloads: [string, Record<string, unknown>][]): HerdrTranscript {
    const dir = tmp('herdr-codex-');
    const file = path.join(dir, 'rollout.jsonl');
    const lines = payloads.map(([type, payload], i) => JSON.stringify({ timestamp: `2026-10-29T00:00:0${i}Z`, type, payload }));
    fs.writeFileSync(file, lines.join('\n') + '\n');
    return new HerdrTranscript(file, new HerdrImageStore(path.join(dir, 'img')), false, 'codex');
}

const item = (p: Record<string, unknown>): [string, Record<string, unknown>] => ['response_item', p];

describe('Codex rollouts', () => {
    it('reads messages, reasoning and tool calls with their outputs', () => {
        const t = rollout(
            ['session_meta', { id: 'abc' }],
            item({ type: 'message', role: 'developer', content: [{ type: 'input_text', text: 'You are Codex' }] }),
            item({ type: 'message', role: 'user', content: [{ type: 'input_text', text: '<environment_context>\n<cwd>/x</cwd>\n</environment_context>' }] }),
            item({ type: 'message', role: 'user', content: [{ type: 'input_text', text: '# AGENTS.md instructions for /x\n\n<INSTRUCTIONS>…' }] }),
            item({
                type: 'message',
                role: 'user',
                content: [{ type: 'input_text', text: 'The following is the Codex agent history whose request action you are assessing.\n…' }],
            }),
            item({ type: 'message', role: 'user', content: [{ type: 'input_text', text: 'Host notice: x\n>>> RETAINED USER INSTRUCTIONS START\nRetained source order: 1' }] }),
            item({
                type: 'message',
                id: 'u1',
                role: 'user',
                content: [
                    { type: 'input_text', text: 'list the files' },
                    { type: 'input_image', image_url: `data:image/png;base64,${PIXEL}` },
                ],
            }),
            ['event_msg', { type: 'user_message', message: 'list the files' }],
            item({ type: 'reasoning', id: 'r1', summary: [{ type: 'summary_text', text: '**Listing**' }], encrypted_content: 'x' }),
            item({ type: 'function_call', id: 'f1', name: 'exec_command', arguments: '{"cmd":"ls -la","workdir":"/x"}', call_id: 'c1' }),
            item({ type: 'function_call_output', call_id: 'c1', output: 'Exit code: 0\nREADME.md' }),
            item({ type: 'function_call', id: 'f2', name: 'shell', arguments: '{"command":["bash","-lc","false"]}', call_id: 'c2' }),
            item({ type: 'function_call_output', call_id: 'c2', output: '{"output":"","metadata":{"exit_code":1}}' }),
            item({ type: 'message', id: 'a1', role: 'assistant', content: [{ type: 'output_text', text: 'There is a README.' }] }),
            ['event_msg', { type: 'turn_aborted', reason: 'interrupted' }]
        );
        const items = t.readBefore(-1, 50).items;
        expect(items.map(i => i.kind)).toEqual(['user', 'thinking', 'tool', 'tool', 'assistant', 'notice']);
        const [user, thinking, ls, fail, reply, notice] = items as HerdrChatItem[];
        expect(user.id).toBe('u1');
        expect(user.text).toBe('list the files');
        expect(user.images?.[0].url.startsWith(HERDR_IMAGE_PREFIX)).toBe(true);
        expect(thinking.text).toBe('**Listing**');
        expect(ls.tool).toMatchObject({ name: 'Bash', input: { command: 'ls -la', cwd: '/x' }, done: true, result: 'Exit code: 0\nREADME.md' });
        expect(ls.tool?.is_error).toBeUndefined();
        expect(fail.tool).toMatchObject({ name: 'Bash', input: { command: 'false' }, is_error: true, done: true });
        expect(reply.text).toBe('There is a README.');
        expect(notice.text).toBe('Interrupted');
        expect(t.pendingQueue()).toEqual([]);
    });

    it('attaches an output that arrives in a later read', () => {
        const dir = tmp('herdr-codex-');
        const file = path.join(dir, 'rollout.jsonl');
        const line = (type: string, payload: unknown) => JSON.stringify({ timestamp: '2026-10-29T00:00:00Z', type, payload }) + '\n';
        fs.writeFileSync(file, line('response_item', { type: 'custom_tool_call', id: 't1', name: 'apply_patch', input: '*** Begin Patch', call_id: 'c1' }));
        const t = new HerdrTranscript(file, null, false, 'codex');
        const tools = new Map<string, HerdrChatItem>();
        const first = t.readFrom(0, tools);
        expect(first.items[0].tool).toMatchObject({ name: 'apply_patch', done: false });
        fs.appendFileSync(file, line('response_item', { type: 'custom_tool_call_output', call_id: 'c1', output: 'Success' }));
        const next = t.readFrom(first.offset, tools);
        expect(next.items).toHaveLength(1);
        expect(next.items[0]).toMatchObject({ id: 't1', tool: { done: true, result: 'Success' } });
    });

    it('names tools the way the phone draws them', () => {
        expect(codexTool({ type: 'local_shell_call', action: { command: ['zsh', '-lc', 'git status'], workdir: '/r' } })).toEqual({
            name: 'Bash',
            input: { command: 'git status', cwd: '/r' },
        });
        expect(codexTool({ type: 'function_call', name: 'view_image', arguments: '{"path":"/a.png"}' })).toEqual({
            name: 'view_image',
            input: { path: '/a.png' },
        });
    });

    it('finds a rollout by thread id, newest days first', () => {
        const home = tmp('herdr-home-');
        const id = '01a183bd-b58b-7fe0-b847-30d31cbb2628';
        const day = path.join(home, '.codex', 'sessions', '2026', '10', '29');
        fs.mkdirSync(day, { recursive: true });
        fs.writeFileSync(path.join(day, `rollout-2026-10-29T02-20-10-${id}.jsonl`), '');
        expect(findCodexTranscript(id, home)).toBe(path.join(day, `rollout-2026-10-29T02-20-10-${id}.jsonl`));
        expect(findCodexTranscript('01a183bd-0000-0000-0000-000000000000', home)).toBeNull();
        expect(findCodexTranscript('../../etc', home)).toBeNull();
    });
});
