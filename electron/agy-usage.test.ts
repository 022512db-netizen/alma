import { describe, expect, it } from 'vitest';
import { parseAgyUsage } from './agy-usage';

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
});
