import fs from 'fs';
import os from 'os';
import path from 'path';
import { pathToFileURL } from 'url';
import { afterEach, describe, expect, it } from 'vitest';
import { PI_LIVE_EXTENSION, PI_LIVE_EXTENSION_NAME, PiLiveFollow, piLiveDir, piSessionIdOf, syncPiLiveExtension } from './pi-live';

const dirs: string[] = [];
function home(): string {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'pi-live-'));
    dirs.push(dir);
    return dir;
}
afterEach(() => {
    for (const dir of dirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
});

function writeLive(h: string, id: string, message: Record<string, unknown>, mtime: number): void {
    const dir = piLiveDir(h);
    fs.mkdirSync(dir, { recursive: true });
    const file = path.join(dir, `${id}.json`);
    fs.writeFileSync(file, JSON.stringify({ v: 1, at: mtime, message }));
    fs.utimesSync(file, mtime / 1000, mtime / 1000);
}

describe('pi live extension', () => {
    it('is installed only where pi is, kept current, and removed with the setting', () => {
        const h = home();
        expect(syncPiLiveExtension(true, h)).toBeNull();
        fs.mkdirSync(path.join(h, '.pi', 'agent'), { recursive: true });
        const file = path.join(h, '.pi', 'agent', 'extensions', PI_LIVE_EXTENSION_NAME);
        expect(syncPiLiveExtension(true, h)).toBe(file);
        expect(fs.readFileSync(file, 'utf8')).toBe(PI_LIVE_EXTENSION);
        expect(syncPiLiveExtension(true, h)).toBeNull();
        fs.writeFileSync(file, PI_LIVE_EXTENSION.replace('EVERY_MS = 120', 'EVERY_MS = 50'));
        expect(syncPiLiveExtension(true, h)).toBe(file);
        expect(fs.readFileSync(file, 'utf8')).toBe(PI_LIVE_EXTENSION);
        expect(syncPiLiveExtension(false, h)).toBe(file);
        expect(fs.existsSync(file)).toBe(false);
    });

    it("leaves a copy that is the user's own", () => {
        const h = home();
        const file = path.join(h, '.pi', 'agent', 'extensions', PI_LIVE_EXTENSION_NAME);
        fs.mkdirSync(path.dirname(file), { recursive: true });
        fs.writeFileSync(file, 'export default function () {}\n');
        expect(syncPiLiveExtension(true, h)).toBeNull();
        expect(syncPiLiveExtension(false, h)).toBeNull();
        expect(fs.readFileSync(file, 'utf8')).toBe('export default function () {}\n');
    });

    // herdr's command line sets HERDR_ENV=1 in its panes; herdr-core
    // (Herdr.app) sets only HC_TERMINAL_ID, and its pi replies never streamed.
    it.each([
        ['herdr', { HERDR_ENV: '1' }, true],
        ['herdr-core', { HC_TERMINAL_ID: 't7' }, true],
        ['no herdr', {}, false],
    ] as const)('runs in a %s pane', async (_name, env, writes) => {
        const h = home();
        const saved = { HOME: process.env.HOME, HERDR_ENV: process.env.HERDR_ENV, HC_TERMINAL_ID: process.env.HC_TERMINAL_ID };
        process.env.HOME = h;
        delete process.env.HERDR_ENV;
        delete process.env.HC_TERMINAL_ID;
        Object.assign(process.env, env);
        try {
            const file = path.join(h, 'alma-live.mjs');
            fs.writeFileSync(file, PI_LIVE_EXTENSION);
            const mod = await import(/* @vite-ignore */ `${pathToFileURL(file).href}?t=${Date.now()}`);
            const on = new Map<string, (event: unknown, ctx: unknown) => void>();
            mod.default({ on: (name: string, fn: (event: unknown, ctx: unknown) => void) => on.set(name, fn) });
            const ctx = { mode: 'tui', sessionManager: { getSessionId: () => 'sess-1' } };
            on.get('session_start')?.({}, ctx);
            on.get('message_update')?.({ message: { role: 'assistant', timestamp: 1, content: [{ type: 'thinking', thinking: 'hm' }] } }, ctx);
            await new Promise(r => setTimeout(r, 200));
            const live = path.join(piLiveDir(h), 'sess-1.json');
            expect(fs.existsSync(live)).toBe(writes);
            if (writes) expect(JSON.parse(fs.readFileSync(live, 'utf8')).message.content[0].thinking).toBe('hm');
        } finally {
            for (const [k, v] of Object.entries(saved)) {
                if (v === undefined) delete process.env[k];
                else process.env[k] = v;
            }
        }
    });

    it("reads the session id from pi's file name", () => {
        expect(piSessionIdOf('/h/.pi/agent/sessions/--x--/2026-11-29T19-07-44-338Z_019acb4d-1c2e-7000-8000-0123456789ab.jsonl')).toBe(
            '019acb4d-1c2e-7000-8000-0123456789ab'
        );
        expect(piSessionIdOf('/h/s.jsonl')).toBeNull();
    });
});

describe('PiLiveFollow', () => {
    const parse = (m: { content?: unknown }) => [JSON.stringify(m.content)];

    it('gives the message being written each time it moves', () => {
        const h = home();
        const session = path.join(h, 'x_s1.jsonl');
        fs.writeFileSync(session, '');
        const f = new PiLiveFollow(session, 's1', h);
        expect(f.next(parse)).toBeNull();
        writeLive(h, 's1', { role: 'assistant', timestamp: 5, content: 'a' }, 1_000_000);
        expect(f.next(parse)).toEqual(['"a"']);
        expect(f.next(parse)).toBeNull(); // unchanged
        writeLive(h, 's1', { role: 'assistant', timestamp: 5, content: 'ab' }, 1_001_000);
        expect(f.next(parse)).toEqual(['"ab"']);
    });

    it('stops once the session file has the message finished', () => {
        const h = home();
        const session = path.join(h, 'x_s1.jsonl');
        fs.writeFileSync(session, '');
        const f = new PiLiveFollow(session, 's1', h);
        writeLive(h, 's1', { role: 'assistant', timestamp: 5, content: 'a' }, 1_000_000);
        expect(f.next(parse)).toEqual(['"a"']);
        f.finished([{ id: 'pi:5:1' }]);
        writeLive(h, 's1', { role: 'assistant', timestamp: 5, content: 'ab' }, 1_001_000);
        expect(f.next(parse)).toBeNull();
        writeLive(h, 's1', { role: 'assistant', timestamp: 9, content: 'next' }, 1_002_000);
        expect(f.next(parse)).toEqual(['"next"']);
    });

    it('skips a file left behind for a message the session already has', () => {
        const h = home();
        const session = path.join(h, 'x_s1.jsonl');
        fs.writeFileSync(session, JSON.stringify({ type: 'message', id: 'a', message: { role: 'assistant', timestamp: 7, content: [] } }) + '\n');
        writeLive(h, 's1', { role: 'assistant', timestamp: 7, content: 'stale' }, 1_000_000);
        expect(new PiLiveFollow(session, 's1', h).next(parse)).toBeNull();
    });
});
