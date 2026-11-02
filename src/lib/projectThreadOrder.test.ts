import { describe, expect, it } from 'vitest';

import { sortProjectThreads } from './projectThreadOrder';

const t = (id: string, updatedAt: string, isFavorited = false) => ({ id, updatedAt, isFavorited });

describe('sortProjectThreads', () => {
    it('puts starred threads first, each part newest first', () => {
        const threads = [
            t('a', '2026-01-05T00:00:00Z'),
            t('b', '2026-01-01T00:00:00Z', true),
            t('c', '2026-01-04T00:00:00Z'),
            t('d', '2026-01-03T00:00:00Z', true),
            t('e', '2026-01-02T00:00:00Z'),
        ];
        expect(sortProjectThreads(threads).map(x => x.id)).toEqual(['d', 'b', 'a', 'c', 'e']);
    });

    it('is plain recency when nothing is starred', () => {
        const threads = [t('a', '2026-01-01T00:00:00Z'), t('b', '2026-01-03T00:00:00Z'), t('c', '2026-01-02T00:00:00Z')];
        expect(sortProjectThreads(threads).map(x => x.id)).toEqual(['b', 'c', 'a']);
    });

    it('does not mutate the input and breaks ties by id', () => {
        const threads = [t('b', '2026-01-01T00:00:00Z'), t('a', '2026-01-01T00:00:00Z')];
        const sorted = sortProjectThreads(threads);
        expect(sorted.map(x => x.id)).toEqual(['a', 'b']);
        expect(threads.map(x => x.id)).toEqual(['b', 'a']);
    });
});
