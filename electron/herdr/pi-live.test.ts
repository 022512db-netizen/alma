import fs from 'fs';
import os from 'os';
import path from 'path';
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
