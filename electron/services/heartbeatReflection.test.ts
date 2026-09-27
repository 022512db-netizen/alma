import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../database-sqlite', () => ({ databaseService: { getSettings: () => null } }));

const { HeartbeatService } = await import('./heartbeatService');

// The self-reflection skill writes diaries to ~/.config/alma/memory/<date>.md;
// the heartbeat used to look in diary/, which nothing writes.
describe('heartbeat diary reflection checks', () => {
    let home: string;
    // The checks under test are private; reach them through a narrow view.
    let svc: {
        config: { timezone?: string };
        getDateStr(daysAgo: number): string;
        getMissedDiaryDates(n: number): string[];
        didReflectToday(): boolean;
    };
    const dir = () => path.join(home, '.config', 'alma');
    const write = (rel: string, body = 'x') => {
        const p = path.join(dir(), rel);
        fs.mkdirSync(path.dirname(p), { recursive: true });
        fs.writeFileSync(p, body);
    };

    beforeEach(() => {
        home = fs.mkdtempSync(path.join(os.tmpdir(), 'hb-reflect-'));
        vi.spyOn(os, 'homedir').mockReturnValue(home);
        svc = new HeartbeatService(0) as unknown as typeof svc;
        svc.config = { timezone: 'Asia/Shanghai' };
    });
    afterEach(() => {
        vi.restoreAllMocks();
        fs.rmSync(home, { recursive: true, force: true });
    });

    it('counts diaries in memory/ as written, so no false catch-up', () => {
        for (const i of [1, 2, 3]) write(`memory/${svc.getDateStr(i)}.md`);
        expect(svc.getMissedDiaryDates(3)).toEqual([]);
    });

    it('still accepts legacy diary/ entries and reports truly missing days', () => {
        write(`diary/${svc.getDateStr(1)}.md`);
        expect(svc.getMissedDiaryDates(2)).toEqual([svc.getDateStr(2)]);
    });

    it("today's notes alone don't count as tonight's diary; the skill's marker does", () => {
        const today = svc.getDateStr(0);
        write(`memory/${today}.md`, 'daytime notes');
        expect(svc.didReflectToday()).toBe(false);
        write('.last-reflection-date', `${today}\n`);
        expect(svc.didReflectToday()).toBe(true);
    });

    it('a catch-up marker for a past day does not mark today as done', () => {
        write('.last-reflection-date', svc.getDateStr(1));
        expect(svc.didReflectToday()).toBe(false);
        expect(svc.getMissedDiaryDates(1)).toEqual([]);
    });

    it('formats dates in the configured timezone', () => {
        expect(svc.getDateStr(0)).toMatch(/^\d{4}-\d{2}-\d{2}$/);
        svc.config = { timezone: 'Pacific/Kiritimati' };
        const kiri = svc.getDateStr(0);
        svc.config = { timezone: 'Pacific/Pago_Pago' };
        // UTC+14 vs UTC-11 are always on different calendar days
        expect(svc.getDateStr(0)).not.toBe(kiri);
    });
});
