import { describe, expect, it } from 'vitest';
import { focusedWindowShowsThread } from './notificationVisibility';

describe('reply notification visibility', () => {
    it('suppresses only a reply visible in the focused source conversation', () => {
        expect(focusedWindowShowsThread('http://localhost:5173/#/chat/a', 'a')).toBe(true);
        expect(focusedWindowShowsThread('file:///app/index.html#/chat/a?message=m', 'a')).toBe(true);
        expect(focusedWindowShowsThread('file:///app/index.html#/chat/a#msg-m', 'a')).toBe(true);
        expect(focusedWindowShowsThread('file:///app/index.html#/chat/a%20b', 'a b')).toBe(true);
    });
    it('does not suppress across threads, Settings, quick chat, no focus or malformed routes', () => {
        for (const url of [
            undefined,
            '',
            'invalid',
            'file:///app/index.html#/chat/b',
            'file:///app/index.html#/settings',
            'file:///app/index.html#/quick-chat',
            'file:///app/index.html#/chat/a/sub',
            'file:///app/index.html#/chat/%ZZ',
        ])
            expect(focusedWindowShowsThread(url, 'a')).toBe(false);
    });
});
