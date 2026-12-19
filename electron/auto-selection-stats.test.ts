import { describe, expect, it } from 'vitest';
import { autoSelectionTimer, skillPickFailed } from './auto-selection-stats';

describe('autoSelectionTimer (Discord: jujuxia)', () => {
    it('notes the model, the wait and a pick back in time', async () => {
        let t = 1000;
        const timer = autoSelectionTimer(() => t);
        const p = timer.track('tools', () => 'p1:mini', 2000, Promise.resolve({ tools: ['Bash'] }));
        t = 1840;
        await p;
        expect(timer.stats()).toEqual({ tools: { model: 'p1:mini', ms: 840, waitMs: 2000, outcome: 'picked' } });
    });

    it('marks a pick the reply stopped waiting for, and one that failed', async () => {
        let t = 0;
        const timer = autoSelectionTimer(() => t);
        const tools = timer.track(
            'tools',
            () => 'p1:mini',
            2000,
            new Promise<null>(r => setTimeout(() => {
                timer.timedOut('tools');
                r(null);
            }, 0))
        );
        const skills = timer.track('skills', () => 'p2:flash', 5000, Promise.resolve({ skillIds: [], reasoning: 'Analysis failed' }), skillPickFailed);
        t = 2000;
        await Promise.all([tools, skills]);
        expect(timer.stats()?.tools?.outcome).toBe('timeout');
        expect(timer.stats()?.skills).toEqual({ model: 'p2:flash', ms: 2000, waitMs: 5000, outcome: 'failed' });
    });

    it('is nothing when no pick ran, and leaves out an unresolved model', async () => {
        expect(autoSelectionTimer().stats()).toBeUndefined();
        const timer = autoSelectionTimer(() => 0);
        await timer.track('skills', () => undefined, 2000, Promise.resolve<{ skillIds: string[]; reasoning?: string }>({ skillIds: ['a'] }), skillPickFailed);
        expect(timer.stats()).toEqual({ skills: { ms: 0, waitMs: 2000, outcome: 'picked' } });
    });
});
