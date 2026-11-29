import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { DEFAULT_ARCHIVE_SETTINGS, HerdrArchive } from './archive';

const tmp = () => path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-archive-')), 'sub', 'archived-tabs.json');

const chat = (session: string, at = 1) => ({
    archived_at: at,
    reason: 'auto' as const,
    workspace_id: 'w1',
    workspace: 'app',
    folder: '/code/app',
    tab: '',
    title: `about ${session}`,
    agent: 'claude',
    session,
    cwd: '/code/app',
    args: ['--model', 'opus'],
    last_active_at: 0,
});

describe('HerdrArchive', () => {
    it('keeps archived chats newest first, across restarts', () => {
        const file = tmp();
        const a = new HerdrArchive(file);
        expect(a.list()).toEqual([]);
        const one = a.add(chat('s1', 1));
        const two = a.add(chat('s2', 2));
        expect(a.list().map(c => c.session)).toEqual(['s2', 's1']);
        expect(one.id).not.toEqual(two.id);
        const b = new HerdrArchive(file);
        expect(b.list()).toEqual(a.list());
        expect(b.get(one.id)?.args).toEqual(['--model', 'opus']);
    });

    it('keeps one entry per session, and forgets one that is open again', () => {
        const a = new HerdrArchive(tmp());
        a.add(chat('s1', 1));
        a.add(chat('s2', 2));
        a.add(chat('s1', 3));
        expect(a.list().map(c => [c.session, c.archived_at])).toEqual([
            ['s1', 3],
            ['s2', 2],
        ]);
        expect(a.forgetSessions([{ agent: 'codex', session: 's1' }])).toBe(false);
        expect(a.forgetSessions([{ agent: 'claude', session: 's1' }])).toBe(true);
        expect(a.list().map(c => c.session)).toEqual(['s2']);
    });

    it('removes by id, and never drops an old entry by itself', () => {
        const a = new HerdrArchive(tmp());
        const first = a.add(chat('s0'));
        expect(a.remove('nope')).toBe(false);
        expect(a.remove(first.id)).toBe(true);
        for (let i = 0; i < 400; i++) a.add(chat(`s${i}`, i));
        expect(a.count()).toBe(400);
        expect(a.list()[0].session).toBe('s399');
        expect(a.list()[399].session).toBe('s0');
    });

    it('keeps the sleep settings within bounds, and drops the old auto-archive ones', () => {
        const file = tmp();
        fs.mkdirSync(path.dirname(file), { recursive: true });
        fs.writeFileSync(file, JSON.stringify({ settings: { enabled: true, max_tabs: 6, idle_hours: 3, sleep_minutes: 45 }, chats: [] }));
        const a = new HerdrArchive(file);
        expect(a.settings()).toEqual({ ...DEFAULT_ARCHIVE_SETTINGS, sleep_minutes: 45 });
        expect(a.setSettings({ sleep_minutes: 1, reap_minutes: 0 })).toEqual({ sleep_enabled: true, sleep_minutes: 5, reap_enabled: true, reap_minutes: 1 });
        a.setSettings({ sleep_enabled: false });
        expect(new HerdrArchive(file).settings()).toEqual({ sleep_enabled: false, sleep_minutes: 5, reap_enabled: true, reap_minutes: 1 });
        expect(JSON.parse(fs.readFileSync(file, 'utf8')).settings).not.toHaveProperty('enabled');
    });

    it('reads a broken file as empty', () => {
        const file = tmp();
        fs.mkdirSync(path.dirname(file), { recursive: true });
        fs.writeFileSync(file, '{"chats":[{"id":"x"},null,"y"]');
        expect(new HerdrArchive(file).list()).toEqual([]);
        fs.writeFileSync(file, JSON.stringify({ chats: [{ id: 'x' }, { id: 'y', agent: 'codex', session: 's' }] }));
        expect(new HerdrArchive(file).list().map(c => c.id)).toEqual(['y']);
    });
});
