import { describe, expect, it } from 'vitest';
import { messageReferenceRoute, referencedMessageTarget, referenceInitialLocation } from './messageNavigation';
describe('HashRouter-safe source message navigation', () => {
    it('mounts at a source while preserving normal bottom navigation', () => {
        expect(referenceInitialLocation(['first', 'middle', 'last'], 'first')).toEqual({ index: 0, align: 'start' });
        expect(referenceInitialLocation(['first', 'middle', 'last'], 'middle')).toEqual({ index: 1, align: 'start' });
        expect(referenceInitialLocation(['first', 'last'])).toEqual({ index: 1, align: 'end' });
        expect(referenceInitialLocation(['first', 'last'], 'deleted')).toEqual({ index: 1, align: 'end' });
        expect(referenceInitialLocation([], 'missing')).toEqual({ index: 0, align: 'end' });
    });
    it('keeps thread and message IDs separate and survives URL encoding', () => {
        const route = messageReferenceRoute('thread-a', 'msg #/?汉字');
        const url = new URL(`file:///app/index.html#${route}`);
        const search = url.hash.slice(url.hash.indexOf('?'));
        expect(referencedMessageTarget(search, '')).toBe('msg #/?汉字');
        expect(route.split('?')[0]).toBe('/chat/thread-a');
    });
    it('retains legacy anchors and handles malformed input safely', () => {
        expect(referencedMessageTarget('', '#msg-original')).toBe('original');
        expect(referencedMessageTarget('', '#msg-%ZZ')).toBeNull();
        expect(referencedMessageTarget('', '#other')).toBeNull();
        expect(referencedMessageTarget('?message=current', '#msg-old')).toBe('current');
    });
});
