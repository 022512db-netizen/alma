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
