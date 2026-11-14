import type { AddressInfo } from 'node:net';
import express from 'express';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';

import { registerB79GoBridge } from './go-b79-bridge';
import { getTodosForThread, setTodoChangeCallback, type TodoState } from './tools/todoState';

describe('todos in go mode (B79)', () => {
    let base = '';
    let server: import('node:http').Server;
    const events: TodoState[] = [];

    beforeAll(async () => {
        setTodoChangeCallback(s => events.push(s));
        const app = express();
        app.use(express.json());
        registerB79GoBridge(app, req => req.headers['x-alma-go-secret'] === 's3cret');
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => {
        setTodoChangeCallback(null);
        server.close();
    });

    const post = (body: unknown, secret = 's3cret') =>
        fetch(`${base}/__alma_go/todos`, {
            method: 'POST',
            headers: { 'content-type': 'application/json', 'x-alma-go-secret': secret },
            body: JSON.stringify(body),
        });

    const item = { content: 'a', status: 'pending', updatedAt: '2026-11-12T00:00:00.000Z' };

    it('refuses a caller without the secret and a bad op', async () => {
        expect((await post({ op: 'set', threadId: 't', todos: [] }, 'nope')).status).toBe(403);
        expect((await post({ op: 'nope' })).status).toBe(400);
        expect((await post({ op: 'get', threadId: 1 })).status).toBe(400);
        expect((await post({ op: 'set', threadId: 1, todos: [] })).status).toBe(400);
        expect((await post({ op: 'set', threadId: 't', todos: [null] })).status).toBe(400);
        expect((await post({ op: 'set', threadId: 't' })).status).toBe(400);
        expect(events).toEqual([]);
    });

    it('stores the list Go built and broadcasts it', async () => {
        expect(await (await post({ op: 'set', threadId: 'ct-b79', todos: [item] })).json()).toEqual({ todos: [] });
        expect(getTodosForThread('ct-b79')).toEqual([item]);
        expect(await (await post({ op: 'get', threadId: 'ct-b79' })).json()).toEqual({ todos: [item] });
        expect(await (await post({ op: 'get', threadId: 'other' })).json()).toEqual({ todos: [] });
        expect(events.at(-1)).toEqual({ todos: [item], threadId: 'ct-b79' });
    });

    it('keeps nothing without a thread, and still broadcasts', async () => {
        await post({ op: 'set', threadId: null, todos: [item] });
        expect(events.at(-1)).toEqual({ todos: [item], threadId: null });
        await post({ op: 'set', threadId: '', todos: [] });
        expect(events.at(-1)).toEqual({ todos: [], threadId: '' });
        expect(getTodosForThread('')).toEqual([]);
    });
});
