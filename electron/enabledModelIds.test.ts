import { describe, expect, it } from 'vitest';
import { normalizeEnabledModelIds } from './enabledModelIds';

describe('normalizeEnabledModelIds', () => {
    it('collapses an object entry and a string entry for the same model into one ID', () => {
        expect(normalizeEnabledModelIds([{ id: 'gpt-5', name: 'GPT-5' }, 'gpt-5', 'o3'])).toEqual(['gpt-5', 'o3']);
    });

    it('drops duplicates and junk, keeping first-seen order', () => {
        expect(normalizeEnabledModelIds(['b', 'a', 'b', '', null, 3, { name: 'no id' }])).toEqual(['b', 'a']);
    });

    it('treats a non-array as empty', () => {
        expect(normalizeEnabledModelIds(undefined)).toEqual([]);
        expect(normalizeEnabledModelIds('gpt-5')).toEqual([]);
    });
});
