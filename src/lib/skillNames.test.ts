import { describe, expect, it } from 'vitest';
import { resolveSkillNames } from './skillNames';

const catalog = [
    { id: 'dev-a', name: 'image-gen' },
    { id: 'dev-b', name: 'references' },
];

describe('resolveSkillNames', () => {
    it('prefers the catalog', () => {
        expect(resolveSkillNames(['dev-a', 'dev-b'], catalog)).toEqual(['image-gen', 'references']);
    });

    it('falls back to the persisted names for ids the catalog does not know', () => {
        const ids = ['pkg-a', 'dev-b', 'pkg-c'];
        expect(resolveSkillNames(ids, catalog, ids, ['image-gen', 'stale', 'programmatic-tools'])).toEqual(['image-gen', 'references', 'programmatic-tools']);
    });

    it('ignores persisted names that do not line up with the ids being shown', () => {
        expect(resolveSkillNames(['pkg-a'], catalog, ['pkg-a', 'pkg-b'], ['image-gen', 'references'])).toEqual(['pkg-a']);
        expect(resolveSkillNames(['pkg-a'], catalog, ['other'], ['image-gen'])).toEqual(['pkg-a']);
    });

    it('shows the id when nothing else is known', () => {
        expect(resolveSkillNames(['pkg-a'], catalog)).toEqual(['pkg-a']);
    });
});
