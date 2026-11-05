import { describe, expect, it } from 'vitest';
import { settleFinishedStepParts } from './settle-step-parts';

describe('settleFinishedStepParts', () => {
    it('finishes the trailing reasoning a steering fold leaves behind', () => {
        const parts = [
            { type: 'step-start' },
            { type: 'tool-Bash', state: 'output-available' },
            { type: 'step-start' },
            { type: 'reasoning', state: 'streaming', text: 'thinking' },
        ];
        const settled = settleFinishedStepParts(parts);
        expect(settled?.map(p => p.state)).toEqual([undefined, 'output-available', undefined, 'done']);
        expect(parts[3].state).toBe('streaming');
    });

    it('settles streaming text too and leaves tools alone', () => {
        const settled = settleFinishedStepParts([
            { type: 'text', state: 'streaming' },
            { type: 'tool-Read', state: 'input-available' },
        ]);
        expect(settled?.map(p => p.state)).toEqual(['done', 'input-available']);
    });

    it('returns null when nothing is streaming', () => {
        expect(settleFinishedStepParts([{ type: 'reasoning', state: 'done' }])).toBeNull();
        expect(settleFinishedStepParts([])).toBeNull();
        expect(settleFinishedStepParts(undefined)).toBeNull();
    });
});
