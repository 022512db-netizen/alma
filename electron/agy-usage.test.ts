import { beforeEach, describe, expect, it, vi } from 'vitest';

const execFile = vi.hoisted(() => vi.fn());
vi.mock('node:child_process', () => ({ execFile }));
vi.mock('./acp-launch', () => ({
    augmentedAcpPath: () => ({ key: 'PATH', value: '/agy/bin' }),
    resolveAgyCliPath: () => '/agy/bin/agy',
}));

import { parseAgyUsage, readAgyUsage } from './agy-usage';

describe('agy usage', () => {
    it('reads each group and window, dropping the epoch reset of an untouched limit', () => {
        const out = [
            'Gemini Models\tWeekly Limit Remaining\t95%\t2026-12-08T08:24:50Z',
            'Gemini Models\tFive Hour Limit Remaining\t100%\t2026-12-05T14:40:07Z',
            'Claude and GPT models\tWeekly Limit Remaining\t100%\t1970-01-01T00:00:00Z',
            'Claude and GPT models\tFive Hour Limit Remaining\t12.5%\t1970-01-01T00:00:00Z',
            '',
            'some warning line',
        ].join('\n');
        expect(parseAgyUsage(out)).toEqual([
            { group: 'Gemini Models', window: 'weekly', remaining: 95, resetsAt: '2026-12-08T08:24:50.000Z' },
            { group: 'Gemini Models', window: 'fiveHour', remaining: 100, resetsAt: '2026-12-05T14:40:07.000Z' },
            { group: 'Claude and GPT models', window: 'weekly', remaining: 100 },
            { group: 'Claude and GPT models', window: 'fiveHour', remaining: 12.5 },
        ]);
    });

    it('returns nothing for output with no quota rows', () => {
        expect(parseAgyUsage('Error: not signed in\n')).toEqual([]);
    });

    describe('readAgyUsage', () => {
        beforeEach(() => execFile.mockReset());

        it("runs agy hidden and without its background updater, whose console window would flash on Windows", async () => {
            execFile.mockImplementation((_bin, _args, _opts, cb) => cb?.(null, 'G\tWeekly Limit Remaining\t50%\n', ''));
            await expect(readAgyUsage()).resolves.toEqual([{ group: 'G', window: 'weekly', remaining: 50 }]);
            const [bin, args, opts] = execFile.mock.calls[0];
            expect(bin).toBe('/agy/bin/agy');
            expect(args).toEqual(['usage']);
            expect(opts.windowsHide).toBe(true);
            expect(opts.env.PATH).toBe('/agy/bin');
            expect(opts.env.AGY_CLI_DISABLE_AUTO_UPDATE).toBe('true');
        });
    });
});
