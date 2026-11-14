import type { AddressInfo } from 'node:net';
import express from 'express';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';

const tasks: Array<Record<string, unknown>> = [];
let failList = false;
vi.mock('./tools/taskManager', () => ({
    listTasks: () => {
        if (failList) throw new Error('tasks unavailable');
        return tasks;
    },
    getTask: (id: string) => tasks.find(t => t.id === id),
}));

import { registerB35GoBridge } from './go-b35-bridge';

describe('POST /__alma_go/agents/tasks', () => {
    let base = '';
    let server: import('node:http').Server;
    beforeAll(async () => {
        const app = express();
        app.use(express.json());
        registerB35GoBridge(app, req => req.headers['x-alma-go-secret'] === 's3cret');
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());

    const post = (body: unknown, secret = 's3cret') =>
        fetch(`${base}/__alma_go/agents/tasks`, {
            method: 'POST',
            headers: { 'content-type': 'application/json', 'x-alma-go-secret': secret },
            body: JSON.stringify(body),
        });

    it('refuses a caller without the secret', async () => {
        expect((await post({ op: 'list' }, 'nope')).status).toBe(403);
    });

    it('lists the records without their messages, as JSON.stringify text', async () => {
        tasks.length = 0;
        tasks.push(
            { id: 'a', status: 'completed', messages: [{ role: 'user', content: 'hi' }], note: 'lone \ud800' },
            { id: 'b', status: 'running' }
        );
        const res = await post({ op: 'list' });
        expect(res.status).toBe(200);
        const body = (await res.json()) as { found: boolean; text: string };
        expect(body.found).toBe(true);
        expect(body.text).toBe('[{"id":"a","status":"completed","note":"lone \\ud800"},{"id":"b","status":"running"}]');
        expect(tasks[0].messages).toBeDefined(); // the record itself is untouched
    });

    it('gets one record with its messages, or found:false', async () => {
        const one = (await (await post({ op: 'get', id: 'a' })).json()) as { found: boolean; text: string };
        expect(one.found).toBe(true);
        expect(JSON.parse(one.text).messages).toEqual([{ role: 'user', content: 'hi' }]);
        expect(await (await post({ op: 'get', id: 'zz' })).json()).toEqual({ found: false });
    });

    it('answers 400 for anything else and 500 when taskManager throws', async () => {
        expect((await post({ op: 'get', id: 7 })).status).toBe(400);
        expect((await post({ op: 'nope' })).status).toBe(400);
        expect((await post(null)).status).toBe(400);
        failList = true;
        const res = await post({ op: 'list' });
        failList = false;
        expect(res.status).toBe(500);
        expect(await res.json()).toEqual({ error: 'tasks unavailable' });
    });
});
