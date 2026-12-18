import { describe, expect, it } from 'vitest';
import { isCommandCodeURL, withSessionHeaders } from './custom-session-headers';

const CC = 'https://api.commandcode.ai/provider/v1/';

describe('custom provider session headers (Discord: cgyy)', () => {
    it('gives a Command Code provider the chat id as CommandCode-Session-Id', () => {
        expect(withSessionHeaders(undefined, CC, 'thread-1')).toEqual({ 'CommandCode-Session-Id': 'thread-1' });
        expect(withSessionHeaders({ A: 'b' }, CC, 'thread-2')).toEqual({ A: 'b', 'CommandCode-Session-Id': 'thread-2' });
    });

    it('keeps a session header the user set', () => {
        expect(withSessionHeaders({ 'commandcode-session-id': 'mine' }, CC, 't')).toEqual({ 'commandcode-session-id': 'mine' });
    });

    it('fills {{sessionId}} and {{threadId}} with the chat id', () => {
        const h = { 'X-Session': '{{sessionId}}', 'X-Thread': 'alma-{{ threadId }}', Other: 'x' };
        expect(withSessionHeaders(h, 'https://example.com/v1', 'abc')).toEqual({ 'X-Session': 'abc', 'X-Thread': 'alma-abc', Other: 'x' });
        expect(h['X-Session']).toBe('{{sessionId}}');
    });

    it('leaves other providers alone', () => {
        const h = { A: 'b' };
        expect(withSessionHeaders(h, 'https://api.example.com/v1', 't')).toBe(h);
        expect(withSessionHeaders(undefined, 'https://notcommandcode.ai/v1', 't')).toBeUndefined();
    });

    it('a request with no chat gets one id of its own', () => {
        const a = withSessionHeaders({ X: '{{sessionId}}' }, CC, undefined)!;
        expect(a.X).toMatch(/^[0-9a-f-]{36}$/);
        expect(a['CommandCode-Session-Id']).toBe(a.X);
        expect(withSessionHeaders(undefined, CC, undefined)!['CommandCode-Session-Id']).not.toBe(a.X);
    });

    it('matches commandcode.ai and its subdomains only', () => {
        expect(isCommandCodeURL(CC)).toBe(true);
        expect(isCommandCodeURL('https://commandcode.ai')).toBe(true);
        expect(isCommandCodeURL('https://evilcommandcode.ai')).toBe(false);
        expect(isCommandCodeURL('not a url')).toBe(false);
    });
});
