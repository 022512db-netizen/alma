import { describe, expect, it } from 'vitest';
import { pickFavoriteModels } from './modelUtils';

describe('pickFavoriteModels', () => {
    const models = [{ value: 'a:1' }, { value: 'b:2' }, { value: 'c:3' }];

    it('returns starred models in the order they were starred, not list order', () => {
        expect(pickFavoriteModels(models, ['c:3', 'a:1']).map(m => m.value)).toEqual(['c:3', 'a:1']);
    });

    it('drops favorites that are not in the (filtered) list and tolerates an empty list', () => {
        expect(pickFavoriteModels(models, ['zzz', 'b:2'])).toEqual([{ value: 'b:2' }]);
        expect(pickFavoriteModels(models, [])).toEqual([]);
        expect(pickFavoriteModels([], ['a:1'])).toEqual([]);
    });
});
