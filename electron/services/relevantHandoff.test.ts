import { describe, expect, it } from 'vitest';
import { RelevantHandoff } from './relevantHandoff';

describe('RelevantHandoff (G243)', () => {
    it('hands the search Go asked for to the turn, once', async () => {
        const h = new RelevantHandoff();
        await h.put('fix the build', Promise.resolve('## Relevant past activity\n- x'));
        const got = h.take('fix the build');
        expect(got).toBeDefined();
        expect(await got).toBe('## Relevant past activity\n- x');
        expect(h.take('fix the build')).toBeUndefined();
    });

    it('keeps a null answer: the turn finds nothing too', async () => {
        const h = new RelevantHandoff();
        await h.put('hello there', Promise.resolve(null));
        expect(await h.take('hello there')).toBeNull();
    });

    it('a different input searches anew', () => {
        const h = new RelevantHandoff();
        void h.put('a question', Promise.resolve('x'));
        expect(h.take('another question')).toBeUndefined();
    });

    it('forgets a search older than its window', () => {
        let t = 1_000;
        const h = new RelevantHandoff(30_000, () => t);
        void h.put('a question', Promise.resolve('x'));
        t += 30_001;
        expect(h.take('a question')).toBeUndefined();
    });
});
