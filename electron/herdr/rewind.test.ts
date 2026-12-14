import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { HerdrTranscript } from './transcript';
import { agyRewindKeys, agyRowMatches, agySelectedRow, chatTurns, checkpointWindow, forkClaude, forkCodex, forkPi, forkPiTail, rewindPoints } from './rewind';
import { checkpointFor, HerdrCheckpoints } from './checkpoints';

let dir: string;
beforeEach(() => {
    dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-rewind-'));
});
afterEach(() => {
    fs.rmSync(dir, { recursive: true, force: true });
});

const lines = (file: string) =>
    fs
        .readFileSync(file, 'utf8')
        .split('\n')
        .filter(Boolean)
        .map(l => JSON.parse(l) as Record<string, any>);

describe('Claude Code', () => {
    const OLD = '11111111-2222-4333-8444-555555555555';
    const write = () => {
        const file = path.join(dir, 'proj', `${OLD}.jsonl`);
        fs.mkdirSync(path.dirname(file), { recursive: true });
        const rows = [
            { type: 'permission-mode', permissionMode: 'default', sessionId: OLD },
            { parentUuid: null, type: 'user', message: { role: 'user', content: 'make a.txt' }, uuid: 'u1', timestamp: '2026-11-30T10:00:00.000Z', sessionId: OLD },
            { parentUuid: 'u1', type: 'assistant', message: { role: 'assistant', content: [{ type: 'text', text: 'done' }] }, uuid: 'a1', timestamp: '2026-11-30T10:00:05.000Z', sessionId: OLD },
            { parentUuid: 'a1', type: 'system', subtype: 'turn_duration', uuid: 's1', timestamp: '2026-11-30T10:00:06.000Z', sessionId: OLD },
            { type: 'file-history-snapshot', messageId: 'u2', snapshot: {} },
            { parentUuid: 's1', type: 'user', message: { role: 'user', content: 'now b.txt' }, uuid: 'u2', timestamp: '2026-11-30T10:01:00.000Z', sessionId: OLD },
            { parentUuid: 'u2', type: 'assistant', message: { role: 'assistant', content: [{ type: 'text', text: 'ok' }] }, uuid: 'a2', timestamp: '2026-11-30T10:01:04.000Z', sessionId: OLD },
        ];
        fs.writeFileSync(file, rows.map(r => JSON.stringify(r)).join('\n') + '\n');
        return file;
    };

    it('lists the prompts with when the agent worked around each', () => {
        const pts = rewindPoints(new HerdrTranscript(write(), null));
        expect(pts.map(p => [p.id, p.text])).toEqual([
            ['u1', 'make a.txt'],
            ['u2', 'now b.txt'],
        ]);
        expect(pts[0].activityBefore).toBeNull();
        expect(pts[0].activityAfter).toBe(Date.parse('2026-11-30T10:00:05.000Z'));
        expect(pts[1].activityBefore).toBe(Date.parse('2026-11-30T10:00:05.000Z'));
        expect(pts[1].activityAfter).toBe(Date.parse('2026-11-30T10:01:04.000Z'));
    });

    it("lists every message sent for the chat's rail, the same ids as its page, reading only what was added", () => {
        const file = write();
        const t = new HerdrTranscript(file, null);
        expect(chatTurns(t)).toEqual([
            { id: 'u1', text: 'make a.txt' },
            { id: 'u2', text: 'now b.txt' },
        ]);
        expect(chatTurns(t).map(x => x.id)).toEqual(t.readBefore(-1, 100).items.filter(i => i.kind === 'user').map(i => i.id));
        // A line still being written isn't a message yet; once whole, it is.
        const u3 = { parentUuid: 'a2', type: 'user', message: { role: 'user', content: 'and c.txt' }, uuid: 'u3', timestamp: '2026-11-30T10:02:00.000Z', sessionId: OLD };
        const json = JSON.stringify(u3);
        fs.appendFileSync(file, json.slice(0, 20));
        expect(chatTurns(t).map(x => x.id)).toEqual(['u1', 'u2']);
        fs.appendFileSync(file, json.slice(20) + '\n');
        expect(chatTurns(t).map(x => x.id)).toEqual(['u1', 'u2', 'u3']);
        // Rewritten shorter, it is read anew.
        write();
        expect(chatTurns(t).map(x => x.id)).toEqual(['u1', 'u2']);
        // A long message is clipped to what a card shows.
        fs.appendFileSync(file, JSON.stringify({ ...u3, message: { role: 'user', content: 'x'.repeat(5000) } }) + '\n');
        expect(chatTurns(t)[2].text.length).toBe(400);
    });

    it('forks the session before the prompt, without what was written for it', () => {
        const file = write();
        const pts = rewindPoints(new HerdrTranscript(file, null));
        const fork = forkClaude(file, pts[1].at, 'aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee');
        expect(fork.file).toBe(path.join(path.dirname(file), 'aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee.jsonl'));
        const got = lines(fork.file);
        expect(got.map(l => l.uuid ?? l.type)).toEqual(['permission-mode', 'u1', 'a1', 's1']);
        expect(new Set(got.map(l => l.sessionId))).toEqual(new Set(['aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee']));
        // The old session is untouched.
        expect(lines(file)).toHaveLength(7);
    });

    it('forks to an empty session before the first prompt', () => {
        const file = write();
        const pts = rewindPoints(new HerdrTranscript(file, null));
        const fork = forkClaude(file, pts[0].at, 'aaaaaaaa-bbbb-4ccc-8ddd-000000000000');
        expect(lines(fork.file).map(l => l.type)).toEqual(['permission-mode']);
    });
});

describe('Codex', () => {
    const write = () => {
        const file = path.join(dir, 'codex', 'sessions', '2026', '11', '29', 'rollout-2026-11-29T09-00-00-old.jsonl');
        fs.mkdirSync(path.dirname(file), { recursive: true });
        const ts = (s: number) => `2026-11-29T09:00:${String(s).padStart(2, '0')}.000Z`;
        const rows = [
            { timestamp: ts(0), type: 'session_meta', payload: { id: 'old', cwd: '/w' } },
            { timestamp: ts(1), type: 'event_msg', payload: { type: 'task_started', turn_id: 't1' } },
            { timestamp: ts(1), type: 'response_item', payload: { type: 'message', role: 'user', content: [{ type: 'input_text', text: 'first' }] } },
            { timestamp: ts(3), type: 'response_item', payload: { type: 'message', role: 'assistant', content: [{ type: 'output_text', text: 'one' }] } },
            { timestamp: ts(4), type: 'event_msg', payload: { type: 'task_complete' } },
            { timestamp: ts(10), type: 'event_msg', payload: { type: 'task_started', turn_id: 't2' } },
            { timestamp: ts(10), type: 'turn_context', payload: { cwd: '/w' } },
            { timestamp: ts(10), type: 'response_item', payload: { type: 'message', role: 'user', content: [{ type: 'input_text', text: 'second' }] } },
            { timestamp: ts(12), type: 'response_item', payload: { type: 'function_call', name: 'shell', arguments: '{}', call_id: 'c1' } },
            { timestamp: ts(13), type: 'response_item', payload: { type: 'message', role: 'user', content: [{ type: 'input_text', text: 'steer' }] } },
        ];
        fs.writeFileSync(file, rows.map(r => JSON.stringify(r)).join('\n') + '\n');
        return file;
    };

    it('forks at the start of the turn the message began', () => {
        const file = write();
        const pts = rewindPoints(new HerdrTranscript(file, null, false, 'codex'));
        expect(pts.map(p => p.text)).toEqual(['first', 'second', 'steer']);
        const now = new Date(2026, 10, 30, 8, 7, 6);
        const fork = forkCodex(file, pts[1].at, 'new-id', now);
        expect(fork.file).toBe(path.join(dir, 'codex', 'sessions', '2026', '11', '30', 'rollout-2026-11-30T08-07-06-new-id.jsonl'));
        const got = lines(fork.file);
        expect(got[0]).toMatchObject({ type: 'session_meta', payload: { id: 'new-id', cwd: '/w' } });
        expect(got.map(l => l.payload.type ?? l.type)).toEqual(['session_meta', 'task_started', 'message', 'message', 'task_complete']);
    });

    it('cuts right at a message sent into a turn under way', () => {
        const file = write();
        const pts = rewindPoints(new HerdrTranscript(file, null, false, 'codex'));
        const got = lines(forkCodex(file, pts[2].at, 'n2').file);
        expect(got.at(-1)).toMatchObject({ payload: { type: 'function_call' } });
    });
});

describe('pi', () => {
    it('branches off before the message, as pi /fork does', () => {
        const file = path.join(dir, 'pi', '2026-11-30T10-00-00-000Z_old.jsonl');
        fs.mkdirSync(path.dirname(file), { recursive: true });
        const rows = [
            { type: 'title', title: 'omp keeps one here' },
            { type: 'session', version: 3, id: 'old', timestamp: '2026-11-30T10:00:00.000Z', cwd: '/w' },
            { type: 'model_change', id: 'm0', parentId: null, timestamp: '2026-11-30T10:00:00.000Z' },
            { type: 'message', id: 'u1', parentId: 'm0', timestamp: '2026-11-30T10:00:01.000Z', message: { role: 'user', content: [{ type: 'text', text: 'one' }] } },
            { type: 'message', id: 'a1', parentId: 'u1', timestamp: '2026-11-30T10:00:02.000Z', message: { role: 'assistant', content: [{ type: 'text', text: 'ok' }] } },
            // A branch left behind by an earlier rewind.
            { type: 'message', id: 'x1', parentId: 'a1', timestamp: '2026-11-30T10:00:03.000Z', message: { role: 'user', content: [{ type: 'text', text: 'abandoned' }] } },
            { type: 'message', id: 'u2', parentId: 'a1', timestamp: '2026-11-30T10:00:04.000Z', message: { role: 'user', content: [{ type: 'text', text: 'two' }] } },
            { type: 'message', id: 'a2', parentId: 'u2', timestamp: '2026-11-30T10:00:05.000Z', message: { role: 'assistant', content: [{ type: 'text', text: 'ok2' }] } },
        ];
        fs.writeFileSync(file, rows.map(r => JSON.stringify(r)).join('\n') + '\n');
        const now = new Date('2026-11-30T11:00:00.000Z');
        const fork = forkPi(file, 'u2', 'new', now);
        expect(fork.session).toBe(path.join(path.dirname(file), '2026-11-30T11-00-00-000Z_new.jsonl'));
        const got = lines(fork.file);
        expect(got.map(l => l.id ?? l.type)).toEqual(['title', 'new', 'm0', 'u1', 'a1']);
        expect(got[1]).toMatchObject({ type: 'session', version: 3, cwd: '/w', parentSession: file, timestamp: now.toISOString() });
        expect(() => forkPi(file, 'nope')).toThrow(/not in the session/);
    });
});

describe('agy', () => {
    const screen = [
        '> Append the word two to b.txt. Reply only: ok',
        '────────────',
        'Rewind Conversation',
        '  Create a file b.txt containing the word one. Reply only: done',
        '    (just now) · 1 file changed +1 -0',
        '> Append the word two to b.txt. Reply only: ok',
        '    (just now) · 1 file changed +3 -1',
        '  (current)',
        'Keyboard: ↑/↓ Navigate  enter Select  esc Cancel',
    ].join('\n');

    it('reads the row the rewind list has selected', () => {
        expect(agySelectedRow(screen)).toBe('Append the word two to b.txt. Reply only: ok');
        expect(agySelectedRow(screen.replace('> Append the word two to b.txt. Reply only: ok\n    (just', '  Append the word two to b.txt. Reply only: ok\n    (just').replace('  (current)', '> (current)'))).toBe('(current)');
        expect(agySelectedRow('> hello\n')).toBeNull();
    });

    it('matches a row cut to the screen against the message', () => {
        expect(agyRowMatches('Append the word two to b.txt. Reply only: ok', 'Append the word two to b.txt. Reply only: ok')).toBe(true);
        expect(agyRowMatches('Append the word two to b.txt. Repl…', 'Append the word two to b.txt.\nReply only: ok')).toBe(true);
        expect(agyRowMatches('Create a file', 'Append')).toBe(false);
        expect(agyRowMatches('(current)', 'x')).toBe(false);
    });

    it('moves up once per message from the end', () => {
        expect(agyRewindKeys(1)).toEqual(['up']);
        expect(agyRewindKeys(3)).toEqual(['up', 'up', 'up']);
    });
});

describe('checkpoints', () => {
    it('picks the last snapshot between the turn before and the agent starting on the message', () => {
        const list = [
            { at: 100, tree: 'a' },
            { at: 200, tree: 'b' },
            { at: 250, tree: 'c' },
            { at: 400, tree: 'd' },
        ];
        expect(checkpointFor(list, 150, 300)?.tree).toBe('c');
        expect(checkpointFor(list, 150, 200)).toBeNull();
        expect(checkpointFor(list, 300, null)?.tree).toBe('d');
        const base = { id: 'x', text: '', at: 0, end: 0 };
        expect(checkpointWindow({ ...base, time: '2026-11-30T10:00:00.000Z', activityBefore: null, activityAfter: 5 })).toEqual({
            after: Date.parse('2026-11-30T10:00:00.000Z') - 5 * 60_000,
            before: 5,
        });
        expect(checkpointWindow({ ...base, activityBefore: 7, activityAfter: null })).toEqual({ after: 7, before: null });
    });

    it('snapshots a worktree and puts it back, leaving its git alone', async () => {
        const repo = path.join(dir, 'repo');
        fs.mkdirSync(path.join(repo, 'sub'), { recursive: true });
        const git = (...args: string[]) => execFileSync('git', ['-C', repo, ...args], { encoding: 'utf8', env: { ...process.env, GIT_AUTHOR_NAME: 't', GIT_AUTHOR_EMAIL: 't@t', GIT_COMMITTER_NAME: 't', GIT_COMMITTER_EMAIL: 't@t' } });
        git('init', '-q');
        fs.writeFileSync(path.join(repo, 'a.txt'), 'one\n');
        fs.writeFileSync(path.join(repo, 'sub', 'b.txt'), 'b\n');
        fs.writeFileSync(path.join(repo, '.gitignore'), '*.log\n');
        git('add', '-A');
        git('commit', '-qm', 'init');
        fs.writeFileSync(path.join(repo, 'wip.txt'), 'mine\n');
        fs.writeFileSync(path.join(repo, 'keep.log'), 'log1\n');

        let t = 1_000;
        const cps = new HerdrCheckpoints(path.join(dir, 'cp'), undefined, () => (t += 10_000));
        const before = await cps.snapshot(path.join(repo, 'sub'));
        expect(before?.tree).toMatch(/^[0-9a-f]{40}$/);

        // The agent's turn.
        fs.writeFileSync(path.join(repo, 'a.txt'), 'one\ntwo\n');
        fs.writeFileSync(path.join(repo, 'new.txt'), 'new\n');
        fs.rmSync(path.join(repo, 'sub', 'b.txt'));
        fs.writeFileSync(path.join(repo, 'keep.log'), 'log2\n');
        await cps.snapshot(repo);
        expect((await cps.list(repo)).map(c => c.tree)).toHaveLength(2);

        const changes = await cps.changes(repo, before!.tree);
        expect(changes).toMatchObject({ files: 3 });
        expect(changes?.paths.sort()).toEqual(['a.txt', 'new.txt', 'sub/b.txt']);

        const r = await cps.restore(repo, before!.tree);
        expect(r.changes.files).toBe(3);
        expect(fs.readFileSync(path.join(repo, 'a.txt'), 'utf8')).toBe('one\n');
        expect(fs.existsSync(path.join(repo, 'new.txt'))).toBe(false);
        expect(fs.readFileSync(path.join(repo, 'sub', 'b.txt'), 'utf8')).toBe('b\n');
        expect(fs.readFileSync(path.join(repo, 'wip.txt'), 'utf8')).toBe('mine\n');
        // Ignored files aren't snapshotted, so they stay as they are.
        expect(fs.readFileSync(path.join(repo, 'keep.log'), 'utf8')).toBe('log2\n');
        // The repository's own index and history are untouched.
        expect(git('status', '--porcelain')).toBe('?? wip.txt\n');
        expect(git('rev-list', '--count', 'HEAD').trim()).toBe('1');

        // And the restore can be undone.
        await cps.restore(repo, r.before.tree);
        expect(fs.readFileSync(path.join(repo, 'a.txt'), 'utf8')).toBe('one\ntwo\n');
        expect(fs.existsSync(path.join(repo, 'new.txt'))).toBe(true);
    });

    it('has nothing for a folder outside git', async () => {
        const cps = new HerdrCheckpoints(path.join(dir, 'cp'));
        fs.mkdirSync(path.join(dir, 'plain'));
        expect(await cps.snapshot(path.join(dir, 'plain'))).toBeNull();
        expect(await cps.list(path.join(dir, 'plain'))).toEqual([]);
    });
});

describe('forkPiTail', () => {
    it('keeps every entry up to and including the latest leaf', () => {
        const file = path.join(dir, 'pi.jsonl');
        fs.writeFileSync(
            file,
            [
                JSON.stringify({ type: 'session', version: 3, id: 'orig', timestamp: '2026-12-01T00:00:00.000Z', cwd: '/tmp' }),
                JSON.stringify({ type: 'message', id: 'm1', parentId: null, message: { role: 'user', content: [{ type: 'text', text: 'first' }] } }),
                JSON.stringify({ type: 'message', id: 'm2', parentId: 'm1', message: { role: 'assistant', content: [{ type: 'text', text: 'reply' }] } }),
            ].join('\n') + '\n'
        );
        const forked = forkPiTail(file, 'new-tail-id', new Date('2026-12-14T10:00:00.000Z'));
        expect(forked.sessionId).toBe('new-tail-id');
        const out = lines(forked.file);
        expect(out).toHaveLength(3);
        expect(out[0]).toMatchObject({ id: 'new-tail-id', parentSession: file });
        expect(out.slice(1).map(x => x.id)).toEqual(['m1', 'm2']);
    });
});
