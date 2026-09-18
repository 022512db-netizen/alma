import { describe, expect, it } from 'vitest';
import { NavigationType } from 'react-router-dom';
import {
    EMPTY_LEDGER,
    backEntry,
    forwardEntry,
    installSamePagePushGuard,
    recordNavigation,
    threadIdOfPath,
    type HistoryEntry,
    type HistoryLedger,
} from './navigationHistory';

const e = (key: string, path = `/chat/${key}`) => ({ key, path });
// Router-made navigations: the browser length follows the ledger.
const push = (l: HistoryLedger, entry: HistoryEntry) => recordNavigation(l, NavigationType.Push, entry, l.index + 2);
const replace = (l: HistoryLedger, entry: HistoryEntry) => recordNavigation(l, NavigationType.Replace, entry, l.length);
// Cursor moves keep the browser length; a hand-set hash pushes (length = new index + 1).
const move = (l: HistoryLedger, entry: HistoryEntry) => recordNavigation(l, NavigationType.Pop, entry, l.length);
const handSet = (l: HistoryLedger, entry: HistoryEntry) => recordNavigation(l, NavigationType.Pop, entry, l.index + 2);
const start = (entry: HistoryEntry) => recordNavigation(EMPTY_LEDGER, NavigationType.Pop, entry, 1);

describe('recordNavigation', () => {
    it('starts with the initial POP as the only entry', () => {
        const l = start(e('default', '/'));
        expect(l).toEqual({ entries: [e('default', '/')], index: 0, length: 1 });
        expect(backEntry(l)).toBeNull();
        expect(forwardEntry(l)).toBeNull();
    });

    it('pushes, then moves the cursor on POP without losing the forward tail', () => {
        let l = start(e('default', '/'));
        l = push(l, e('a'));
        l = push(l, e('b'));
        expect(l.index).toBe(2);
        l = move(l, e('a'));
        expect(l.index).toBe(1);
        expect(backEntry(l)).toEqual(e('default', '/'));
        expect(forwardEntry(l)).toEqual(e('b'));
        l = move(l, e('b'));
        expect(l.index).toBe(2);
    });

    it('truncates the forward tail on a new push', () => {
        let l = start(e('default', '/'));
        l = push(l, e('a'));
        l = push(l, e('b'));
        l = move(l, e('a'));
        l = push(l, e('c'));
        expect(l.entries.map(x => x.key)).toEqual(['default', 'a', 'c']);
        expect(forwardEntry(l)).toBeNull();
    });

    it('replaces in place', () => {
        let l = start(e('default', '/'));
        l = push(l, e('a'));
        l = replace(l, e('a2'));
        expect(l.entries.map(x => x.key)).toEqual(['default', 'a2']);
        expect(l.index).toBe(1);
    });

    it('treats an unknown POP key as a push (location.hash set by hand)', () => {
        let l = start(e('default', '/'));
        l = handSet(l, e('ext'));
        expect(l.entries.map(x => x.key)).toEqual(['default', 'ext']);
        expect(backEntry(l)).toEqual(e('default', '/'));
    });

    it('keeps hand-set hash hops distinct although they all carry the default key', () => {
        let l = start(e('default', '/'));
        l = handSet(l, e('default', '/chat/a'));
        l = handSet(l, e('default', '/chat/b'));
        expect(l.entries.map(x => x.path)).toEqual(['/', '/chat/a', '/chat/b']);
        expect(l.index).toBe(2);
        // browser back → the router reports the same default key with a's path
        l = move(l, e('default', '/chat/a'));
        expect(l.index).toBe(1);
        expect(forwardEntry(l)).toEqual(e('default', '/chat/b'));
        // browser forward
        l = move(l, e('default', '/chat/b'));
        expect(l.index).toBe(2);
    });

    it('tells a hand-set push from a cursor move by the browser length', () => {
        let l = start(e('default', '/'));
        l = handSet(l, e('default', '/chat/a'));
        // '/' is already on the ledger, but the browser grew: this is a new entry
        l = handSet(l, e('default', '/'));
        l = handSet(l, e('default', '/chat/a'));
        expect(l.entries.map(x => x.path)).toEqual(['/', '/chat/a', '/', '/chat/a']);
        // browser back lands on the nearest '/', not the first one
        l = move(l, e('default', '/'));
        expect(l.index).toBe(2);
        l = move(l, e('default', '/chat/a'));
        expect(l.index).toBe(1);
    });

    it('keeps a push of the current path in place (the guard made it a replace)', () => {
        let l = start(e('default', '/'));
        l = push(l, e('a'));
        l = recordNavigation(l, NavigationType.Push, e('a-again', '/chat/a'), l.length);
        expect(l.entries.map(x => x.key)).toEqual(['default', 'a-again']);
        expect(l.index).toBe(1);
        expect(backEntry(l)).toEqual(e('default', '/'));
    });

    it('ignores a repeated arrival of the current key', () => {
        let l = start(e('default', '/'));
        l = push(l, e('a'));
        expect(push(l, e('a'))).toBe(l);
    });
});

describe('threadIdOfPath', () => {
    it('reads thread routes only', () => {
        expect(threadIdOfPath('/chat/abc')).toBe('abc');
        expect(threadIdOfPath('/chat/a%20b?x=1')).toBe('a b');
        expect(threadIdOfPath('/')).toBeNull();
        expect(threadIdOfPath('/team')).toBeNull();
    });
});

describe('installSamePagePushGuard', () => {
    const fakeWindow = (href: string) => {
        const calls: string[] = [];
        const history = {
            state: { idx: 3 } as unknown,
            pushState(state: unknown, _u: string, url?: string | URL | null) {
                calls.push(`push ${String(url)} idx=${(state as { idx: number }).idx}`);
            },
            replaceState(state: unknown, _u: string, url?: string | URL | null) {
                calls.push(`replace ${String(url)} idx=${(state as { idx: number }).idx}`);
            },
        };
        return { win: { history, location: { href } } as unknown as Window, calls };
    };

    it('turns a push of the current page into a replace at the current index', () => {
        const { win, calls } = fakeWindow('file:///app/index.html#/chat/a');
        const uninstall = installSamePagePushGuard(win);
        win.history.pushState({ key: 'k1', idx: 4 }, '', '#/chat/a');
        win.history.pushState({ key: 'k2', idx: 4 }, '', '#/chat/b');
        uninstall();
        win.history.pushState({ key: 'k3', idx: 5 }, '', '#/chat/a');
        expect(calls).toEqual(['replace #/chat/a idx=3', 'push #/chat/b idx=4', 'push #/chat/a idx=5']);
    });
});
