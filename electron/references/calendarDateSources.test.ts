import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { mkdtemp, mkdir, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { parseDateRangeId } from '../../shared/lib/references/dateRange';

const fixture = vi.hoisted(() => ({ root: '', output: '', exitError: false, args: [] as string[], outputPath: '', calls: 0 }));
vi.mock('../headless/electron-shim', () => ({ app: { isPackaged: false, getAppPath: () => fixture.root } }));
vi.mock('node:child_process', () => ({
    execFile: (_file: string, args: string[], _options: unknown, callback: (error: Error | null, stdout: string, stderr: string) => void) => {
        fixture.calls++;
        fixture.args = args;
        fixture.outputPath = args[args.indexOf('--stdout') + 1];
        void writeFile(fixture.outputPath, fixture.output).then(() => callback(fixture.exitError ? new Error('open failed') : null, '', ''));
    },
}));
import { readCalendarDateSources } from './calendarDateSources';

const range = parseDateRangeId('2026-03-08..2026-03-09~America/New_York')!;
describe('explicit host calendar reads', () => {
    beforeEach(async () => {
        vi.spyOn(process, 'platform', 'get').mockReturnValue('darwin');
        fixture.root = await mkdtemp(path.join(tmpdir(), 'alma-calendar-test-'));
        await mkdir(path.join(fixture.root, 'caltool', 'CalTool.app'), { recursive: true });
        fixture.exitError = false;
        fixture.calls = 0;
        fixture.output = JSON.stringify({ status: 'ok', events: [] });
    });
    afterEach(async () => {
        vi.restoreAllMocks();
        await rm(fixture.root, { recursive: true, force: true });
    });
    it('owns a separate helper and preserves exact DST instants/exclusive overlap', async () => {
        const event = (title: string, startDate: string, endDate: string) => ({ title, startDate, endDate, isAllDay: false });
        fixture.output = JSON.stringify({
            status: 'ok',
            hasMore: true,
            events: [
                event('before', '2026-03-08T04:00:00Z', range.startAt),
                event('inside', range.startAt, '2026-03-08T06:00:00Z'),
                event('spans start', '2026-03-08T04:00:00Z', '2026-03-08T06:00:00Z'),
                event('exclusive end', range.endAt, '2026-03-09T05:00:00Z'),
            ],
        });
        const result = await readCalendarDateSources(range);
        expect(result.events.map(item => item.title)).toEqual(['inside', 'spans start']);
        expect(result).toMatchObject({ status: 'ok', hasMore: true, schedulingAuthorized: false });
        expect(fixture.args).toContain('-n');
        expect(fixture.args.slice(fixture.args.indexOf('--args') + 1)).toEqual([
            'events',
            '--from-at',
            '2026-03-08T05:00:00.000Z',
            '--to-at',
            '2026-03-09T04:00:00.000Z',
            '--json',
        ]);
        await expect(readFile(fixture.outputPath)).rejects.toMatchObject({ code: 'ENOENT' });
    });
    it('preserves permission/timeout JSON errors even when the helper exits nonzero', async () => {
        fixture.exitError = true;
        fixture.output = JSON.stringify({ status: 'error', error: 'ACCESS_TIMEOUT: permission did not respond' });
        await expect(readCalendarDateSources(range)).rejects.toThrow('ACCESS_TIMEOUT');
        await expect(readFile(fixture.outputPath)).rejects.toMatchObject({ code: 'ENOENT' });
    });
    it('does not turn failed/malformed helper output into empty success', async () => {
        fixture.output = '';
        await expect(readCalendarDateSources(range)).rejects.toThrow('no results were read');
        fixture.output = JSON.stringify({ status: 'ok', events: [{ title: 'invalid' }] });
        await expect(readCalendarDateSources(range)).rejects.toThrow();
        fixture.output = JSON.stringify({ status: 'ok', events: [] });
        fixture.exitError = true;
        await expect(readCalendarDateSources(range)).rejects.toThrow('not confirmed');
    });
    it('reports unavailable native sources and rejects invalid/unbounded reads before launch', async () => {
        vi.spyOn(process, 'platform', 'get').mockReturnValue('win32');
        expect(await readCalendarDateSources(range)).toMatchObject({ status: 'unsupported' });
        expect(fixture.calls).toBe(0);
        await expect(readCalendarDateSources({ ...range, endAt: range.startAt })).rejects.toThrow('valid calendar ranges');
        await expect(readCalendarDateSources({ ...range, endAt: '2028-03-09T04:00:00Z' })).rejects.toThrow('at most one year');
        expect(fixture.calls).toBe(0);
    });
});
