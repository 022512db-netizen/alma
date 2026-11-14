import type { AddressInfo } from 'node:net';
import express from 'express';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';

import { registerB76GoBridge } from './go-b76-bridge';

describe('memory sleep in go mode (B76)', () => {
    let base = '';
    let server: import('node:http').Server;
    const events: Array<[string, unknown]> = [];
    const gens: Array<{ model: string; prompt: string }> = [];
    let tool: { providerId: string; modelId: string } | null = null;
    let generate: (prompt: string, signal: AbortSignal) => Promise<{ text: string; usage?: { inputTokens?: number; outputTokens?: number } }> = async () => ({ text: '' });
    let aborted: AbortSignal | null = null;

    beforeAll(async () => {
        const app = express();
        app.use(express.json());
        registerB76GoBridge<string>(app, req => req.headers['x-alma-go-secret'] === 's3cret', {
            broadcast: (type, data) => events.push([type, data]),
            toolModel: async () => tool,
            model: async (p, m) => (p === 'gone' ? null : `${p}/${m}`),
            generate: (model, prompt, signal) => {
                gens.push({ model, prompt });
                aborted = signal;
                return generate(prompt, signal);
            },
        });
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());

    const post = (body: unknown, secret = 's3cret', signal?: AbortSignal) =>
        fetch(`${base}/__alma_go/memory-sleep-node`, {
            method: 'POST',
            headers: { 'content-type': 'application/json', 'x-alma-go-secret': secret },
            body: JSON.stringify(body),
            signal,
        });

    it('refuses a caller without the secret, an unknown op and a bad merge', async () => {
        expect((await post({ op: 'event', type: 'memory-sleep-started' }, 'nope')).status).toBe(403);
        expect((await post({ op: 'nope' })).status).toBe(400);
        expect((await post({ op: 'merge' })).status).toBe(400);
        expect((await post({ op: 'merge', prompt: 'x', providerId: 'p', modelId: 3 })).status).toBe(400);
        expect(events).toEqual([]);
    });

    it('broadcasts only memory-sleep-* events', async () => {
        expect((await post({ op: 'event', type: 'memory-sleep-progress', data: { layer: 1 } })).status).toBe(200);
        expect((await post({ op: 'event', type: 'thread_updated', data: {} })).status).toBe(400);
        expect((await post({ op: 'event', type: 7 })).status).toBe(400);
        expect(events).toEqual([['memory-sleep-progress', { layer: 1 }]]);
    });

    it('merges with the given model, or the memory tool model', async () => {
        generate = async () => ({ text: '{"delete":[]}', usage: { inputTokens: 5, outputTokens: 2 } });
        expect(await (await post({ op: 'merge', prompt: 'P1', providerId: 'plug', modelId: 'm' })).json()).toEqual({ text: '{"delete":[]}', inputTokens: 5, outputTokens: 2 });
        expect(gens.at(-1)).toEqual({ model: 'plug/m', prompt: 'P1' });
        tool = null;
        expect(await (await post({ op: 'merge', prompt: 'P2' })).json()).toEqual({ model: false });
        tool = { providerId: 'tp', modelId: 'tm' };
        generate = async () => ({ text: 'ok' });
        expect(await (await post({ op: 'merge', prompt: 'P3' })).json()).toEqual({ text: 'ok' });
        expect(gens.at(-1)).toEqual({ model: 'tp/tm', prompt: 'P3' });
        expect(await (await post({ op: 'merge', prompt: 'P4', providerId: 'gone', modelId: 'x' })).json()).toEqual({ model: false });
        expect(gens.length).toBe(2);
    });

    it('answers a failed generation as an error', async () => {
        generate = async () => {
            throw new Error('rate limited');
        };
        expect(await (await post({ op: 'merge', prompt: 'P', providerId: 'p', modelId: 'm' })).json()).toEqual({ error: 'rate limited' });
    });

    it('aborts the generation when Go hangs up', async () => {
        let started!: () => void;
        const begun = new Promise<void>(r => (started = r));
        generate = (_p, signal) =>
            new Promise((_, reject) => {
                started();
                signal.addEventListener('abort', () => reject(new Error('aborted')));
            });
        const ctl = new AbortController();
        const req = post({ op: 'merge', prompt: 'P', providerId: 'p', modelId: 'm' }, 's3cret', ctl.signal).catch(() => null);
        await begun;
        ctl.abort();
        await req;
        await expect.poll(() => aborted?.aborted).toBe(true);
    });
});
