import http from 'http';
import type { AddressInfo } from 'net';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const { networkFetch } = vi.hoisted(() => ({ networkFetch: vi.fn() }));
vi.mock('../network', () => ({ networkFetch }));

import { handleGoTelegramRT, resetGoTelegramForTest, startGoPoll, stopGoPoll, telegramBareFetch, telegramFetch, useGoTelegram } from './telegram-wire';

type Seen = { method: string; url: string; headers: http.IncomingHttpHeaders; body: Buffer };

let server: http.Server;
let seen: Seen[];
let answer: (req: Seen, res: http.ServerResponse) => void;

function listen(): Promise<string> {
    seen = [];
    server = http.createServer((req, res) => {
        const chunks: Buffer[] = [];
        req.on('data', c => chunks.push(c));
        req.on('end', () => {
            const s = { method: req.method!, url: req.url!, headers: req.headers, body: Buffer.concat(chunks) };
            seen.push(s);
            answer(s, res);
        });
    });
    return new Promise(resolve => server.listen(0, '127.0.0.1', () => resolve(`http://127.0.0.1:${(server.address() as AddressInfo).port}`)));
}

beforeEach(async () => {
    networkFetch.mockReset();
    resetGoTelegramForTest();
    useGoTelegram(await listen(), 'sekret');
});

afterEach(async () => {
    resetGoTelegramForTest();
    server.closeAllConnections();
    await new Promise(r => server.close(r));
});

describe('telegram wire', () => {
    it('hands a Bot API request to Go with the caller headers, body and mode', async () => {
        answer = (_req, res) => {
            res.writeHead(200, { 'x-alma-go-wire': 'ok', 'x-alma-go-status-text': 'OK', 'content-type': 'application/json', 'x-up': '1' });
            res.end('{"ok":true,"result":{"message_id":5}}');
        };
        const resp = await telegramFetch('https://api.telegram.org/bot1:x/sendMessage', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', 'X-Extra': 'é' },
            body: '{"chat_id":1,"text":"hi"}',
        });
        expect(resp.status).toBe(200);
        expect(resp.statusText).toBe('OK');
        expect(resp.headers.get('x-up')).toBe('1');
        expect(resp.headers.get('x-alma-go-wire')).toBeNull();
        expect(await resp.json()).toEqual({ ok: true, result: { message_id: 5 } });
        const s = seen[0];
        expect(s.method).toBe('POST');
        expect(s.url).toBe('/__alma_go/telegram-wire');
        expect(s.headers['x-alma-go-secret']).toBe('sekret');
        expect(s.headers['x-alma-go-mode']).toBe('net');
        expect(decodeURIComponent(String(s.headers['x-alma-go-target']))).toBe('https://api.telegram.org/bot1:x/sendMessage');
        expect(JSON.parse(decodeURIComponent(String(s.headers['x-alma-go-headers'])))).toEqual([
            ['content-type', 'application/json'],
            ['x-extra', 'é'],
        ]);
        expect(s.body.toString()).toBe('{"chat_id":1,"text":"hi"}');
        expect(networkFetch).not.toHaveBeenCalled();
    });

    it('sends a FormData body as undici encodes it, boundary in the wire Content-Type', async () => {
        answer = (_req, res) => {
            res.writeHead(200, { 'x-alma-go-wire': 'ok', 'x-alma-go-status-text': 'OK' });
            res.end('{}');
        };
        const form = new FormData();
        form.append('chat_id', '7');
        form.append('voice', new Blob([new Uint8Array([0, 255, 1])], { type: 'audio/ogg' }), 'voice.ogg');
        await telegramFetch('https://api.telegram.org/bot1:x/sendVoice', { method: 'POST', body: form });
        const s = seen[0];
        const ct = String(s.headers['content-type']);
        expect(ct).toMatch(/^multipart\/form-data; boundary=/);
        const boundary = ct.split('boundary=')[1];
        expect(s.body.includes(Buffer.from(`--${boundary}`))).toBe(true);
        expect(s.body.includes(Buffer.from([0, 255, 1]))).toBe(true);
        expect(JSON.parse(decodeURIComponent(String(s.headers['x-alma-go-headers'])))).toEqual([]);
    });

    it('uses mode bare for a bare fetch and a GET without a body', async () => {
        answer = (_req, res) => {
            res.writeHead(204, { 'x-alma-go-wire': 'ok', 'x-alma-go-status-text': 'No%20Content' });
            res.end();
        };
        const resp = await telegramBareFetch('https://api.telegram.org/file/bot1:x/photos/a.jpg');
        expect(resp.status).toBe(204);
        expect(resp.statusText).toBe('No Content');
        expect(seen[0].method).toBe('GET');
        expect(seen[0].headers['x-alma-go-mode']).toBe('bare');
        expect(seen[0].body.length).toBe(0);
    });

    it('rethrows Go rejections as undici would', async () => {
        answer = (_req, res) => {
            res.writeHead(200, { 'x-alma-go-wire': 'error', 'x-alma-go-error': 'fetch%20failed', 'x-alma-go-error-kind': 'type' });
            res.end();
        };
        await expect(telegramFetch('https://api.telegram.org/bot1:x/getMe')).rejects.toThrow(TypeError);
        answer = (_req, res) => {
            res.writeHead(200, { 'x-alma-go-wire': 'error', 'x-alma-go-error': encodeURIComponent('Request timeout: no response headers within 30s'), 'x-alma-go-error-kind': 'error' });
            res.end();
        };
        const err = await telegramFetch('https://api.telegram.org/bot1:x/getMe').catch(e => e);
        expect(err).not.toBeInstanceOf(TypeError);
        expect(err.message).toBe('Request timeout: no response headers within 30s');
    });

    it('sends from here when Go defers or is not listening', async () => {
        networkFetch.mockResolvedValue(new Response('{"ok":true}'));
        answer = (_req, res) => {
            res.writeHead(200, { 'x-alma-go-wire': 'defer' });
            res.end();
        };
        const init = { method: 'POST', body: '{}' };
        await telegramFetch('https://api.telegram.org/bot1:x/getMe', init);
        expect(networkFetch).toHaveBeenCalledWith('https://api.telegram.org/bot1:x/getMe', init);

        server.closeAllConnections();
        await new Promise(r => server.close(r));
        server.listen(0); // keep afterEach's close valid
        networkFetch.mockClear();
        await telegramFetch('https://api.telegram.org/bot1:x/getMe');
        expect(networkFetch).toHaveBeenCalledTimes(1);
    });

    it('aborts the wire request with the caller signal', async () => {
        answer = () => {
            /* hang */
        };
        const ac = new AbortController();
        const p = telegramFetch('https://api.telegram.org/bot1:x/getUpdates', { method: 'POST', signal: ac.signal });
        await vi.waitFor(() => expect(seen.length).toBe(1));
        ac.abort(new Error('stopped'));
        await expect(p).rejects.toThrow('stopped');
        expect(networkFetch).not.toHaveBeenCalled();
    });

    it('leaves other URLs and the gate-off path to networkFetch', async () => {
        networkFetch.mockResolvedValue(new Response(''));
        await telegramFetch('https://api.openai.com/v1/audio/transcriptions', { method: 'POST' });
        expect(networkFetch).toHaveBeenCalledWith('https://api.openai.com/v1/audio/transcriptions', { method: 'POST' });
        resetGoTelegramForTest();
        vi.stubEnv('ALMA_TEST_AUTH_BASE', 'http://127.0.0.1:9/');
        try {
            await telegramFetch('https://api.telegram.org/bot1:x/getMe');
            expect(networkFetch).toHaveBeenLastCalledWith('http://127.0.0.1:9/api.telegram.org/bot1:x/getMe', {});
        } finally {
            vi.unstubAllEnvs();
        }
        expect(seen).toEqual([]);
    });
});

describe('telegram poll bridge', () => {
    it('starts, delivers in order, and stops', async () => {
        answer = (_req, res) => {
            res.writeHead(200, { 'content-type': 'application/json' });
            res.end('{"ok":true}');
        };
        const got: unknown[][] = [];
        let running = true;
        const bot = {
            ingestGoUpdates: (u: unknown[]) => {
                if (!running) return null;
                got.push(u);
                return 42;
            },
            pollFromNode: vi.fn(),
        };
        const id = await startGoPoll(bot, '1:x', 3);
        expect(JSON.parse(seen[0].body.toString())).toEqual({ op: 'start', id, token: '1:x', offset: 3 });
        expect(seen[0].url).toBe('/__alma_go/telegram-node');
        expect(seen[0].headers['x-alma-go-secret']).toBe('sekret');

        expect(handleGoTelegramRT({ op: 'updates', id, updates: [{ update_id: 41 }] })).toEqual({ status: 200, json: { ok: true, offset: 42 } });
        expect(got).toEqual([[{ update_id: 41 }]]);
        running = false;
        expect(handleGoTelegramRT({ op: 'updates', id, updates: [] }).status).toBe(410);

        await stopGoPoll(id);
        expect(JSON.parse(seen[1].body.toString())).toEqual({ op: 'stop', id });
        expect(handleGoTelegramRT({ op: 'updates', id, updates: [] }).status).toBe(410);
    });

    it('hands the Go brain the updates it claims, once, after the offset and seen set', async () => {
        answer = (_req, res) => {
            res.writeHead(200, { 'content-type': 'application/json' });
            res.end('{"ok":true}');
        };
        const handled: number[] = [];
        const seenIds = new Set<number>();
        const bot = {
            ingestGoUpdates: (u: unknown[], claimed?: ReadonlySet<number>, fresh?: number[]) => {
                let offset = 0;
                for (const x of u as { update_id: number }[]) {
                    offset = x.update_id + 1;
                    if (seenIds.has(x.update_id)) continue;
                    seenIds.add(x.update_id);
                    if (claimed?.has(x.update_id)) fresh?.push(x.update_id);
                    else handled.push(x.update_id);
                }
                return offset;
            },
            pollFromNode: vi.fn(),
        };
        const id = await startGoPoll(bot, '1:x', 0, 'brain-1');
        expect(JSON.parse(seen[0].body.toString())).toEqual({ op: 'start', id, token: '1:x', offset: 0, brain: 'brain-1' });
        const updates = [{ update_id: 5 }, { update_id: 6 }, { update_id: 7 }];
        expect(handleGoTelegramRT({ op: 'updates', id, updates, claim: [5, 7] })).toEqual({ status: 200, json: { ok: true, offset: 8, go: [5, 7] } });
        // A redelivered batch: nothing is fresh.
        expect(handleGoTelegramRT({ op: 'updates', id, updates, claim: [5, 7] })).toEqual({ status: 200, json: { ok: true, offset: 8, go: [] } });
        expect(handled).toEqual([6]);
        await stopGoPoll(id);
    });

    it('defers the poll to this process', async () => {
        answer = (_req, res) => {
            res.writeHead(200);
            res.end('{"ok":true}');
        };
        const bot = { ingestGoUpdates: () => 1, pollFromNode: vi.fn() };
        const id = await startGoPoll(bot, '1:x', 0);
        expect(handleGoTelegramRT({ op: 'defer', id })).toEqual({ status: 200, json: { ok: true } });
        expect(bot.pollFromNode).toHaveBeenCalledTimes(1);
        expect(bot.pollFromNode).toHaveBeenCalledWith(undefined);
        expect(handleGoTelegramRT({ op: 'defer', id }).status).toBe(410);
    });

    it('hands Go the bot key and takes back its offset and seen set on a defer', async () => {
        answer = (_req, res) => {
            res.writeHead(200);
            res.end('{"ok":true}');
        };
        const bot = { ingestGoUpdates: () => 1, pollFromNode: vi.fn() };
        const id = await startGoPoll(bot, '1:x', 4, 'brain-2', 'tgbot-k');
        expect(JSON.parse(seen[0].body.toString())).toEqual({ op: 'start', id, token: '1:x', offset: 4, brain: 'brain-2', key: 'tgbot-k' });
        expect(handleGoTelegramRT({ op: 'defer', id, offset: 12, seen: ['10', 11, '11'] })).toEqual({ status: 200, json: { ok: true } });
        expect(bot.pollFromNode).toHaveBeenCalledWith({ offset: 12, seen: ['10', '11'] });
    });

    it('forgets a poll Go would not start', async () => {
        answer = (_req, res) => {
            res.writeHead(503);
            res.end('{}');
        };
        const bot = { ingestGoUpdates: () => 1, pollFromNode: vi.fn() };
        await expect(startGoPoll(bot, '1:x', 0)).rejects.toThrow('HTTP 503');
        expect(handleGoTelegramRT({ op: 'updates', id: 'tg-x', updates: [] }).status).toBe(410);
    });
});
