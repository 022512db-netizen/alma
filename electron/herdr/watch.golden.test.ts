/**
 * The differential golden for followed herdr chats (watch.ts;
 * server-go/internal/herdr/watch.go): every case in
 * testdata/watch-cases.json runs one part of it: retryableTransportError,
 * HerdrTransportRetries over a run of stops, isStop, a HerdrTaskWatches
 * over a run of calls on a fake clock (with the file it writes after each),
 * followedChats, the chat-item readers (waitsOnItself, lastReply,
 * waitsOnAnswer, pendingQuestion), promptText over a parsed screen, or
 * stopBrief. `HERDR_GOLDEN_UPDATE=1` writes watch-golden.jsonl; otherwise
 * the output must equal it. The Go test (TestWatchGolden) compares its own
 * output to the same file, byte for byte.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { parsePrompt } from '../../shared/lib/herdr/prompt';
import {
    followedChats,
    HerdrTaskWatches,
    HerdrTransportRetries,
    isStop,
    lastReply,
    pendingQuestion,
    promptText,
    retryableTransportError,
    stopBrief,
    waitsOnAnswer,
    waitsOnItself,
} from './watch';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'watch-golden.jsonl');

const snap = (v: unknown) => JSON.parse(JSON.stringify(v ?? null));

function runWatches(c: any): unknown {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'watch-golden-'));
    try {
        const file = c.noFile ? null : path.join(dir, 'watches.json');
        if (file && c.initial !== undefined) fs.writeFileSync(file, c.initial);
        let now = c.start;
        let changes = 0;
        const make = () => new HerdrTaskWatches(file, () => now, () => changes++);
        let ws = make();
        const out: unknown[] = [];
        for (const op of c.ops) {
            let r: unknown = null;
            switch (op.op) {
                case 'watch':
                    ws.watch(op.w);
                    break;
                case 'all':
                    r = ws.all();
                    break;
                case 'active':
                    ws.active(op.pane);
                    break;
                case 'idle':
                    r = op.ms === undefined ? ws.idle() : ws.idle(op.ms);
                    break;
                case 'postpone':
                    ws.postpone(op.pane);
                    break;
                case 'checkedOn':
                    r = ws.checkedOn(op.pane);
                    break;
                case 'get':
                    r = ws.get(op.pane);
                    break;
                case 'stopped':
                    r = ws.stopped(op.pane);
                    break;
                case 'unwatch':
                    ws.unwatch(op.pane);
                    break;
                case 'keepOnly':
                    ws.keepOnly(new Set(op.panes));
                    break;
                case 'tick':
                    now += op.ms;
                    break;
                case 'reload':
                    ws = make();
                    break;
            }
            out.push({ op: op.op, r: snap(r), changes, file: file && fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : null });
        }
        return out;
    } finally {
        fs.rmSync(dir, { recursive: true, force: true });
    }
}

function runCase(c: any): unknown {
    switch (c.kind) {
        case 'transport':
            return retryableTransportError(c.reply);
        case 'retries': {
            const r = new HerdrTransportRetries();
            return c.steps.map(([pane, reply]: [string, string | null]) => ({ step: r.onStop(pane, reply), attempts: r.attempts(pane) }));
        }
        case 'isStop':
            return isStop(c.from, c.to);
        case 'watches':
            return runWatches(c);
        case 'followed':
            return followedChats(c.watches, c.snapshot, c.online);
        case 'items':
            return {
                waitsOnItself: waitsOnItself(c.items, c.now),
                lastReply: lastReply(c.items),
                waitsOnAnswer: waitsOnAnswer(c.items),
                pendingQuestion: pendingQuestion(c.items),
            };
        case 'prompt': {
            const p = parsePrompt(c.screen);
            return p ? promptText(p) : null;
        }
        case 'brief':
            return stopBrief({ ...c.stop, prompt: c.stop.screen ? parsePrompt(c.stop.screen) : null });
    }
    throw new Error(`unknown kind ${c.kind}`);
}

describe('watch golden', () => {
    it('matches watch-golden.jsonl', () => {
        const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'watch-cases.json'), 'utf8')).cases as any[];
        const lines = cases.map(c => JSON.stringify({ name: c.name, out: runCase(c) }));
        if (process.env.HERDR_GOLDEN_UPDATE === '1') {
            fs.writeFileSync(GOLDEN, lines.join('\n') + '\n');
            return;
        }
        const want = fs.readFileSync(GOLDEN, 'utf8').trimEnd().split('\n');
        expect(lines.length).toBe(want.length);
        for (let i = 0; i < lines.length; i++) expect(lines[i], cases[i].name).toBe(want[i]);
    });
});
