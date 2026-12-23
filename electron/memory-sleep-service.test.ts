import { describe, expect, it } from 'vitest';
import {
    buildSynthesisMetadata,
    cosineSimilarity,
    localDateKey,
    nearDuplicates,
    normalizeMemoryContent,
    parseDailyTime,
    parseMergeResponse,
    pickRepresentative,
    shouldBackOff,
    splitCluster,
    survivorRank,
} from './memory-sleep-helpers';
import type { Memory, MemoryMetadata } from './database-schema';

const makeMemory = (overrides: Partial<Memory> & { meta?: Partial<MemoryMetadata> } = {}): Memory => {
    const { meta, ...rest } = overrides;
    return {
        id: rest.id ?? 'm',
        content: rest.content ?? 'content',
        metadata: { source: 'manual', ...meta } as MemoryMetadata,
        threadId: rest.threadId ?? null,
        messageId: rest.messageId ?? null,
        userId: rest.userId ?? null,
        createdAt: rest.createdAt ?? '2026-05-01T00:00:00.000Z',
        updatedAt: rest.updatedAt ?? '2026-05-01T00:00:00.000Z',
    } as Memory;
};

describe('parseDailyTime', () => {
    it('parses canonical HH:MM', () => {
        expect(parseDailyTime('03:00')).toEqual({ hour: 3, minute: 0 });
        expect(parseDailyTime('23:45')).toEqual({ hour: 23, minute: 45 });
    });

    it('accepts single-digit hour', () => {
        expect(parseDailyTime('3:05')).toEqual({ hour: 3, minute: 5 });
    });

    it('trims surrounding whitespace', () => {
        expect(parseDailyTime('  09:30 ')).toEqual({ hour: 9, minute: 30 });
    });

    it('rejects out-of-range values', () => {
        expect(parseDailyTime('24:00')).toBeNull();
        expect(parseDailyTime('12:60')).toBeNull();
    });

    it('rejects malformed input', () => {
        expect(parseDailyTime('')).toBeNull();
        expect(parseDailyTime('3pm')).toBeNull();
        expect(parseDailyTime('03')).toBeNull();
        expect(parseDailyTime('03:5')).toBeNull(); // require 2-digit minute
    });
});

describe('localDateKey', () => {
    it('returns YYYY-MM-DD for the local timezone', () => {
        // Local-time year/month/day is what we care about — using
        // explicit constructors so the test is timezone-independent.
        const d = new Date(2026, 4, 8, 14, 30, 0); // 2026-05-08 14:30 local
        expect(localDateKey(d)).toBe('2026-05-08');
    });

    it('zero-pads single-digit months and days', () => {
        const d = new Date(2026, 0, 3, 0, 0, 0); // 2026-01-03 local
        expect(localDateKey(d)).toBe('2026-01-03');
    });
});

describe('shouldBackOff', () => {
    const today = '2026-05-08';
    const todayDate = new Date(2026, 4, 8, 12, 0, 0);
    const yesterdayDate = new Date(2026, 4, 7, 23, 50, 0);

    it('returns false when no recent runs', () => {
        expect(shouldBackOff([], today, 3)).toBe(false);
    });

    it('returns false when only some recent runs failed', () => {
        expect(
            shouldBackOff(
                [
                    { status: 'failed', startedAt: todayDate.toISOString() },
                    { status: 'failed', startedAt: todayDate.toISOString() },
                ],
                today,
                3
            )
        ).toBe(false);
    });

    it('returns true after threshold consecutive failures today', () => {
        expect(
            shouldBackOff(
                [
                    { status: 'failed', startedAt: todayDate.toISOString() },
                    { status: 'failed', startedAt: todayDate.toISOString() },
                    { status: 'failed', startedAt: todayDate.toISOString() },
                ],
                today,
                3
            )
        ).toBe(true);
    });

    it('resets when the latest run is from a previous day', () => {
        expect(
            shouldBackOff(
                [
                    { status: 'failed', startedAt: yesterdayDate.toISOString() },
                    { status: 'failed', startedAt: yesterdayDate.toISOString() },
                    { status: 'failed', startedAt: yesterdayDate.toISOString() },
                ],
                today,
                3
            )
        ).toBe(false);
    });

    it('breaks the streak as soon as a non-failed run is encountered', () => {
        expect(
            shouldBackOff(
                [
                    { status: 'failed', startedAt: todayDate.toISOString() },
                    { status: 'completed', startedAt: todayDate.toISOString() },
                    { status: 'failed', startedAt: todayDate.toISOString() },
                    { status: 'failed', startedAt: todayDate.toISOString() },
                ],
                today,
                3
            )
        ).toBe(false);
    });
});

describe('normalizeMemoryContent', () => {
    it('NFC-normalizes equivalent unicode forms', () => {
        // U+00E9 ("é" precomposed) vs "é" (decomposed)
        const precomposed = 'café';
        const decomposed = 'café';
        expect(normalizeMemoryContent(precomposed)).toBe(normalizeMemoryContent(decomposed));
    });

    it('collapses runs of whitespace', () => {
        expect(normalizeMemoryContent('User  is\there\n\nyes')).toBe('User is here yes');
    });

    it('trims surrounding whitespace', () => {
        expect(normalizeMemoryContent('   hi   \n')).toBe('hi');
    });

    it('treats trailing newline as a duplicate', () => {
        expect(normalizeMemoryContent('User is yetone.')).toBe(normalizeMemoryContent('User is yetone.\n'));
    });
});

describe('cosineSimilarity', () => {
    it('returns 1 for identical vectors', () => {
        const a = new Float32Array([1, 2, 3]);
        const b = new Float32Array([1, 2, 3]);
        expect(cosineSimilarity(a, b)).toBeCloseTo(1, 6);
    });

    it('returns 0 for orthogonal vectors', () => {
        const a = new Float32Array([1, 0]);
        const b = new Float32Array([0, 1]);
        expect(cosineSimilarity(a, b)).toBeCloseTo(0, 6);
    });

    it('returns 0 for mismatched lengths', () => {
        const a = new Float32Array([1, 2]);
        const b = new Float32Array([1, 2, 3]);
        expect(cosineSimilarity(a, b)).toBe(0);
    });

    it('returns 0 when either vector is all zeros', () => {
        const a = new Float32Array([0, 0, 0]);
        const b = new Float32Array([1, 2, 3]);
        expect(cosineSimilarity(a, b)).toBe(0);
    });
});

describe('survivorRank / pickRepresentative', () => {
    it('prefers permanent over temporary', () => {
        const a = makeMemory({ id: 'a', meta: { durability: 'temporary', importance: 1 } });
        const b = makeMemory({ id: 'b', meta: { durability: 'permanent', importance: 0 } });
        expect(survivorRank(b)).toBeGreaterThan(survivorRank(a));
        expect(pickRepresentative([a, b]).id).toBe('b');
    });

    it('uses importance as a secondary tiebreak', () => {
        const a = makeMemory({ id: 'a', meta: { durability: 'permanent', importance: 0.2 } });
        const b = makeMemory({ id: 'b', meta: { durability: 'permanent', importance: 0.8 } });
        expect(pickRepresentative([a, b]).id).toBe('b');
    });

    it('falls back to recency when other fields tie', () => {
        const older = makeMemory({ id: 'older', updatedAt: '2026-01-01T00:00:00.000Z', meta: { durability: 'permanent', importance: 0.5 } });
        const newer = makeMemory({ id: 'newer', updatedAt: '2026-06-01T00:00:00.000Z', meta: { durability: 'permanent', importance: 0.5 } });
        expect(pickRepresentative([older, newer]).id).toBe('newer');
    });
});

describe('buildSynthesisMetadata', () => {
    it('always stamps the sleep-merged tag', () => {
        const m = makeMemory({ meta: { durability: 'permanent' } });
        const meta = buildSynthesisMetadata([m], m, 'permanent');
        expect(meta.tags).toContain('sleep-merged');
    });

    it('unions cluster tags without duplication', () => {
        const a = makeMemory({ id: 'a', meta: { tags: ['profile', 'identity'] } });
        const b = makeMemory({ id: 'b', meta: { tags: ['identity', 'preference'] } });
        const meta = buildSynthesisMetadata([a, b], a, 'permanent');
        expect((meta.tags ?? []).sort()).toEqual(['identity', 'preference', 'profile', 'sleep-merged']);
    });

    it('inherits importance from the representative', () => {
        const rep = makeMemory({ id: 'rep', meta: { importance: 0.7 } });
        const other = makeMemory({ id: 'other', meta: { importance: 0.1 } });
        const meta = buildSynthesisMetadata([rep, other], rep, 'permanent');
        expect(meta.importance).toBe(0.7);
    });

    it('takes the max accessCount across the cluster', () => {
        const a = makeMemory({ id: 'a', meta: { accessCount: 5 } });
        const b = makeMemory({ id: 'b', meta: { accessCount: 12 } });
        const c = makeMemory({ id: 'c', meta: { accessCount: 3 } });
        const meta = buildSynthesisMetadata([a, b, c], a, 'permanent');
        expect(meta.accessCount).toBe(12);
    });

    it('passes through the requested durability', () => {
        const m = makeMemory();
        expect(buildSynthesisMetadata([m], m, 'temporary').durability).toBe('temporary');
        expect(buildSynthesisMetadata([m], m, 'permanent').durability).toBe('permanent');
    });

    it('keeps whose the memory is and that screen activity taught it', () => {
        const act = makeMemory({ meta: { activitySource: 'activity_session' } });
        expect(buildSynthesisMetadata([act], act, 'permanent').activitySource).toBe('activity_session');
        const bot = makeMemory({ meta: { botId: 'bot_d' } });
        const meta = buildSynthesisMetadata([bot], bot, 'permanent');
        expect(meta.botId).toBe('bot_d');
        expect('activitySource' in meta).toBe(false);
    });
});

describe('parseMergeResponse', () => {
    const cluster = [{ id: 'a' }, { id: 'b' }, { id: 'c' }];

    it('returns empty when no JSON is present', () => {
        expect(parseMergeResponse('No, thanks.', cluster)).toEqual({ deleteIds: [], synthesize: [] });
    });

    it('parses straight JSON object', () => {
        const out = parseMergeResponse('{"delete":["a"],"synthesize":[]}', cluster);
        expect(out.deleteIds).toEqual(['a']);
        expect(out.synthesize).toEqual([]);
    });

    it('extracts JSON from a markdown code fence', () => {
        const text = 'Sure, here you go:\n```json\n{"delete":["a","b"],"synthesize":[{"content":"merged","durability":"permanent"}]}\n```';
        const out = parseMergeResponse(text, cluster);
        expect(out.deleteIds.sort()).toEqual(['a', 'b']);
        expect(out.synthesize).toEqual([{ content: 'merged', durability: 'permanent' }]);
    });

    it('drops delete ids that are not in the cluster', () => {
        const out = parseMergeResponse('{"delete":["a","does-not-exist"],"synthesize":[]}', cluster);
        expect(out.deleteIds).toEqual(['a']);
    });

    it('drops synthesize entries with empty content', () => {
        const out = parseMergeResponse(
            '{"delete":[],"synthesize":[{"content":"   ","durability":"permanent"},{"content":"keep","durability":"permanent"}]}',
            cluster
        );
        expect(out.synthesize).toEqual([{ content: 'keep', durability: 'permanent' }]);
    });

    it('coerces unknown durability to permanent', () => {
        const out = parseMergeResponse('{"delete":[],"synthesize":[{"content":"x","durability":"forever"}]}', cluster);
        expect(out.synthesize[0].durability).toBe('permanent');
    });

    it('returns empty on invalid JSON', () => {
        expect(parseMergeResponse('{ delete: [a] }', cluster)).toEqual({ deleteIds: [], synthesize: [] });
    });

    it('handles missing fields gracefully', () => {
        expect(parseMergeResponse('{}', cluster)).toEqual({ deleteIds: [], synthesize: [] });
        expect(parseMergeResponse('{"delete":null}', cluster)).toEqual({ deleteIds: [], synthesize: [] });
    });
});

// Same cases as server-go/internal/memories/sleep_similarity_test.go.
describe('nearDuplicates', () => {
    const near =
        (...pairs: string[]) =>
        (a: string, b: string) =>
            pairs.includes(`${a}${b}`) || pairs.includes(`${b}${a}`);
    const a = makeMemory({ id: 'a', meta: { importance: 1 } });
    const b = makeMemory({ id: 'b', meta: { importance: 0.5 } });
    const c = makeMemory({ id: 'c', meta: { importance: 0.1 } });

    it('archives only what is close to the survivor itself', () => {
        const out = nearDuplicates([c, b, a], near('ab'));
        expect(out.merges.map(m => [m.keep.id, m.losers.map(l => l.id)])).toEqual([['a', ['b']]]);
        expect(out.rest.map(m => m.id)).toEqual(['c', 'a']);
    });

    it('does not chain through a memory it archived', () => {
        const out = nearDuplicates([a, b, c], near('ab', 'bc'));
        expect(out.merges.map(m => [m.keep.id, m.losers.map(l => l.id)])).toEqual([['a', ['b']]]);
        expect(out.rest.map(m => m.id)).toEqual(['a', 'c']);
    });
});

describe('splitCluster', () => {
    it('joins the closest pairs until a group would pass the limit', () => {
        const pair = (x: string, y: string, sim: number) => ({ a: x, b: y, sim });
        const out = splitCluster(
            [pair('a', 'b', 0.9), pair('b', 'c', 0.97), pair('d', 'e', 0.96), pair('c', 'd', 0.89), pair('a', 'c', 0.91), pair('e', 'f', 0.8)],
            3
        );
        expect(out).toEqual({
            groups: [
                ['b', 'c', 'a'],
                ['d', 'e'],
            ],
            bound: 0.9,
        });
        expect(splitCluster([pair('a', 'b', 1)], 1).groups).toEqual([]);
    });
});
