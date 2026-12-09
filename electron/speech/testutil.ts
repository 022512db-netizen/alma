// Test helpers for electron/speech: a recording fetch and WAV fixtures.

import { pcm16ToWav } from './wav';
import type { FetchFn } from './types';

export interface Call {
    url: string;
    method: string;
    headers: Record<string, string>;
    body: RequestInit['body'];
}

export type Reply = Response | ((call: Call) => Response);

/** A fetch that records each call and answers from replies in order. */
export function mockFetch(replies: Reply[]): FetchFn & { calls: Call[] } {
    const calls: Call[] = [];
    const fn = (async (url: string, init: RequestInit) => {
        const headers: Record<string, string> = {};
        new Headers(init.headers).forEach((v, k) => {
            headers[k] = v;
        });
        const call = { url, method: init.method ?? 'GET', headers, body: init.body };
        calls.push(call);
        const r = replies.shift();
        if (!r) throw new Error(`unexpected fetch ${call.method} ${url}`);
        return typeof r === 'function' ? r(call) : r;
    }) as FetchFn & { calls: Call[] };
    fn.calls = calls;
    return fn;
}

export const jsonReply = (v: unknown, status = 200, headers: Record<string, string> = {}) =>
    new Response(JSON.stringify(v), { status, headers: { 'Content-Type': 'application/json', ...headers } });

/** A short 24 kHz mono WAV of n samples. */
export function wavFixture(n = 8, rate = 24000): Buffer {
    const pcm = Buffer.alloc(n * 2);
    for (let i = 0; i < n; i++) pcm.writeInt16LE(i * 100, i * 2);
    return pcm16ToWav(pcm, rate);
}

export const bodyJson = (call: Call) => JSON.parse(String(call.body));

/** A stand-in WebSocket: records what is sent; reply/audio answer as the server would, a tick later. */
export class FakeSocket {
    sent: Array<string | Buffer> = [];
    closed = false;
    private handlers: Record<string, Array<(...a: never[]) => void>> = {};
    constructor(private script: (data: string | Buffer, sock: FakeSocket) => void) {}
    on(event: string, fn: (...a: never[]) => void) {
        (this.handlers[event] ??= []).push(fn);
        return this;
    }
    emit(event: string, ...a: unknown[]) {
        for (const fn of this.handlers[event] ?? []) (fn as (...x: unknown[]) => void)(...a);
    }
    send(data: string | Buffer) {
        this.sent.push(data);
        this.script(data, this);
    }
    close() {
        this.closed = true;
    }
    reply(v: unknown) {
        setImmediate(() => this.emit('message', Buffer.from(JSON.stringify(v)), false));
    }
    audio(b: Buffer) {
        setImmediate(() => this.emit('message', b, true));
    }
    /** The JSON messages sent. */
    // eslint-disable-next-line @typescript-eslint/no-explicit-any -- the JSON a test reads into
    get events(): any[] {
        return this.sent.filter((d): d is string => typeof d === 'string').map(d => JSON.parse(d));
    }
    get binary(): Buffer[] {
        return this.sent.filter((d): d is Buffer => Buffer.isBuffer(d));
    }
}

/** An opener of FakeSockets running script; onOpen runs once each is open (a realtime server's session.created). */
export function fakeSocketOpener(script: (data: string | Buffer, sock: FakeSocket) => void, onOpen?: (sock: FakeSocket) => void) {
    const opened: Array<{ url: string; headers: Record<string, string>; sock: FakeSocket }> = [];
    const open = async (url: string, headers: Record<string, string>) => {
        const sock = new FakeSocket(script);
        opened.push({ url, headers, sock });
        setImmediate(() => {
            sock.emit('open');
            onOpen?.(sock);
        });
        return sock;
    };
    return Object.assign(open, { opened });
}
