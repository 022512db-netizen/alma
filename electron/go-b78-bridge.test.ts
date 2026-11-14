import type { AddressInfo } from 'node:net';
import express from 'express';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';

const m = vi.hoisted(() => ({
    getPendingToolApprovals: vi.fn(() => [{ requestId: 'a1', toolName: 'Bash' }]),
    respondToToolApproval: vi.fn((id: string) => id === 'a1'),
    getPendingUserQuestions: vi.fn(() => [{ requestId: 'q1', questions: [] }]),
    respondToPendingUserQuestion: vi.fn((id: string) => id === 'q1'),
}));
vi.mock('./tool-approval', () => ({ getPendingToolApprovals: m.getPendingToolApprovals, respondToToolApproval: m.respondToToolApproval }));
vi.mock('./user-question', () => ({ getPendingUserQuestions: m.getPendingUserQuestions, respondToPendingUserQuestion: m.respondToPendingUserQuestion }));

import { registerB78GoBridge } from './go-b78-bridge';

describe('handoff in go mode (B78)', () => {
    let base = '';
    let server: import('node:http').Server;

    beforeAll(async () => {
        const app = express();
        app.use(express.json());
        registerB78GoBridge(app, req => req.headers['x-alma-go-secret'] === 's3cret');
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());

    const post = (body: unknown, secret = 's3cret') =>
        fetch(`${base}/__alma_go/handoff`, {
            method: 'POST',
            headers: { 'content-type': 'application/json', 'x-alma-go-secret': secret },
            body: JSON.stringify(body),
        });

    it('refuses a caller without the secret and a bad op', async () => {
        expect((await post({ op: 'questions' }, 'nope')).status).toBe(403);
        expect((await post({ op: 'nope', requestId: 'x', response: {} })).status).toBe(400);
        expect((await post({ op: 'answer-question', requestId: 1, response: {} })).status).toBe(400);
        expect((await post({ op: 'answer-approval', requestId: 'x', response: [] })).status).toBe(400);
        expect(m.respondToToolApproval).not.toHaveBeenCalled();
        expect(m.respondToPendingUserQuestion).not.toHaveBeenCalled();
    });

    it('lists what is pending as Response.json would', async () => {
        expect(await (await post({ op: 'questions' })).json()).toEqual({ status: 200, body: '[{"requestId":"q1","questions":[]}]' });
        expect(await (await post({ op: 'approvals' })).json()).toEqual({ status: 200, body: '[{"requestId":"a1","toolName":"Bash"}]' });
    });

    it('answers, 409 for a request nobody waits on', async () => {
        const q = { action: 'accept', answers: [{ selected: ['a'] }] };
        expect(await (await post({ op: 'answer-question', requestId: 'q1', response: q })).json()).toEqual({ status: 200, body: '{"ok":true}' });
        expect(m.respondToPendingUserQuestion).toHaveBeenLastCalledWith('q1', q);
        expect(await (await post({ op: 'answer-question', requestId: 'q2', response: { action: 'cancel' } })).json()).toEqual({ status: 409, body: '{"ok":false}' });
        const a = { action: 'deny_with_reason', reason: 'no' };
        expect(await (await post({ op: 'answer-approval', requestId: 'a1', response: a })).json()).toEqual({ status: 200, body: '{"ok":true}' });
        expect(m.respondToToolApproval).toHaveBeenLastCalledWith('a1', a);
        expect(await (await post({ op: 'answer-approval', requestId: 'zz', response: { action: 'deny' } })).json()).toEqual({ status: 409, body: '{"ok":false}' });
    });
});
