import { describe, expect, it } from 'vitest';
import { messageReferenceRoute, referencedMessageTarget } from './messageNavigation';
describe('HashRouter-safe source message navigation', () => {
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
