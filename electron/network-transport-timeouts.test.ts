import type { Dispatcher } from 'undici';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('./headless/electron-shim', () => ({ app: { getPath: () => '/tmp', getVersion: () => '0.0.0-test' }, session: {} }));
vi.mock('./database-sqlite', () => ({ databaseService: { getSettings: () => null } }));

// networkFetch binds globalThis.fetch when the module loads.
const fetchSpy = vi.fn(async (_input: unknown, _init?: RequestInit & { dispatcher?: Dispatcher }) => new Response('ok'));
vi.stubGlobal('fetch', fetchSpy);

const { networkFetch, transportTimeoutsFor, TransportTimeoutDispatcher } = await import('./network');
const { ALMA_ACTIVITY_KEY_HEADER, ALMA_TIMEOUT_HEADER } = await import('./network-hints');

/** The options a dispatcher hands on to the one it wraps. */
function dispatchedOptions(dispatcher: Dispatcher | undefined): Dispatcher.DispatchOptions | null {
    if (!dispatcher) return null;
    let seen: Dispatcher.DispatchOptions | null = null;
    const inner = { dispatch: (options: Dispatcher.DispatchOptions) => ((seen = options), true) } as unknown as Dispatcher;
    // Re-wrap with the same timeouts around a recorder.
    const timeouts = (dispatcher as unknown as { timeouts: object }).timeouts;
    new TransportTimeoutDispatcher(inner, timeouts).dispatch({ origin: 'http://127.0.0.1', path: '/', method: 'POST' }, {} as Dispatcher.DispatchHandler);
    return seen;
}

describe('transportTimeoutsFor', () => {
    it("leaves undici's defaults alone for an ordinary request", () => {
        expect(transportTimeoutsFor(null, false)).toBeNull();
    });

    it("lifts undici's body timeout for a stream the turn watchdog judges", () => {
        expect(transportTimeoutsFor(null, true)).toEqual({ bodyTimeout: 0 });
    });

    it("lets a caller's own header timer be the limit, but keeps undici's when there is none", () => {
        expect(transportTimeoutsFor(600_000, false)).toEqual({ headersTimeout: 0 });
        expect(transportTimeoutsFor(0, false)).toBeNull();
        expect(transportTimeoutsFor(600_000, true)).toEqual({ headersTimeout: 0, bodyTimeout: 0 });
    });
});

describe('TransportTimeoutDispatcher', () => {
    it("sets the request's timeouts on its dispatch and never closes the shared dispatcher", async () => {
        const close = vi.fn();
        let seen: Dispatcher.DispatchOptions | null = null;
        const inner = { dispatch: (options: Dispatcher.DispatchOptions) => ((seen = options), true), close, destroy: close } as unknown as Dispatcher;
        const dispatcher = new TransportTimeoutDispatcher(inner, { bodyTimeout: 0 });
        dispatcher.dispatch(
            { origin: 'https://api.example.com', path: '/v1/chat/completions', method: 'POST', bodyTimeout: 300_000 },
            {} as Dispatcher.DispatchHandler
        );
        expect(seen).toMatchObject({ path: '/v1/chat/completions', bodyTimeout: 0 });
        await dispatcher.close();
        await dispatcher.destroy();
        expect(close).not.toHaveBeenCalled();
    });
});

describe('networkFetch', () => {
    afterEach(() => fetchSpy.mockClear());

    it('sends a watched generation with no undici body timeout, and strips the hint', async () => {
        await networkFetch('http://127.0.0.1:4011/v1/chat/completions', {
            method: 'POST',
            headers: { [ALMA_ACTIVITY_KEY_HEADER]: 'thread:abc', [ALMA_TIMEOUT_HEADER]: '600000' },
        });
        const init = fetchSpy.mock.calls[0][1]!;
        expect(new Headers(init.headers).has(ALMA_ACTIVITY_KEY_HEADER)).toBe(false);
        expect(init.dispatcher).toBeInstanceOf(TransportTimeoutDispatcher);
        expect(dispatchedOptions(init.dispatcher)).toMatchObject({ bodyTimeout: 0, headersTimeout: 0 });
    });

    it('leaves any other request on the dispatcher it had', async () => {
        await networkFetch('http://127.0.0.1:4011/v1/models');
        expect(fetchSpy.mock.calls[0][1]!.dispatcher).toBeUndefined();
    });
});
