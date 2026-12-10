import { describe, expect, it } from 'vitest';
import { RelevantHandoff, relevantForGo } from './relevantHandoff';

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

    it('a cold model is the turn\'s answer too, not a search of the model loaded since', async () => {
        const h = new RelevantHandoff();
        let searched = 0;
        const search = async () => {
            searched++;
            return '## Relevant past activity';
        };
        expect(await relevantForGo(h, 'fix the build', false, search)).toBeNull();
        expect(searched).toBe(0);
        const got = h.take('fix the build');
        expect(got).toBeDefined();
        expect(await got).toBeNull();
        expect(await relevantForGo(h, 'fix the build', true, search)).toBe('## Relevant past activity');
        expect(await h.take('fix the build')).toBe('## Relevant past activity');
        expect(searched).toBe(1);
    });
});
