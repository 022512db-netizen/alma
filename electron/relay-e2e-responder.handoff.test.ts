// The tunnel's handoff paths (tool approvals, AskUserQuestion) reach whoever
// holds the cards: this process's dispatchers, or the Go server's when
// ALMA_GO_TOOL_APPROVAL_URL / ALMA_GO_QUESTIONS_URL hand them to Go. A remote
// window answered from Node's empty list never saw Go's "Allow Bash Command?"
// card (Discord: Aethryn).
import http from 'node:http';
import type { AddressInfo } from 'node:net';
import { WebSocketServer } from 'ws';
import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { E2ESession } from '../shared/lib/relayE2E/session';

const m = vi.hoisted(() => ({
    approvalBase: null as string | null,
    questionBase: null as string | null,
    approvalListeners: new Set<(event: unknown) => void>(),
    questionListeners: new Set<(event: unknown) => void>(),
    nodeApprovals: [] as { method: string; body?: string }[],
    nodeQuestions: [] as { method: string; body?: string }[],
}));

vi.mock('./handoffApprovalEndpoint', () => ({
    handleHandoffApprovalRequest: (path: string, method: string, body?: Buffer) => {
        if (path !== '/api/handoff/tool-approvals') return null;
        m.nodeApprovals.push({ method, body: body?.toString() });
        return Response.json(method === 'GET' ? [{ requestId: 'node-approval' }] : { ok: true });
    },
}));
vi.mock('./handoffQuestionEndpoint', () => ({
    handleHandoffQuestionRequest: (path: string, method: string, body?: Buffer) => {
        if (path !== '/api/handoff/user-questions') return null;
        m.nodeQuestions.push({ method, body: body?.toString() });
        return Response.json(method === 'GET' ? [{ requestId: 'node-question' }] : { ok: true });
    },
}));
vi.mock('./tool-approval', () => ({
    goToolApprovalBase: () => m.approvalBase,
    subscribeToolApprovals: (listener: (event: unknown) => void) => {
        m.approvalListeners.add(listener);
        return () => m.approvalListeners.delete(listener);
    },
}));
vi.mock('./user-question', () => ({
    goUserQuestionBase: () => m.questionBase,
    subscribeUserQuestions: (listener: (event: unknown) => void) => {
        m.questionListeners.add(listener);
        return () => m.questionListeners.delete(listener);
    },
}));

const { RelayE2EResponder } = await import('./relay-e2e-responder');

/** The Go server: its own pending lists, answers and subscription sockets. */
let goServer: http.Server;
let goBase = '';
const goSeen: { method: string; path: string; body: string }[] = [];
const goSockets = new Map<string, Set<import('ws').WebSocket>>();
/** Node's own loopback API: a handoff request must never land here. */
let nodeServer: http.Server;
let nodePort = 0;
const nodeSeen: string[] = [];

beforeAll(async () => {
    goServer = http.createServer((req, res) => {
        let body = '';
        req.on('data', chunk => (body += chunk));
        req.on('end', () => {
            goSeen.push({ method: req.method || '', path: req.url || '', body });
            res.writeHead(200, { 'content-type': 'application/json' });
            if (req.method === 'GET') {
                res.end(JSON.stringify([{ requestId: req.url === '/api/handoff/tool-approvals' ? 'go-approval' : 'go-question' }]));
            } else {
                res.end('{"ok":true}');
            }
        });
    });
    const wss = new WebSocketServer({ server: goServer });
    wss.on('connection', (ws, req) => {
        const path = req.url || '';
        if (!goSockets.has(path)) goSockets.set(path, new Set());
        goSockets.get(path)!.add(ws);
        ws.on('close', () => goSockets.get(path)?.delete(ws));
    });
    await new Promise<void>(resolve => goServer.listen(0, '127.0.0.1', resolve));
    goBase = `http://127.0.0.1:${(goServer.address() as AddressInfo).port}`;

    nodeServer = http.createServer((req, res) => {
        nodeSeen.push(req.url || '');
        res.writeHead(404, { 'content-type': 'application/json' });
        res.end('{"error":"Route not found"}');
    });
    await new Promise<void>(resolve => nodeServer.listen(0, '127.0.0.1', resolve));
    nodePort = (nodeServer.address() as AddressInfo).port;
});

afterAll(async () => {
    for (const set of goSockets.values()) for (const ws of set) ws.terminate();
    await new Promise<void>(resolve => goServer.close(() => resolve()));
    await new Promise<void>(resolve => nodeServer.close(() => resolve()));
});

beforeEach(() => {
    m.approvalBase = null;
    m.questionBase = null;
    m.nodeApprovals.length = 0;
    m.nodeQuestions.length = 0;
    goSeen.length = 0;
    nodeSeen.length = 0;
});

const code = 'C'.repeat(43);
const until = async (check: () => boolean, ms = 3000) => {
    const end = Date.now() + ms;
    while (!check()) {
        if (Date.now() > end) throw new Error('timed out');
        await new Promise(resolve => setTimeout(resolve, 10));
    }
};

async function connect() {
    const frames: Record<string, unknown>[] = [];
    let ready = false;
    let toPhone: (data: Uint8Array | string) => void = () => {};
    const responder = new RelayE2EResponder({ code, localPort: nodePort, send: data => toPhone(data) });
    const phone = new E2ESession({
        role: 'initiator',
        code,
        send: data => responder.onMessage(data),
        streamedBodies: true,
        responseWindow: false,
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
    const decoder = new TextDecoder();
    /** The whole body of a finished response. */
    const bodyOf = async (id: string) => {
        await until(() => frames.some(f => (f.t === 'hend' || f.t === 'herr') && f.id === id));
        const err = frames.find(f => f.t === 'herr' && f.id === id);
        if (err) throw new Error(String(err.message));
        return frames
            .filter(f => f.t === 'hchunk' && f.id === id)
            .map(f => decoder.decode(f.b as Uint8Array))
            .join('');
    };
    const statusOf = (id: string) => frames.find(f => f.t === 'hres' && f.id === id)?.status;
    const wsMessages = (id: string) => frames.filter(f => f.t === 'wmsg' && f.id === id).map(f => JSON.parse(String(f.s)));
    const opened = (id: string) => frames.some(f => f.t === 'wopened' && f.id === id);
    const answer = (id: string, path: string, payload: unknown) =>
        phone.sendFrame({
            t: 'hreq',
            id,
            method: 'POST',
            path,
            headers: { 'content-type': 'application/json' },
            b: new TextEncoder().encode(JSON.stringify(payload)),
        });
    return { phone, responder, bodyOf, statusOf, wsMessages, opened, answer };
}

const APPROVALS = '/api/handoff/tool-approvals';
const QUESTIONS = '/api/handoff/user-questions';
const APPROVALS_WS = '/ws/handoff/tool-approvals';
const QUESTIONS_WS = '/ws/handoff/user-questions';
const allow = { requestId: 'r1', response: { action: 'allow_once' } };

describe('RelayE2EResponder handoff owner', () => {
    it('answers from this process while Node owns the approvals and questions', async () => {
        const { phone, responder, bodyOf, wsMessages, opened, answer } = await connect();
        await phone.sendFrame({ t: 'hreq', id: 'a', method: 'GET', path: APPROVALS, headers: {} });
        expect(JSON.parse(await bodyOf('a'))).toEqual([{ requestId: 'node-approval' }]);
        await answer('b', APPROVALS, allow);
        expect(JSON.parse(await bodyOf('b'))).toEqual({ ok: true });
        expect(m.nodeApprovals.map(r => r.method)).toEqual(['GET', 'POST']);
        expect(JSON.parse(m.nodeApprovals[1].body!)).toEqual(allow);

        await phone.sendFrame({ t: 'hreq', id: 'q', method: 'GET', path: QUESTIONS, headers: {} });
        expect(JSON.parse(await bodyOf('q'))).toEqual([{ requestId: 'node-question' }]);

        await phone.sendFrame({ t: 'wopen', id: 'w1', path: APPROVALS_WS });
        await until(() => opened('w1'));
        for (const listener of m.approvalListeners) listener({ type: 'show', request: { requestId: 'node-approval' } });
        await until(() => wsMessages('w1').length === 1);
        expect(wsMessages('w1')[0]).toEqual({ type: 'show', request: { requestId: 'node-approval' } });

        expect(goSeen).toEqual([]);
        expect(nodeSeen).toEqual([]);
        responder.destroy();
        expect(m.approvalListeners.size).toBe(0);
    });

    it('lists and answers Go-owned approvals on the Go server, and subscribes there', async () => {
        m.approvalBase = goBase;
        const { phone, responder, bodyOf, statusOf, wsMessages, opened, answer } = await connect();
        await phone.sendFrame({ t: 'hreq', id: 'a', method: 'GET', path: APPROVALS, headers: {} });
        expect(JSON.parse(await bodyOf('a'))).toEqual([{ requestId: 'go-approval' }]);
        await answer('b', APPROVALS, allow);
        expect(JSON.parse(await bodyOf('b'))).toEqual({ ok: true });
        expect(statusOf('b')).toBe(200);
        expect(goSeen.map(r => [r.method, r.path])).toEqual([
            ['GET', APPROVALS],
            ['POST', APPROVALS],
        ]);
        expect(JSON.parse(goSeen[1].body)).toEqual(allow);
        expect(m.nodeApprovals).toEqual([]);

        await phone.sendFrame({ t: 'wopen', id: 'w1', path: APPROVALS_WS });
        await until(() => opened('w1'));
        await until(() => (goSockets.get(APPROVALS_WS)?.size ?? 0) === 1);
        expect(m.approvalListeners.size).toBe(0);
        for (const ws of goSockets.get(APPROVALS_WS)!) ws.send(JSON.stringify({ type: 'show', request: { requestId: 'go-approval' } }));
        await until(() => wsMessages('w1').length === 1);
        expect(wsMessages('w1')[0]).toEqual({ type: 'show', request: { requestId: 'go-approval' } });

        // Questions stay Node's: each path follows its own owner.
        await phone.sendFrame({ t: 'hreq', id: 'q', method: 'GET', path: QUESTIONS, headers: {} });
        expect(JSON.parse(await bodyOf('q'))).toEqual([{ requestId: 'node-question' }]);
        expect(nodeSeen).toEqual([]);
        responder.destroy();
        await until(() => (goSockets.get(APPROVALS_WS)?.size ?? 0) === 0);
    });

    it('lists and answers Go-owned questions on the Go server, and subscribes there', async () => {
        m.questionBase = goBase;
        const { phone, responder, bodyOf, wsMessages, opened, answer } = await connect();
        await phone.sendFrame({ t: 'hreq', id: 'q', method: 'GET', path: QUESTIONS, headers: {} });
        expect(JSON.parse(await bodyOf('q'))).toEqual([{ requestId: 'go-question' }]);
        const reply = { requestId: 'q1', response: { action: 'accept', answers: [{ selected: ['A'] }] } };
        await answer('r', QUESTIONS, reply);
        expect(JSON.parse(await bodyOf('r'))).toEqual({ ok: true });
        expect(JSON.parse(goSeen[1].body)).toEqual(reply);
        expect(m.nodeQuestions).toEqual([]);

        await phone.sendFrame({ t: 'wopen', id: 'w1', path: QUESTIONS_WS });
        await until(() => opened('w1'));
        await until(() => (goSockets.get(QUESTIONS_WS)?.size ?? 0) === 1);
        expect(m.questionListeners.size).toBe(0);
        for (const ws of goSockets.get(QUESTIONS_WS)!) ws.send(JSON.stringify({ type: 'show', request: { requestId: 'go-question' } }));
        await until(() => wsMessages('w1').length === 1);

        await phone.sendFrame({ t: 'hreq', id: 'a', method: 'GET', path: APPROVALS, headers: {} });
        expect(JSON.parse(await bodyOf('a'))).toEqual([{ requestId: 'node-approval' }]);
        expect(nodeSeen).toEqual([]);
        responder.destroy();
    });

    it('streams a Go-owned answer body through instead of gathering it in-process', async () => {
        m.approvalBase = goBase;
        const { phone, responder, bodyOf } = await connect();
        const bytes = new TextEncoder().encode(JSON.stringify(allow));
        await phone.sendFrame({ t: 'hreq', id: 's', method: 'POST', path: APPROVALS, headers: { 'content-type': 'application/json' }, stream: true });
        await phone.sendFrame({ t: 'hbody', id: 's', b: bytes });
        await phone.sendFrame({ t: 'hreqend', id: 's' });
        expect(JSON.parse(await bodyOf('s'))).toEqual({ ok: true });
        expect(JSON.parse(goSeen[0].body)).toEqual(allow);
        expect(m.nodeApprovals).toEqual([]);
        responder.destroy();
    });
});
