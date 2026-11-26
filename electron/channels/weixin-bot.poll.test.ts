import * as os from 'os';
import * as path from 'path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// Keep cursor/credential state out of the user's app data.
vi.mock('../headless/electron-shim', () => ({ app: { getPath: () => path.join(os.tmpdir(), 'alma-weixin-poll-test') } }));

import { WeixinBot } from './weixin-bot';

const creds = (token: string) => ({ bot_token: token, base_url: 'https://weixin.fixture', bot_id: 'b', user_id: 'u' });
const tokensSent = (fetchMock: ReturnType<typeof vi.fn>) =>
    fetchMock.mock.calls.map(([, init]) => (init as { headers: Record<string, string> }).headers.Authorization);
const setCredentials = (bot: WeixinBot, token: string) => {
    (bot as unknown as { credentials: ReturnType<typeof creds> }).credentials = creds(token);
};

describe('WeixinBot getupdates loop', () => {
    let fetchMock: ReturnType<typeof vi.fn>;
    let bot: WeixinBot;

    beforeEach(() => {
        vi.useFakeTimers();
        fetchMock = vi.fn();
        vi.stubGlobal('fetch', fetchMock);
        bot = new WeixinBot(vi.fn());
        setCredentials(bot, 'old-token');
    });

    afterEach(async () => {
        await bot.stop();
        vi.unstubAllGlobals();
        vi.useRealTimers();
    });

    it('pauses on a stale token (-14) instead of re-polling at once, and resumes on a new login', async () => {
        fetchMock.mockImplementation(async () => new Response(JSON.stringify({ ret: -14, errcode: -14, errmsg: 'session timeout' })));
        await bot.start();
        await vi.advanceTimersByTimeAsync(60_000);
        expect(fetchMock).toHaveBeenCalledTimes(1);
        expect(bot.isTokenStale()).toBe(true);
        expect(bot.getStatus().loggedIn).toBe(false);

        // A QR re-login swaps the credentials while the loop is still running.
        fetchMock.mockImplementation(async () => new Response(JSON.stringify({ ret: 0, msgs: [], get_updates_buf: '' })));
        setCredentials(bot, 'new-token');
        await vi.advanceTimersByTimeAsync(5_000);
        expect(tokensSent(fetchMock).at(-1)).toBe('Bearer new-token');
        expect(bot.isTokenStale()).toBe(false);
    });

    it('never hot-loops when an empty poll returns without long-polling', async () => {
        fetchMock.mockImplementation(async () => new Response(JSON.stringify({ ret: 0, msgs: [], get_updates_buf: '' })));
        await bot.start();
        await vi.advanceTimersByTimeAsync(10_000);
        expect(fetchMock.mock.calls.length).toBeLessThanOrEqual(11);
    });
});

describe('WeixinBot QR login status', () => {
    let bot: WeixinBot;
    // Answers like the long poll: holds the request for `holdMs`, and honours aborts.
    const longPoll = (holdMs: number, body: Record<string, unknown>) =>
        vi.fn(
            (_url: string, init: { signal: AbortSignal }) =>
                new Promise<Response>((resolve, reject) => {
                    const timer = setTimeout(() => resolve(new Response(JSON.stringify(body))), holdMs);
                    init.signal.addEventListener('abort', () => {
                        clearTimeout(timer);
                        reject(Object.assign(new Error('aborted'), { name: 'AbortError' }));
                    });
                })
        );

    beforeEach(async () => {
        vi.useFakeTimers();
        vi.stubGlobal(
            'fetch',
            vi.fn(async () => new Response(JSON.stringify({ ret: 0, qrcode: 'qr1', qrcode_img_content: 'https://qr/1' })))
        );
        bot = new WeixinBot(vi.fn());
        await bot.startLogin();
    });

    afterEach(() => {
        vi.unstubAllGlobals();
        vi.useRealTimers();
    });

    it('waits out the 30s long poll instead of aborting it', async () => {
        vi.stubGlobal('fetch', longPoll(30_000, { errcode: 0, errmsg: '', status: 'scaned' }));
        const status = bot.pollLoginStatus();
        await vi.advanceTimersByTimeAsync(30_000);
        expect((await status).status).toBe('scaned');
        expect(bot.isLoginInProgress()).toBe(true);
    });

    it('treats a poll that outlives its timeout as no scan yet', async () => {
        vi.stubGlobal('fetch', longPoll(10 * 60_000, {}));
        const status = bot.pollLoginStatus();
        await vi.advanceTimersByTimeAsync(60_000);
        expect((await status).status).toBe('wait');
    });

    it('lets a cancelled login start over with a new QR', async () => {
        bot.cancelLogin();
        expect(bot.isLoginInProgress()).toBe(false);
        await bot.startLogin();
        expect(bot.isLoginInProgress()).toBe(true);
    });
});
