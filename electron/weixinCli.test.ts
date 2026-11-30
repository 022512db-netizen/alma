import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { createServer, type Server } from 'node:http';
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import path from 'node:path';

const run = promisify(execFile);

// `alma weixin`, as `alma feishu` / `alma discord`: a WeChat chat by id
// (Discord: smithereens).
describe('alma weixin', () => {
    let server: Server;
    let base: string;
    let inactive = false;
    const requests: { method: string; url: string; body: unknown }[] = [];
    beforeAll(async () => {
        server = createServer(async (req, res) => {
            const chunks: Buffer[] = [];
            for await (const chunk of req) chunks.push(Buffer.from(chunk));
            const raw = Buffer.concat(chunks).toString();
            requests.push({ method: req.method!, url: req.url!, body: raw ? JSON.parse(raw) : undefined });
            res.setHeader('Content-Type', 'application/json');
            if (req.url === '/api/weixin/status') return res.end(JSON.stringify({ running: true, loggedIn: true }));
            if (req.url === '/api/channels/weixin')
                return res.end(JSON.stringify({ channels: [{ externalChatId: 'o9x@im.wechat', label: 'Mom', lastActive: '2026-11-30' }] }));
            if (inactive) {
                res.statusCode = 400;
                return res.end(JSON.stringify({ error: 'WeChat bot not active' }));
            }
            res.end(JSON.stringify({ ok: true }));
        });
        await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));
        base = `http://127.0.0.1:${(server.address() as { port: number }).port}`;
    });
    afterAll(async () => {
        await new Promise<void>(resolve => server.close(() => resolve()));
    });
    const cli = (...args: string[]) => run(process.execPath, [path.resolve('bin/alma'), 'weixin', ...args], { env: { ...process.env, ALMA_API_URL: base } });

    it('sends the text as is, as WeChat', async () => {
        requests.length = 0;
        const { stdout } = await cli('send', 'o9x@im.wechat', '早上好', '\\n今天降温');
        expect(requests).toEqual([{ method: 'POST', url: '/api/chat/o9x%40im.wechat/send-text', body: { text: '早上好 \n今天降温', platform: 'weixin' } }]);
        expect(stdout).toContain('Sent to WeChat o9x@im.wechat');
    });

    it('sends a photo and a file by absolute path', async () => {
        requests.length = 0;
        await cli('send-photo', 'o9x@im.wechat', 'package.json', 'a', 'caption');
        await cli('send-file', 'o9x@im.wechat', 'package.json');
        expect(requests).toEqual([
            { method: 'POST', url: '/api/chat/o9x%40im.wechat/send-photo', body: { filePath: path.resolve('package.json'), caption: 'a caption' } },
            { method: 'POST', url: '/api/chat/o9x%40im.wechat/send-document', body: { filePath: path.resolve('package.json') } },
        ]);
    });

    it('refuses a missing file without a request', async () => {
        requests.length = 0;
        await expect(cli('send-photo', 'o9x@im.wechat', 'no-such.png')).rejects.toMatchObject({ stderr: expect.stringContaining('No such file') });
        expect(requests).toEqual([]);
    });

    it('lists chats and shows status', async () => {
        expect((await cli('list')).stdout).toContain('o9x@im.wechat  Mom');
        expect((await cli('status')).stdout).toContain('logged in');
    });

    it('says when the bot is not active', async () => {
        inactive = true;
        try {
            await expect(cli('send', 'o9x@im.wechat', 'hi')).rejects.toMatchObject({ stderr: expect.stringContaining('WeChat bot not active') });
        } finally {
            inactive = false;
        }
    });
});
