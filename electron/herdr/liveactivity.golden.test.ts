/**
 * The differential golden for the phone's Live Activity (live-activity.ts
 * activityState and HerdrLiveActivity; server-go/internal/herdr/
 * liveactivity.go): every case in testdata/liveactivity-cases.json, a
 * snapshot's content-state or a run of a real HerdrLiveActivity in a temp
 * folder, its pushes recorded, a mocked clock and fake timers.
 * `HERDR_GOLDEN_UPDATE=1` writes liveactivity-golden.jsonl; otherwise the
 * output must equal it. The Go test (TestLiveActivityGolden) compares its
 * own output to the same file, byte for byte.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it, vi } from 'vitest';
import { activityState, HerdrLiveActivity, type HerdrActivityPush } from './live-activity';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'liveactivity-golden.jsonl');

type Json = any;

function runCase(c: Json, dir: string): unknown {
    if (c.state !== undefined) {
        const turns = c.turns ? new Map(Object.entries(c.turns as Record<string, string>)) : undefined;
        return activityState(c.state, turns);
    }
    const file = path.join(dir, 'data', 'live-activity.json');
    if (typeof c.file === 'string') {
        fs.mkdirSync(path.dirname(file), { recursive: true });
        fs.writeFileSync(file, c.file);
    }
    let clock = 1_000_000_000_000;
    let sent: HerdrActivityPush[] = [];
    const send = (p: HerdrActivityPush) => void sent.push(p);
    const now = () => clock;
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    let a = new HerdrLiveActivity(file, send, now);
    const steps: unknown[] = [];
    try {
        for (const st of (c.steps ?? []) as Json[]) {
            if (typeof st.now === 'number') {
                clock = st.now;
                continue;
            }
            sent = [];
            if (st.register) a.register(st.register, st.snap);
            else if ('update' in st) a.update(st.update);
            else if (st.title) a.setTurnTitle(st.title[0], st.title[1]);
            else if ('unregister' in st) a.unregister(st.unregister ?? undefined);
            else if (typeof st.advance === 'number') vi.advanceTimersByTime(st.advance);
            else if (st.reload) a = new HerdrLiveActivity(file, send, now);
            else throw new Error(`unknown step ${JSON.stringify(st)}`);
            steps.push({
                sent: JSON.parse(JSON.stringify(sent)),
                active: a.active,
                pending: (a as unknown as { pending: unknown }).pending !== null,
                file: fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : null,
            });
        }
    } finally {
        vi.clearAllTimers();
        vi.useRealTimers();
    }
    return steps;
}

describe('live activity golden', () => {
    it('matches liveactivity-golden.jsonl', () => {
        const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'liveactivity-cases.json'), 'utf8')).cases as Json[];
        const root = fs.realpathSync(fs.mkdtempSync(path.join(fs.realpathSync(os.tmpdir()), 'liveactivity-')));
        const lines: string[] = [];
        try {
            for (let i = 0; i < cases.length; i++) {
                const dir = path.join(root, 'c' + i);
                fs.mkdirSync(dir);
                lines.push(JSON.stringify({ name: cases[i].name, out: runCase(cases[i], dir) }));
            }
        } finally {
            fs.rmSync(root, { recursive: true, force: true });
        }
        if (process.env.HERDR_GOLDEN_UPDATE === '1') {
            fs.writeFileSync(GOLDEN, lines.join('\n') + '\n');
            return;
        }
        const want = fs.readFileSync(GOLDEN, 'utf8').trimEnd().split('\n');
        expect(lines.length).toBe(want.length);
        for (let i = 0; i < lines.length; i++) expect(lines[i], cases[i].name).toBe(want[i]);
    });
});
