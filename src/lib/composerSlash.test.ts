import { describe, expect, it } from 'vitest';
import { findSlashTrigger, openSlashTrigger } from './composerSlash';

describe('findSlashTrigger', () => {
    it('finds a "/" word at the end of the draft', () => {
        expect(findSlashTrigger('/')).toEqual({ start: 0, query: '' });
        expect(findSlashTrigger('/comp')).toEqual({ start: 0, query: 'comp' });
        expect(findSlashTrigger('hello /sk')).toEqual({ start: 6, query: 'sk' });
    });

    it('ignores a "/" inside a word or a finished word', () => {
        expect(findSlashTrigger('')).toBeNull();
        expect(findSlashTrigger('a/b')).toBeNull();
        expect(findSlashTrigger('/compact ')).toBeNull();
    });
});

describe('openSlashTrigger', () => {
    it('opens for a "/" nobody closed', () => {
        expect(openSlashTrigger('/', null)).toEqual({ trigger: { start: 0, query: '' }, closedAt: null });
    });

    it('stays closed while the closed "/" is still being typed after', () => {
        expect(openSlashTrigger('/', 0)).toEqual({ trigger: null, closedAt: 0 });
        expect(openSlashTrigger('/hello', 0)).toEqual({ trigger: null, closedAt: 0 });
    });

    it('forgets the closed "/" once it is gone, so a fresh "/" opens again', () => {
        const cleared = openSlashTrigger('', 0);
        expect(cleared).toEqual({ trigger: null, closedAt: null });
        expect(openSlashTrigger('/', cleared.closedAt).trigger).toEqual({ start: 0, query: '' });
    });

    it('opens for a new "/" later in the draft', () => {
        const done = openSlashTrigger('/x ', 0);
        expect(done.closedAt).toBeNull();
        expect(openSlashTrigger('/x /', 0).trigger).toEqual({ start: 3, query: '' });
    });
});
