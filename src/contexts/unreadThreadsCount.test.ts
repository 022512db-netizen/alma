import { describe, expect, it } from 'vitest';
import { shownUnreadCount } from './unreadThreadsCount';

describe('shownUnreadCount', () => {
    const unread = new Set(['a', 'b', 'gone']);

    it('counts every mark before a thread list has loaded', () => {
        expect(shownUnreadCount(unread, [undefined, undefined])).toBe(3);
    });

    it('counts only marks of listed threads that are not generating', () => {
        const list = [{ id: 'a' }, { id: 'b', isGenerating: true }, { id: 'c' }];
        expect(shownUnreadCount(unread, [list, undefined])).toBe(1);
    });

    it('counts a thread in both lists once', () => {
        expect(shownUnreadCount(unread, [[{ id: 'a' }], [{ id: 'a' }, { id: 'b' }]])).toBe(2);
    });

    it('is zero with nothing unread', () => {
        expect(shownUnreadCount(new Set(), [[{ id: 'a' }]])).toBe(0);
    });
});
