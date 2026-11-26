import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { ARCHIVE_KEEP, DEFAULT_ARCHIVE_SETTINGS, HerdrArchive, pickArchivable, type ArchivePane, type ArchivePolicy } from './archive';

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

    it('removes by id and caps the list', () => {
        const a = new HerdrArchive(tmp());
        const first = a.add(chat('s0'));
        expect(a.remove('nope')).toBe(false);
        expect(a.remove(first.id)).toBe(true);
        for (let i = 0; i < ARCHIVE_KEEP + 5; i++) a.add(chat(`s${i}`, i));
        expect(a.count()).toBe(ARCHIVE_KEEP);
        expect(a.list()[0].session).toBe(`s${ARCHIVE_KEEP + 4}`);
    });

    it('keeps settings within bounds', () => {
        const file = tmp();
        const a = new HerdrArchive(file);
        expect(a.settings()).toEqual(DEFAULT_ARCHIVE_SETTINGS);
        expect(a.setSettings({ max_tabs: 0, idle_hours: -1 })).toEqual({ enabled: true, max_tabs: 1, idle_hours: 0.25, sleep_enabled: true, sleep_minutes: 30, reap_enabled: true, reap_minutes: 10 });
        a.setSettings({ enabled: false, max_tabs: 4.6 });
        expect(new HerdrArchive(file).settings()).toEqual({ enabled: false, max_tabs: 5, idle_hours: 0.25, sleep_enabled: true, sleep_minutes: 30, reap_enabled: true, reap_minutes: 10 });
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

const HOUR = 3_600_000;
const NOW = 100 * HOUR;

/** A workspace `w` with one-pane tabs, each an idle claude chat last used `ago[i]` hours ago. */
function workspace(w: string, ago: number[], extra: Partial<ArchivePane>[] = []) {
    const tabs = ago.map((_, i) => ({ tab_id: `${w}t${i}`, workspace_id: w }));
    const panes: (ArchivePane & { ago: number })[] = ago.map((h, i) => ({
        pane_id: `${w}p${i}`,
        tab_id: `${w}t${i}`,
        workspace_id: w,
        agent: 'claude',
        agent_status: 'idle',
        agent_session: { agent: 'claude', kind: 'id', value: `${w}s${i}` },
        ago: h,
        ...extra[i],
    }));
    return { tabs, panes };
}

function policy(snapshot: { panes: (ArchivePane & { ago: number })[] }, more: Partial<ArchivePolicy> = {}): ArchivePolicy {
    return {
        maxTabs: 3,
        idleMs: 2 * HOUR,
        now: NOW,
        perSweep: 10,
        lastActive: p => {
            const found = snapshot.panes.find(x => x.pane_id === p.pane_id);
            return found ? NOW - found.ago * HOUR : null;
        },
        keep: () => false,
        ...more,
    };
}

const ids = (c: { pane: ArchivePane }[]) => c.map(x => x.pane.pane_id);

describe('pickArchivable', () => {
    it('leaves a workspace at or under the limit alone', () => {
        const s = workspace('a', [10, 10, 10]);
        expect(pickArchivable(s, policy(s))).toEqual([]);
    });

    it('archives the longest idle chats until the workspace is back at the limit', () => {
        const s = workspace('a', [5, 1, 9, 3, 7]);
        expect(ids(pickArchivable(s, policy(s)))).toEqual(['ap2', 'ap4']);
    });

    it('never closes a chat in use, in view, unknown, or that could not come back', () => {
        const s = workspace(
            'a',
            [9, 9, 9, 9, 9, 9, 9, 9, 9],
            [
                { agent_status: 'working' },
                { agent_status: 'blocked' },
                { focused: true },
                { agent: 'agy', agent_session: { agent: 'agy', kind: 'id', value: 'x' } },
                { agent_session: null },
                { agent: null, agent_session: null },
            ]
        );
        // 9 tabs, limit 3: six to go, but only ap6, ap7, ap8 may.
        expect(ids(pickArchivable(s, policy(s)))).toEqual(['ap6', 'ap7', 'ap8']);
        expect(ids(pickArchivable(s, policy(s, { keep: p => p.pane_id === 'ap7' })))).toEqual(['ap6', 'ap8']);
        expect(ids(pickArchivable(s, policy(s, { lastActive: p => (p.pane_id === 'ap8' ? null : NOW - 9 * HOUR) })))).toEqual(['ap6', 'ap7']);
    });

    it('waits until a chat has been idle long enough', () => {
        const s = workspace('a', [1, 1, 1, 1, 3]);
        expect(ids(pickArchivable(s, policy(s)))).toEqual(['ap4']);
    });

    it('leaves tabs with splits, but counts them', () => {
        const s = workspace('a', [9, 9, 9, 9]);
        s.panes.push({ ...s.panes[0], pane_id: 'split', ago: 9 });
        expect(ids(pickArchivable(s, policy(s)))).toEqual(['ap1']);
    });

    it('counts each workspace on its own and caps one sweep', () => {
        const a = workspace('a', [9, 8, 7, 6]);
        const b = workspace('b', [20, 1, 1]);
        const s = { tabs: [...a.tabs, ...b.tabs], panes: [...a.panes, ...b.panes] };
        expect(ids(pickArchivable(s, policy(s)))).toEqual(['ap0']);
        const c = workspace('c', [30, 29, 28, 27, 26, 25]);
        const all = { tabs: [...s.tabs, ...c.tabs], panes: [...s.panes, ...c.panes] };
        expect(ids(pickArchivable(all, policy(all, { perSweep: 2 })))).toEqual(['cp0', 'cp1']);
    });

    it('opens omp and pi sessions as well', () => {
        const s = workspace(
            'a',
            [9, 9, 9, 9, 9],
            [
                { agent: 'omp', agent_session: { agent: 'pi', kind: 'path', value: '/s.jsonl' } },
                { agent: 'pi', agent_session: { agent: 'pi', kind: 'path', value: '/p.jsonl' } },
            ]
        );
        expect(ids(pickArchivable(s, policy(s)))).toEqual(['ap0', 'ap1']);
    });
});
