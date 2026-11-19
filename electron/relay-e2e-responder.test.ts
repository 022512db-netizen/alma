import http from 'node:http';
import type { AddressInfo } from 'node:net';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';
import { E2ESession } from '../src/lib/relayE2E/session';

vi.mock('./handoffApprovalEndpoint', () => ({ handleHandoffApprovalRequest: () => undefined }));
vi.mock('./handoffQuestionEndpoint', () => ({ handleHandoffQuestionRequest: () => undefined }));
vi.mock('./tool-approval', () => ({ subscribeToolApprovals: () => () => {}, goToolApprovalBase: () => null }));
vi.mock('./user-question', () => ({ subscribeUserQuestions: () => () => {}, goUserQuestionBase: () => null }));

const { RelayE2EResponder, RESPONSE_WINDOW_BYTES } = await import('./relay-e2e-responder');

const BODY_BYTES = 1024 * 1024;
let server: http.Server;
let port = 0;

beforeAll(async () => {
    server = http.createServer((req, res) => {
        if (req.url === '/big') {
            res.writeHead(200, { 'content-type': 'application/octet-stream' });
            res.end(Buffer.alloc(BODY_BYTES, 7));
        } else {
            res.writeHead(200, { 'content-type': 'application/json' });
            res.end('{"ok":true}');
        }
    });
    await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));
    port = (server.address() as AddressInfo).port;
});

afterAll(() => new Promise<void>(resolve => server.close(() => resolve())));

const code = 'C'.repeat(43);
const until = async (check: () => boolean, ms = 3000) => {
    const end = Date.now() + ms;
    while (!check()) {
        if (Date.now() > end) throw new Error('timed out');
        await new Promise(resolve => setTimeout(resolve, 10));
    }
};
/** A chunk goes out while less than the window is unacknowledged, so one may overshoot it. */
const CHUNK = 32 * 1024;
const settle = () => new Promise(resolve => setTimeout(resolve, 150));

/** A phone (initiator session) wired straight to a responder. */
async function connect(phoneOffersWindow: boolean) {
    const frames: Record<string, unknown>[] = [];
    let ready = false;
    let toPhone: (data: Uint8Array | string) => void = () => {};
    const responder = new RelayE2EResponder({ code, localPort: port, send: data => toPhone(data) });
    const phone = new E2ESession({
        role: 'initiator',
        code,
        send: data => responder.onMessage(data),
        streamedBodies: true,
        responseWindow: phoneOffersWindow,
        onReady: () => {
            ready = true;
        },
        onFrame: frame => frames.push(frame),
        onError: message => {
            throw new Error(message);
        },
    });
    toPhone = data => void phone.onMessage(data);
    await phone.start();
    await until(() => ready);
    const received = (id: string) => frames.filter(f => f.t === 'hchunk' && f.id === id).reduce((n, f) => n + (f.b as Uint8Array).byteLength, 0);
    const ended = (id: string) => frames.some(f => f.t === 'hend' && f.id === id);
    const head = (id: string) => frames.some(f => f.t === 'hres' && f.id === id);
    return { phone, responder, frames, received, ended, head };
}

describe('RelayE2EResponder response window', () => {
    it('keeps at most the window of body unacknowledged, so a later answer is not stuck behind a whole body', async () => {
        const { phone, responder, received, ended, head } = await connect(true);
        expect(phone.usesResponseWindow()).toBe(true);
        await phone.sendFrame({ t: 'hreq', id: 'h1', method: 'GET', path: '/big', headers: {} });
        await until(() => received('h1') >= RESPONSE_WINDOW_BYTES);
        await settle();
        expect(received('h1')).toBeLessThan(RESPONSE_WINDOW_BYTES + CHUNK);
        expect(ended('h1')).toBe(false);

        // Another request's head and body still get through while h1 waits.
        await phone.sendFrame({ t: 'hreq', id: 'h2', method: 'GET', path: '/small', headers: {} });
        await until(() => head('h2'));

        // Acknowledging what arrived lets the rest come, window by window.
        let acked = 0;
        while (!ended('h1')) {
            const have = received('h1');
            if (have > acked) {
                await phone.sendFrame({ t: 'hrack', n: have - acked });
                acked = have;
            }
            await new Promise(resolve => setTimeout(resolve, 10));
        }
        expect(received('h1')).toBe(BODY_BYTES);
        responder.destroy();
    });

    it('stops a cancelled body that is waiting for room', async () => {
        const { phone, responder, received, ended, frames } = await connect(true);
        await phone.sendFrame({ t: 'hreq', id: 'h1', method: 'GET', path: '/big', headers: {} });
        await until(() => received('h1') >= RESPONSE_WINDOW_BYTES);
        await settle();
        const before = received('h1');
        await phone.sendFrame({ t: 'hcancel', id: 'h1' });
        await settle();
        await phone.sendFrame({ t: 'hrack', n: before });
        await settle();
        expect(received('h1')).toBe(before);
        expect(ended('h1')).toBe(false);
        // The window it held is free again for the next request.
        await phone.sendFrame({ t: 'hreq', id: 'h2', method: 'GET', path: '/small', headers: {} });
        await until(() => ended('h2'));
        expect(frames.some(f => f.t === 'herr')).toBe(false);
        responder.destroy();
    });

    it('sends the whole body at once to a phone that does not acknowledge', async () => {
        const { phone, responder, received, ended } = await connect(false);
        expect(phone.usesResponseWindow()).toBe(false);
        await phone.sendFrame({ t: 'hreq', id: 'h1', method: 'GET', path: '/big', headers: {} });
        await until(() => ended('h1'));
        expect(received('h1')).toBe(BODY_BYTES);
        responder.destroy();
    });
});
