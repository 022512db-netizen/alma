import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';
import { createServer, type Server } from 'node:http';
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';
import type { Application } from 'express';

vi.mock('../services/turnAttachments', () => ({
    appendAttachmentPaths: (task: string) => task,
}));

import { PersonalAgent, type PersonalHost } from './personalAgent';
import { registerPersonalRoutes } from './routes';
import { parseNewChatReasoningEffort, resolveNewThreadReasoningEffort, resolvePersonalThreadReasoningEffort } from './reasoningEffort';

const run = promisify(execFile);
const almaBin = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../bin/alma');

async function listenLocal(srv: Server): Promise<string> {
    const { promise, resolve } = Promise.withResolvers<void>();
    srv.listen(0, '127.0.0.1', resolve);
    await promise;
    const addr = srv.address();
    return `http://127.0.0.1:${typeof addr === 'object' && addr ? addr.port : 0}`;
}

async function closeServer(srv: Server): Promise<void> {
    const { promise, resolve } = Promise.withResolvers<void>();
    srv.close(() => resolve());
    await promise;
}

describe('reasoningEffort inheritance (POST /api/threads, Personal Agent, CLI)', () => {
    it('parses chat.newChatReasoningEffort from serialized settings', () => {
        expect(parseNewChatReasoningEffort(JSON.stringify({ chat: { newChatReasoningEffort: ' low ' } }))).toBe('low');
        expect(parseNewChatReasoningEffort(JSON.stringify({ chat: { newChatReasoningEffort: 'xhigh' } }))).toBe('xhigh');
        expect(parseNewChatReasoningEffort(JSON.stringify({ chat: { newChatReasoningEffort: 'bogus' } }))).toBeUndefined();
        expect(parseNewChatReasoningEffort(JSON.stringify({ chat: {} }))).toBeUndefined();
        expect(parseNewChatReasoningEffort('not json')).toBeUndefined();
        expect(parseNewChatReasoningEffort(null)).toBeUndefined();
    });

    it('resolves POST /api/threads effort: request -> project -> chat.newChatReasoningEffort -> undefined (medium)', () => {
        // Omitted request effort inherits global chat.newChatReasoningEffort.
        expect(resolveNewThreadReasoningEffort({ globalNewChatEffort: 'low' })).toBe('low');
        // Omitted request effort inherits project defaultReasoningEffort over global setting.
        expect(resolveNewThreadReasoningEffort({ projectEffort: 'xhigh', globalNewChatEffort: 'low' })).toBe('xhigh');
        // Explicit request effort overrides project defaultReasoningEffort and global setting (Discord: youngw).
        expect(resolveNewThreadReasoningEffort({ projectEffort: 'xhigh', requestEffort: 'high', globalNewChatEffort: 'low' })).toBe('high');
        // Invalid request effort falls back to project default, then global setting.
        expect(resolveNewThreadReasoningEffort({ projectEffort: 'xhigh', requestEffort: 'bogus', globalNewChatEffort: 'low' })).toBe('xhigh');
        expect(resolveNewThreadReasoningEffort({ requestEffort: 'bogus', globalNewChatEffort: 'low' })).toBe('low');
        // Nothing valid returns undefined (DB column default 'medium').
        expect(resolveNewThreadReasoningEffort({ requestEffort: 'bogus', globalNewChatEffort: 'invalid' })).toBeUndefined();
    });

    it('resolves Personal Agent thread effort: explicit -> project -> chat.newChatReasoningEffort -> parent -> undefined (medium)', () => {
        // Explicit dispatch effort wins over project, global, and parent.
        expect(
            resolvePersonalThreadReasoningEffort({
                explicitEffort: 'max',
                projectEffort: 'xhigh',
                globalNewChatEffort: 'low',
                parentThreadEffort: 'high',
            })
        ).toBe('max');
        // Project default wins over global and parent.
        expect(
            resolvePersonalThreadReasoningEffort({
                projectEffort: 'xhigh',
                globalNewChatEffort: 'low',
                parentThreadEffort: 'high',
            })
        ).toBe('xhigh');
        // Global chat.newChatReasoningEffort wins over parent.
        expect(
            resolvePersonalThreadReasoningEffort({
                globalNewChatEffort: 'low',
                parentThreadEffort: 'high',
            })
        ).toBe('low');
        // Parent/main thread effort wins when global setting is unset.
        expect(resolvePersonalThreadReasoningEffort({ parentThreadEffort: 'high' })).toBe('high');
        // Falls back to undefined (DB default 'medium').
        expect(resolvePersonalThreadReasoningEffort({})).toBeUndefined();
    });

    it('forwards dispatch reasoningEffort through PersonalAgent and POST /api/personal/dispatch', async () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-personal-effort-'));
        const createdMeta: Array<Record<string, unknown>> = [];
        const host: PersonalHost = {
            threadExists: id => id === 'main',
            threadMetadata: () => ({}),
            threadModel: () => 'p:m',
            defaultModel: () => 'p:m',
            isGenerating: () => false,
            postNotice: () => 'n1',
            updateNoticeMeta: () => {},
            createThread: (_title, _model, meta) => {
                createdMeta.push(meta);
                return `bg${createdMeta.length}`;
            },
            startTurn: async () => {},
            messageText: () => '',
            pushPhone: () => {},
            costOf: () => 0,
            smallText: async () => null,
            recentThreads: () => [],
            broadcast: () => {},
        };
        const agent = new PersonalAgent(dir);
        agent.attach(host);
        type Handler = (
            req: { body?: Record<string, unknown> },
            res: { status: (code: number) => { json: (v: unknown) => void }; json: (v: unknown) => void }
        ) => Promise<void> | void;
        const postHandlers = new Map<string, Handler>();
        const fakeApp = {
            get: () => {},
            put: () => {},
            post: (route: string, fn: Handler) => postHandlers.set(route, fn),
        } as unknown as Application;
        registerPersonalRoutes(fakeApp, () => agent);
        const dispatchHandler = postHandlers.get('/api/personal/dispatch');
        expect(dispatchHandler).toBeTypeOf('function');

        const invoke = async (body: Record<string, unknown>) => {
            let statusCode = 200;
            let payload: unknown;
            const res = {
                status(code: number) {
                    statusCode = code;
                    return res;
                },
                json(v: unknown) {
                    payload = v;
                },
            };
            await dispatchHandler!({ body }, res);
            return { statusCode, payload };
        };

        try {
            const r1 = await invoke({ title: 'T1', task: 'Do research', reasoningEffort: 'high' });
            expect(r1.statusCode).toBe(200);
            expect(createdMeta[0]?.reasoningEffort).toBe('high');

            const r2 = await invoke({ title: 'T2', task: 'Do more', effort: 'low' });
            expect(r2.statusCode).toBe(200);
            expect(createdMeta[1]?.reasoningEffort).toBe('low');

            const r3 = await invoke({ title: 'T3', task: 'Default effort' });
            expect(r3.statusCode).toBe(200);
            expect('reasoningEffort' in (createdMeta[2] ?? {})).toBe(false);
        } finally {
            fs.rmSync(dir, { recursive: true, force: true });
        }
    });

    describe('bin/alma CLI', () => {
        let server: Server;
        let base = '';
        const calls: Array<{ method: string; url: string; body: Record<string, unknown> | undefined }> = [];

        beforeAll(async () => {
            server = createServer(async (req, res) => {
                const chunks: Buffer[] = [];
                for await (const c of req) chunks.push(c as Buffer);
                const raw = Buffer.concat(chunks).toString('utf8');
                const body = raw ? (JSON.parse(raw) as Record<string, unknown>) : undefined;
                const url = req.url || '/';
                calls.push({ method: req.method || 'GET', url, body });
                res.writeHead(req.method === 'POST' && url === '/api/threads' ? 201 : 200, { 'Content-Type': 'application/json' });
                if (req.method === 'POST' && url === '/api/threads') {
                    res.end(JSON.stringify({ id: 'th_1', title: body?.title ?? 'New Thread', reasoningEffort: body?.reasoningEffort ?? 'low' }));
                    return;
                }
                if (req.method === 'POST' && url === '/api/personal/dispatch') {
                    res.end(JSON.stringify({ id: 'run_1', title: body?.title ?? 'Work', threadId: 'th_2' }));
                    return;
                }
                res.end(JSON.stringify({}));
            });
            base = await listenLocal(server);
        });

        afterAll(async () => {
            await closeServer(server);
        });

        it('omits reasoningEffort by default on `alma thread create` and passes --effort / --reasoning-effort', async () => {
            const env = { ...process.env, ALMA_API_URL: base, ALMA_THREAD_ID: '' };
            calls.length = 0;

            await run(process.execPath, [almaBin, 'thread', 'create', 'test'], { env });
            expect(calls.at(-1)).toMatchObject({ method: 'POST', url: '/api/threads', body: { title: 'test' } });
            expect('reasoningEffort' in (calls.at(-1)?.body ?? {})).toBe(false);

            await run(process.execPath, [almaBin, 'thread', 'create', 'test high', '--effort', 'high'], { env });
            expect(calls.at(-1)).toMatchObject({ method: 'POST', url: '/api/threads', body: { title: 'test high', reasoningEffort: 'high' } });

            await run(process.execPath, [almaBin, 'thread', 'create', 'test low', '--reasoning-effort', 'low'], { env });
            expect(calls.at(-1)).toMatchObject({ method: 'POST', url: '/api/threads', body: { title: 'test low', reasoningEffort: 'low' } });
        });

        it('forwards --effort on `alma personal dispatch`', async () => {
            const env = { ...process.env, ALMA_API_URL: base, ALMA_THREAD_ID: '' };
            calls.length = 0;

            await run(process.execPath, [almaBin, 'personal', 'dispatch', '--title', 'Job', '--effort', 'xhigh', 'Do work'], { env });
            expect(calls.at(-1)).toMatchObject({
                method: 'POST',
                url: '/api/personal/dispatch',
                body: { title: 'Job', task: 'Do work', reasoningEffort: 'xhigh' },
            });
        });
    });
});
