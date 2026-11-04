// A pane that moves to another session must not show that session's old
// messages below its latest ones.

import { describe, expect, it } from 'vitest';
import type { HerdrBackend } from './backend';
import { ChatStore } from './chatStore';

const user = (id: string) => ({ id, kind: 'user', text: id });
const page = (ids: string[], start: number, end: number, session?: string) => ({ session_id: session, page: { items: ids.map(user), start, end } });

interface FakeSocket {
    url: string;
    onmessage: ((e: { data: string }) => void) | null;
    onclose: (() => void) | null;
    onerror: (() => void) | null;
    close: () => void;
    push: (message: unknown) => void;
}

/** A backend answering GETs from a queue and recording each socket it opens. */
function fakeBackend(answers: ((path: string) => unknown)[]) {
    const sockets: FakeSocket[] = [];
    const gets: string[] = [];
    const backend = {
        get: async (path: string) => {
            gets.push(path);
            const answer = answers.shift();
            return { ok: true, status: 200, json: answer ? answer(path) : page([], 0, 0) };
        },
        socket: (url: string) => {
            const s: FakeSocket = {
                url,
                onmessage: null,
                onclose: null,
                onerror: null,
                close: () => queueMicrotask(() => s.onclose?.()),
                push: message => s.onmessage?.({ data: JSON.stringify(message) }),
            };
            sockets.push(s);
            return s;
        },
    } as unknown as HerdrBackend;
    return { backend, sockets, gets };
}

// A link that drops in the same session waits a second before it reconnects.
const until = async (check: () => boolean) => {
    for (let i = 0; i < 150 && !check(); i++) await new Promise(r => setTimeout(r, 10));
    expect(check()).toBe(true);
};

const ids = (store: ChatStore) => store.getState().items.map(i => i.id);

describe('ChatStore', () => {
    it('follows a new session from its own file, not the old one’s offset', async () => {
        const { backend, sockets } = fakeBackend([
            () => page(['a1', 'a2'], 0, 5000),
            // The session it moved to: a shorter file with a longer past.
            () => page(['b59', 'b60'], 58, 1200),
        ]);
        const store = new ChatStore(backend, 'p1');
        store.start();
        await until(() => sockets.length === 1);
        expect(new URL(sockets[0].url, 'http://x').searchParams.get('from')).toBe('5000');

        sockets[0].push({ type: 'session_changed', session_id: 'b' });
        sockets[0].close();
        await until(() => sockets.length === 2);
        expect(ids(store)).toEqual(['b59', 'b60']);
        expect(new URL(sockets[1].url, 'http://x').searchParams.get('from')).toBe('1200');
        store.stop();
    });

    it('keeps the furthest offset when a dropped link comes back in the same session', async () => {
        const { backend, sockets } = fakeBackend([() => page(['a1'], 0, 100), () => page(['a1', 'a2'], 0, 180)]);
        const store = new ChatStore(backend, 'p1');
        store.start();
        await until(() => sockets.length === 1);
        sockets[0].push({ type: 'items', items: [user('a2'), user('a3')], end: 260 });
        sockets[0].close();
        await until(() => sockets.length === 2);
        expect(ids(store)).toEqual(['a1', 'a2', 'a3']);
        expect(new URL(sockets[1].url, 'http://x').searchParams.get('from')).toBe('260');
        store.stop();
    });

    it('drops an older page asked for before the pane moved to another session', async () => {
        let releaseOlder: () => void = () => {};
        const older = new Promise<void>(r => (releaseOlder = r));
        const { backend, sockets } = fakeBackend([() => page(['a40', 'a41'], 39, 5000), () => page(['b1', 'b2'], 0, 300)]);
        const get = backend.get.bind(backend);
        backend.get = (async (path: string) => {
            if (path.includes('before=')) {
                await older;
                return { ok: true, status: 200, json: page(['a1', 'a2'], 0, 900) };
            }
            return get(path);
        }) as HerdrBackend['get'];
        const store = new ChatStore(backend, 'p1');
        store.start();
        await until(() => sockets.length === 1);

        const loading = store.loadOlder();
        sockets[0].push({ type: 'session_changed', session_id: 'b' });
        sockets[0].close();
        await until(() => sockets.length === 2);
        releaseOlder();
        await loading;
        expect(ids(store)).toEqual(['b1', 'b2']);
        expect(store.getState().hasOlder).toBe(false);
        store.stop();
    });
    // X: duoyuli_x. A new agent in the pane, with no transcript yet, showed
    // the last session's talk while the terminal showed the new agent.
    it('shows nothing of the old session while the new one has no transcript', async () => {
        const { backend, sockets } = fakeBackend([
            () => page(['a1', 'a2'], 0, 500, 'a'),
            () => ({ error: { code: 'transcript_not_found' } }),
            () => page(['b1'], 0, 40, 'b'),
        ]);
        const store = new ChatStore(backend, 'p1');
        store.start();
        await until(() => sockets.length === 1);
        sockets[0].push({ type: 'session_changed', session_id: 'b' });
        sockets[0].close();
        await until(() => store.getState().phase.kind === 'unavailable');
        expect(ids(store)).toEqual([]);
        store.nudge();
        await until(() => sockets.length === 2);
        expect(ids(store)).toEqual(['b1']);
        expect(new URL(sockets[1].url, 'http://x').searchParams.get('from')).toBe('40');
        store.stop();
    });

    it('starts over when the link comes back on another session than the one on screen', async () => {
        const { backend, sockets } = fakeBackend([() => page(['a1', 'a2'], 0, 500, 'a'), () => page(['b1', 'b2'], 0, 90, 'b')]);
        const store = new ChatStore(backend, 'p1');
        store.start();
        await until(() => sockets.length === 1);
        // Dropped, no session_changed.
        sockets[0].close();
        await until(() => sockets.length === 2);
        expect(ids(store)).toEqual(['b1', 'b2']);
        expect(new URL(sockets[1].url, 'http://x').searchParams.get('from')).toBe('90');
        store.stop();
    });

    it('keeps what is on screen when the link comes back on the same session', async () => {
        const { backend, sockets } = fakeBackend([() => page(['a1', 'a2'], 0, 500, 'a'), () => page(['a2', 'a3'], 1, 600, 'a')]);
        const store = new ChatStore(backend, 'p1');
        store.start();
        await until(() => sockets.length === 1);
        sockets[0].close();
        await until(() => sockets.length === 2);
        expect(ids(store)).toEqual(['a1', 'a2', 'a3']);
        store.stop();
    });
});
