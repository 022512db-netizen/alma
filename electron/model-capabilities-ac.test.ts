import { describe, expect, it } from 'vitest';
import { buildKnownModelAC, matchKnownModelAC } from './model-capabilities';

function linearExtract(keys: string[], modelId: string): string | undefined {
    const modelIdLower = modelId.toLowerCase();
    let bestMatch: string | undefined;
    let bestLen = 0;
    for (const knownId of keys) {
        const kl = knownId.toLowerCase();
        if (modelIdLower.includes(kl) && kl.length > bestLen) {
            bestMatch = knownId;
            bestLen = kl.length;
        }
    }
    return bestMatch;
}

describe('KnownModelAC (modelcaps substring matcher)', () => {
    it('matches linear Object.keys scan across ties, casing, overlaps, and unicode', () => {
        const keys = [
            '',
            'bar',
            'GPT-4',
            'gpt-4',
            'ab',
            'abc',
            'bc',
            'a',
            'c',
            'claude-opus-4-5',
            'openai:gpt-4o',
            'gpt-4o-mini',
            'deepseek-r1',
            'deepseek-r1-0528',
            '模型-v1',
            '模型-v1-pro',
            'xyz',
            'wxy',
        ];
        const ac = buildKnownModelAC(keys);
        const queries = [
            '',
            'nope',
            'abcbar', // equal-length tie at different positions: 'bar' (idx 1) beats 'abc' (idx 5)
            'barabc',
            'GPT-4-x', // case tie: 'GPT-4' (idx 2) beats 'gpt-4' (idx 3)
            'wxyz', // overlapping equal-length tie: 'xyz' (idx 16) beats 'wxy' (idx 17)
            'ab',
            'xabcy',
            'gemini-claude-opus-4-5-thinking',
            'proxy/openai:gpt-4o-mini-2024',
            'my-deepseek-r1-0528-turbo',
            'prefix-模型-v1-pro-fast',
            'prefix-模型-v1-lite',
        ];
        for (const q of queries) {
            expect(matchKnownModelAC(ac, q.toLowerCase())).toBe(linearExtract(keys, q));
        }
    });

    it('returns null/undefined cleanly on empty catalogs', () => {
        expect(buildKnownModelAC([])).toBeNull();
        expect(buildKnownModelAC(['', ''])).toBeNull();
        expect(matchKnownModelAC(null, 'gpt-4o')).toBeUndefined();
    });
});
