/* eslint-disable @typescript-eslint/no-explicit-any */
import * as fs from 'fs';
import * as http from 'http';
import type { AddressInfo } from 'net';
import * as os from 'os';
import * as path from 'path';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-weixin-context-test-'));
vi.mock('../headless/electron-shim', () => ({ app: { getPath: () => dataDir } }));

import { CONTEXT_TOKENS_FILE, WeixinBot, weixinSendError } from './weixin-bot';

// A fake ilink API: records each sendmessage, answers with `answer`.
let sends: Array<{ to: string; ctx: string; text: string }> = [];
let answer = '{"ret":0}';
let staleCtx = ''; // a context token sendmessage refuses as expired
let server: http.Server;
let baseUrl = '';

beforeAll(async () => {
    server = http.createServer((req, res) => {
        let body = '';
        req.on('data', c => (body += c));
        req.on('end', () => {
            if (req.url === '/ilink/bot/sendmessage') {
                const msg = JSON.parse(body).msg;
                sends.push({ to: msg.to_user_id, ctx: msg.context_token, text: msg.item_list?.[0]?.text_item?.text ?? '' });
                res.end(staleCtx && msg.context_token === staleCtx ? '{"ret":-2,"errmsg":"prepare failed"}' : answer);
                return;
            }
            res.end('{"ret":0}');
        });
    });
    await new Promise<void>(r => server.listen(0, '127.0.0.1', r));
    baseUrl = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
});
afterAll(() => {
    server.close();
    fs.rmSync(dataDir, { recursive: true, force: true });
});

const stateDir = path.join(dataDir, 'weixin-state');

beforeEach(() => {
    sends = [];
    answer = '{"ret":0}';
    staleCtx = '';
    fs.rmSync(stateDir, { recursive: true, force: true });
    fs.mkdirSync(stateDir, { recursive: true });
    fs.writeFileSync(path.join(stateDir, 'credentials.json'), JSON.stringify({ bot_token: 'tok', base_url: baseUrl, bot_id: 'b', user_id: 'u' }));
});
afterEach(() => vi.restoreAllMocks());

const inbound = (ctx: string) => [{ from_user_id: 'wx-user', context_token: ctx, message_type: 1, item_list: [{ type: 1, text_item: { text: 'hi' } }] }];

describe('WeixinBot context tokens', () => {
    it("a reply after a restart carries the user's last context token", async () => {
        const before = new WeixinBot(async () => ({ text: 'first reply' }));
        await (before as any).processMessages('wx-user', inbound('ctx-live'));
        expect(sends.at(-1)).toEqual({ to: 'wx-user', ctx: 'ctx-live', text: 'first reply' });

        // The app restarts: a routine's result goes out before the user writes again.
        const after = new WeixinBot(async () => ({}));
        await after.sendTextMessage('wx-user', 'routine result');
        expect(sends.at(-1)).toEqual({ to: 'wx-user', ctx: 'ctx-live', text: 'routine result' });
    });

    it('logout forgets them', async () => {
        const bot = new WeixinBot(async () => ({ text: 'r' }));
        await (bot as any).processMessages('wx-user', inbound('ctx-1'));
        await bot.doLogout();
        expect(fs.existsSync(path.join(stateDir, CONTEXT_TOKENS_FILE))).toBe(false);
    });
});

describe('WeixinBot sendmessage answers', () => {
    it('a refused send throws instead of passing silently', async () => {
        answer = '{"ret":-2,"errmsg":"invalid context token"}';
        const bot = new WeixinBot(async () => ({}));
        await expect(bot.sendTextMessage('wx-user', 'x')).rejects.toThrow(/ret=-2/);
        answer = '{}';
        await expect(bot.sendTextMessage('wx-user', 'x')).resolves.toBeUndefined();
    });

    it('an expired context token is dropped and the send goes again without it (Discord: 南京最清纯)', async () => {
        const bot = new WeixinBot(async () => ({ text: 'r' }));
        await (bot as any).processMessages('wx-user', inbound('ctx-old'));
        sends = [];
        staleCtx = 'ctx-old';
        await bot.sendTextMessage('wx-user', 'routine result');
        expect(sends).toEqual([
            { to: 'wx-user', ctx: 'ctx-old', text: 'routine result' },
            { to: 'wx-user', ctx: '', text: 'routine result' },
        ]);
        expect(fs.readFileSync(path.join(stateDir, CONTEXT_TOKENS_FILE), 'utf-8')).not.toContain('ctx-old');
        await bot.sendTextMessage('wx-user', 'next');
        expect(sends).toHaveLength(3);
    });

    it('a refusal without a token says to message the bot', async () => {
        answer = '{"ret":-2,"errmsg":"prepare failed"}';
        const bot = new WeixinBot(async () => ({}));
        await expect(bot.sendTextMessage('wx-user', 'x')).rejects.toThrow(/请先给机器人发一条消息/);
    });

    it('reads ret and errcode', () => {
        expect(weixinSendError({ ret: 0 })).toBeNull();
        expect(weixinSendError({})).toBeNull();
        expect(weixinSendError({ errcode: -14, errmsg: 'session timeout' })).toBe('sendmessage failed: ret=0 errcode=-14 session timeout');
    });
});
