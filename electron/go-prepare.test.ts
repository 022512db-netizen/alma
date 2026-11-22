import { afterEach, describe, expect, it, vi } from 'vitest';
import { compareGoHead, firstDifference } from './go-prepare';

describe('compareGoHead (G7a)', () => {
    afterEach(() => vi.restoreAllMocks());
    const node = { systemPrompt: 'BASE+GUIDE\n\nREFS', dynamicContext: 'DYN' };

    it('nothing asked of Go: no line', () => {
        const log = vi.spyOn(console, 'log').mockImplementation(() => {});
        expect(compareGoHead('t', undefined, node)).toBeNull();
        expect(log).not.toHaveBeenCalled();
    });

    it('agrees', () => {
        const log = vi.spyOn(console, 'log').mockImplementation(() => {});
        expect(compareGoHead('t', { result: { ...node } }, node)).toBe('agrees');
        expect(log.mock.calls[0][0]).toBe('[GoPrepare] thread t: head agrees with Go (16 chars)');
    });

    it('a Go fallback compares nothing', () => {
        const log = vi.spyOn(console, 'log').mockImplementation(() => {});
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        expect(compareGoHead('t', { fallback: 'skills' }, node)).toBe('skills');
        expect(log.mock.calls[0][0]).toBe('[GoPrepare] thread t: head not composed in Go (skills)');
        expect(warn).not.toHaveBeenCalled();
    });

    it('a mismatch names the side and the offset', () => {
        vi.spyOn(console, 'log').mockImplementation(() => {});
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        expect(compareGoHead('t', { result: { systemPrompt: 'BASE+GUIDE', dynamicContext: 'DYN!' } }, node)).toBe('mismatch');
        expect(warn.mock.calls.map((c) => String(c[0]).split(':')[0])).toEqual([
            '[GoPrepare] mismatch system prompt, thread t',
            '[GoPrepare] mismatch dynamic context, thread t',
        ]);
        expect(String(warn.mock.calls[0][0])).toContain('at 10 (go 10, node 16)');
    });

    it('firstDifference', () => {
        expect(firstDifference('abc', 'abd')).toBe('at 2 (go 3, node 3): go "abc" node "abd"');
    });
});
