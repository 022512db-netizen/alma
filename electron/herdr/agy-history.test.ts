import Database from 'better-sqlite3';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, describe, expect, it } from 'vitest';
import { agyHistoryCopy, agyHistoryLines, agyHistoryStep, isAgyHistoryCopy } from './agy-history';
import { HerdrImageStore, HerdrTranscript } from './transcript';

const dirs: string[] = [];

function tmp(): string {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-agyh-'));
    dirs.push(dir);
    return dir;
}

afterEach(() => {
    for (const dir of dirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
});

// A small protobuf writer: fields as [number, value], a value a number (varint), a string or nested fields.
type Field = [number, number | string | Buffer | Field[]];

function varint(n: number): Buffer {
    const out: number[] = [];
    while (n >= 0x80) {
        out.push((n % 128) | 0x80);
        n = Math.floor(n / 128);
    }
    out.push(n);
    return Buffer.from(out);
}

function pb(fields: Field[]): Buffer {
    const parts: Buffer[] = [];
    for (const [f, v] of fields) {
        if (typeof v === 'number') {
            parts.push(varint(f * 8), varint(v));
            continue;
        }
        const body = typeof v === 'string' ? Buffer.from(v, 'utf8') : Buffer.isBuffer(v) ? v : pb(v);
        parts.push(varint(f * 8 + 2), varint(body.length), body);
    }
    return Buffer.concat(parts);
}

const at = (secs: number): Field => [5, [[1, [[1, secs], [2, 5000]]]]];
// 2026-11-25T10:02:20Z
const T0 = 1795600940;

const STEPS: [number, number, Buffer][] = [
    [0, 14, pb([[1, 14], [4, 3], at(T0), [19, [[2, '画一个架构图'], [3, [[1, '画一个架构图']]], [12, [[1, [[1, 1532]]]]]]]])],
    [
        1,
        15,
        pb([
            [1, 15],
            [4, 3],
            at(T0 + 5),
            [
                20,
                [
                    [1, 'Looking at the project.'],
                    [3, 'List the files first.'],
                    [7, [[1, 'call_1'], [2, 'run_command'], [3, JSON.stringify({ CommandLine: 'ls -la', WaitMsBeforeAsync: 5000 })]]],
                    [8, 'Looking at the project.'],
                ],
            ],
        ]),
    ],
    [2, 132, pb([[1, 132], [4, 3], at(T0 + 6), [140, [[1, [[1, 'CommandLine'], [2, 'ls -la']]], [2, [[1, 'Created At: 2026-11-25T18:02:46+08:00\nCompleted At: 2026-11-25T18:02:48+08:00\na.txt']]]]]])],
    [3, 101, pb([[1, 101], [4, 3], at(T0 + 7), [114, [[1, '[Message] sender=system']]]])],
    [4, 15, pb([[1, 15], [4, 3], at(T0 + 8), [20, [[1, 'There is one file.']]]])],
    [5, 14, pb([[1, 14], [4, 3], at(T0 + 60), [19, [[2, 'thanks']]]])],
    [6, 17, pb([[1, 17], [4, 3], at(T0 + 61), [24, [[3, [[1, 'PERMISSION_DENIED (code 403)']]]]]])],
];

/** An app data folder with conversation `id` in agy's database, and optionally its transcript holding `lines`. */
function conversation(id: string, lines?: string[]): { root: string; transcript: string } {
    const root = tmp();
    fs.mkdirSync(path.join(root, 'conversations'));
    const db = new Database(path.join(root, 'conversations', `${id}.db`));
    db.exec('CREATE TABLE steps (idx INTEGER PRIMARY KEY, step_type INTEGER, status INTEGER, step_payload BLOB)');
    const put = db.prepare('INSERT INTO steps (idx, step_type, status, step_payload) VALUES (?, ?, 3, ?)');
    for (const [i, type, payload] of STEPS) put.run(i, type, payload);
    db.close();
    const logs = path.join(root, 'brain', id, '.system_generated', 'logs');
    const transcript = path.join(logs, 'transcript.jsonl');
    if (lines) {
        fs.mkdirSync(logs, { recursive: true });
        fs.writeFileSync(transcript, lines.map(l => l + '\n').join(''));
    }
    return { root, transcript };
}

const ID = '90e506e6-e938-4f1b-8050-0726303d29ce';

const line = (i: number, type: string, more: Record<string, unknown>) =>
    JSON.stringify({ step_index: i, source: type === 'USER_INPUT' ? 'USER_EXPLICIT' : 'MODEL', type, status: 'DONE', created_at: '2026-11-25T10:03:20Z', ...more });

const shape = (t: HerdrTranscript) => t.readBefore(-1, 100).items.map(i => [i.kind, i.text ?? i.tool?.name]);

describe("agy history from its database (a conversation begun in the Antigravity app; Discord: sukkk)", () => {
    it('reads each step as the transcript writes it', () => {
        const user = agyHistoryStep(...STEPS[0]);
        expect(user).toEqual({ step_index: 0, status: 'DONE', created_at: '2026-11-25T10:02:20Z', source: 'USER_EXPLICIT', type: 'USER_INPUT', content: '画一个架构图' });
        const plan = agyHistoryStep(...STEPS[1]);
        expect(plan).toMatchObject({
            type: 'PLANNER_RESPONSE',
            content: 'Looking at the project.',
            thinking: 'List the files first.',
            tool_calls: [{ name: 'run_command', args: { CommandLine: '"ls -la"', WaitMsBeforeAsync: '5000' } }],
        });
        expect(agyHistoryStep(...STEPS[2])).toMatchObject({ type: 'GENERIC', content: expect.stringContaining('a.txt') });
        expect(agyHistoryStep(...STEPS[3])).toBeNull();
        expect(agyHistoryStep(...STEPS[6])).toMatchObject({ type: 'ERROR_MESSAGE', error: 'PERMISSION_DENIED (code 403)' });
        expect(agyHistoryStep(1, 15, Buffer.from([0xff]))).toBeNull();
    });

    it('fills in the steps a resumed transcript starts after', () => {
        const { transcript } = conversation(ID, [
            line(5, 'USER_INPUT', { content: '<USER_REQUEST>\nthanks\n</USER_REQUEST>' }),
            line(6, 'PLANNER_RESPONSE', { content: 'You are welcome.' }),
        ]);
        const t = new HerdrTranscript(transcript, new HerdrImageStore(path.join(path.dirname(transcript), 'img')), false, 'agy');
        expect(shape(t)).toEqual([
            ['user', '画一个架构图'],
            ['thinking', 'List the files first.'],
            ['assistant', 'Looking at the project.'],
            ['tool', 'Bash'],
            ['assistant', 'There is one file.'],
            ['user', 'thanks'],
            ['assistant', 'You are welcome.'],
        ]);
        const bash = t.readBefore(-1, 100).items[3].tool!;
        expect(bash).toMatchObject({ done: true, result: 'a.txt' });
        expect(bash.input).toMatchObject({ command: 'ls -la' });
        // A client catching up from the start gets them too; one following on does not.
        expect(t.readSince(0, 100)!.items).toHaveLength(7);
        const end = t.readBefore(-1, 100).end;
        expect(t.readSince(end, 100)!.items).toHaveLength(0);
    });

    it('adds nothing to a transcript that starts at the first step', () => {
        const { transcript } = conversation(ID, [line(0, 'USER_INPUT', { content: 'hi' }), line(1, 'PLANNER_RESPONSE', { content: 'hello' })]);
        const t = new HerdrTranscript(transcript, null, false, 'agy');
        expect(shape(t)).toEqual([
            ['user', 'hi'],
            ['assistant', 'hello'],
        ]);
    });

    it('stands in a copy of the database for a conversation with no transcript yet', () => {
        const { root } = conversation(ID);
        const copies = tmp();
        const file = agyHistoryCopy(ID, [tmp(), root], copies)!;
        expect(file).toBe(path.join(copies, 'brain', ID, '.system_generated', 'logs', 'transcript.jsonl'));
        const t = new HerdrTranscript(file, null, false, 'agy');
        expect(shape(t).map(s => s[1])).toEqual([
            '画一个架构图',
            'List the files first.',
            'Looking at the project.',
            'Bash',
            'There is one file.',
            'thanks',
            'PERMISSION_DENIED (code 403)',
        ]);
        const before = fs.statSync(file).mtimeMs;
        expect(agyHistoryCopy(ID, [root], copies)).toBe(file);
        expect(fs.statSync(file).mtimeMs).toBe(before);
        expect(agyHistoryCopy('12725352-6b88-4136-a23e-f24663928457', [root], copies)).toBeNull();
        expect(isAgyHistoryCopy(file)).toBe(false); // under its own folder here, not the default one
    });

    it('reads nothing from a missing or foreign database', () => {
        expect(agyHistoryLines(path.join(tmp(), 'none.db')).length).toBe(0);
        const bad = path.join(tmp(), 'x.db');
        fs.writeFileSync(bad, 'not a database');
        expect(agyHistoryLines(bad).length).toBe(0);
    });
});
