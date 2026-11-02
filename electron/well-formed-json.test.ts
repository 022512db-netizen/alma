import { describe, expect, it } from 'vitest';
import { wellFormedJsonStringify } from './well-formed-json';

describe('wellFormedJsonStringify', () => {
    it('replaces half of an emoji cut by a slice with U+FFFD', () => {
        const title = '定时任务 😀'.slice(0, -1);
        const text = wellFormedJsonStringify({ title, messages: [{ text: `x${title}` }] })!;
        expect(text).not.toMatch(/\\ud8/i);
        expect(JSON.parse(text)).toEqual({ title: '定时任务 \uFFFD', messages: [{ text: 'x定时任务 \uFFFD' }] });
    });

    it('leaves whole emoji, literal backslash-u text and plain values alone', () => {
        const value = { a: '😀', b: 'C:\\ud83d', n: 1, z: null };
        expect(wellFormedJsonStringify(value)).toBe(JSON.stringify(value));
        expect(wellFormedJsonStringify(undefined)).toBeUndefined();
    });
});
