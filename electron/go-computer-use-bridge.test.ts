import type { AddressInfo } from 'node:net';
import express from 'express';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';
import { registerComputerUseGoBridge } from './go-computer-use-bridge';
import { ComputerUseError } from './tools/computerUseConnection';

describe('/__alma_go/computer-use/*', () => {
    let base = '';
    let server: import('node:http').Server;
    let helper: string | null = '/h/AlmaComputerUse';
    let ensureFails: Error | null = null;
    const ensure = vi.fn(async () => {
        if (ensureFails) throw ensureFails;
        return '/data/computer-use-abc.sock';
    });
    const shutdown = vi.fn(async () => {});
    const noteActivity = vi.fn();
    beforeAll(async () => {
        const app = express();
        app.use(express.json());
        registerComputerUseGoBridge(app, req => req.headers['x-alma-go-secret'] === 's3cret', {
            helperPath: () => helper,
            ensure,
            shutdown,
            noteActivity,
        });
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());

    const post = (path: string, body: unknown, secret = 's3cret') =>
        fetch(`${base}/__alma_go/computer-use/${path}`, {
            method: 'POST',
            headers: { 'content-type': 'application/json', 'x-alma-go-secret': secret },
            body: JSON.stringify(body),
        });

    it('refuses a caller without the secret', async () => {
        for (const p of ['daemon', 'shutdown', 'activity']) expect((await post(p, { ensure: true }, 'nope')).status).toBe(403);
        expect(ensure).not.toHaveBeenCalled();
        expect(shutdown).not.toHaveBeenCalled();
        expect(noteActivity).not.toHaveBeenCalled();
    });

    it('says where the helper is without connecting unless asked', async () => {
        expect(await (await post('daemon', {})).json()).toEqual({ helper_path: '/h/AlmaComputerUse', socket_path: null, error: null, failure: null });
        expect(ensure).not.toHaveBeenCalled();
        helper = null;
        expect((await (await post('daemon', {})).json()).helper_path).toBeNull();
        helper = '/h/AlmaComputerUse';
    });

    it('connects on ensure and passes its errors on', async () => {
        expect((await (await post('daemon', { ensure: true })).json()).socket_path).toBe('/data/computer-use-abc.sock');
        ensureFails = new ComputerUseError({ code: 'helper_missing', message: 'not found' });
        expect((await (await post('daemon', { ensure: true })).json()).error).toEqual({ code: 'helper_missing', message: 'not found' });
        ensureFails = new ComputerUseError({ code: 'x', message: 'm', hint: 'h' });
        expect((await (await post('daemon', { ensure: true })).json()).error).toEqual({ code: 'x', message: 'm', hint: 'h' });
        ensureFails = new Error('boom');
        const out = await (await post('daemon', { ensure: true })).json();
        expect(out).toEqual({ helper_path: '/h/AlmaComputerUse', socket_path: null, error: null, failure: 'boom' });
        ensureFails = null;
    });

    it('shuts the daemon down', async () => {
        expect(await (await post('shutdown', {})).json()).toEqual({ ok: true });
        expect(shutdown).toHaveBeenCalledTimes(1);
    });

    it('notes PIP activity as the action middleware does', async () => {
        await post('activity', { threadId: 't1', bundle: 'com.x', pid: 7 });
        expect(noteActivity).toHaveBeenLastCalledWith({ threadId: 't1', bundle: 'com.x', pid: 7 });
        await post('activity', { threadId: '', bundle: 3, pid: '7' });
        expect(noteActivity).toHaveBeenLastCalledWith({ threadId: undefined, bundle: undefined, pid: undefined });
        noteActivity.mockImplementationOnce(() => {
            throw new Error('pip off');
        });
        expect(await (await post('activity', {})).json()).toEqual({ ok: true });
    });
});
