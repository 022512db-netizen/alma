// End-to-end check of Telegram-style replies in the desktop app.
//
// Launches the BUILT app (`npx electron-vite build` first) with a throwaway
// userData + HOME and a mock OpenAI-compatible model, then:
//   1. sends a message and gets a reply,
//   2. right-clicks the reply → "Reply", checks the composer strip, Esc cancels,
//   3. replies for real; checks the quote on the new message and that the
//      model request carried the quoted excerpt,
//   4. clicks the quote → the original row flashes,
//   5. restarts the app on the same profile → the quote is still there.
//
//   node scripts/e2e-message-reply.mjs [shotsDir]
// Needs `playwright` resolvable (NODE_PATH) and a GUI session (macOS).
import http from 'node:http';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const { _electron } = require('playwright');

const shots = path.resolve(process.argv[2] || path.join(os.tmpdir(), 'alma-reply-shots'));
fs.mkdirSync(shots, { recursive: true });
const sandbox = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-reply-e2e-'));
const userData = path.join(sandbox, 'userData');
const home = path.join(sandbox, 'home');
fs.mkdirSync(home, { recursive: true });

let failures = 0;
const check = (ok, label, extra = '') => {
    console.log(`${ok ? 'PASS' : 'FAIL'}  ${label}${extra ? `  — ${extra}` : ''}`);
    if (!ok) failures++;
};

// ---- mock model ---------------------------------------------------------------
const requests = [];
let answerNo = 0;
const mock = http.createServer((req, res) => {
    let body = '';
    req.on('data', c => (body += c));
    req.on('end', () => {
        if (req.url.endsWith('/models')) {
            res.writeHead(200, { 'content-type': 'application/json' });
            return res.end(JSON.stringify({ object: 'list', data: [{ id: 'mock', object: 'model' }] }));
        }
        let json = {};
        try {
            json = JSON.parse(body || '{}');
        } catch {}
        requests.push(json);
        const isChatTurn = json.stream === true; // titles / tool-model calls are non-streaming
        const text = isChatTurn ? `Mock answer ${String.fromCharCode(65 + answerNo++)}: pick option B because it is cheaper.` : 'Mock title';
        if (!json.stream) {
            res.writeHead(200, { 'content-type': 'application/json' });
            return res.end(
                JSON.stringify({
                    id: 'c1',
                    object: 'chat.completion',
                    created: 0,
                    model: 'mock',
                    choices: [{ index: 0, message: { role: 'assistant', content: text }, finish_reason: 'stop' }],
                    usage: { prompt_tokens: 1, completion_tokens: 1, total_tokens: 2 },
                })
            );
        }
        res.writeHead(200, { 'content-type': 'text/event-stream', 'cache-control': 'no-cache' });
        const chunk = delta =>
            `data: ${JSON.stringify({ id: 'c1', object: 'chat.completion.chunk', created: 0, model: 'mock', choices: [{ index: 0, delta, finish_reason: null }] })}\n\n`;
        res.write(chunk({ role: 'assistant', content: '' }));
        for (const word of text.split(/(?<= )/)) res.write(chunk({ content: word }));
        res.write(
            `data: ${JSON.stringify({ id: 'c1', object: 'chat.completion.chunk', created: 0, model: 'mock', choices: [{ index: 0, delta: {}, finish_reason: 'stop' }], usage: { prompt_tokens: 1, completion_tokens: 1, total_tokens: 2 } })}\n\n`
        );
        res.end('data: [DONE]\n\n');
    });
});
await new Promise(r => mock.listen(0, '127.0.0.1', r));
const mockBase = `http://127.0.0.1:${mock.address().port}/v1`;

// ---- app lifecycle ------------------------------------------------------------
async function launch() {
    const app = await _electron.launch({
        args: ['.'],
        cwd: process.cwd(),
        env: { ...process.env, HOME: home, ALMA_USER_DATA_DIR: userData, NODE_ENV: 'production' },
        timeout: 120_000,
    });
    const port = await new Promise((resolve, reject) => {
        const timer = setTimeout(() => reject(new Error('API server port not logged')), 120_000);
        const onData = buf => {
            const m = /API server started on port (\d+)/.exec(buf.toString());
            if (m) {
                clearTimeout(timer);
                resolve(Number(m[1]));
            }
        };
        app.process().stdout.on('data', onData);
        app.process().stderr.on('data', onData);
    });
    const api = async (method, url, body) => {
        const res = await fetch(`http://127.0.0.1:${port}${url}`, {
            method,
            headers: { 'content-type': 'application/json' },
            body: body ? JSON.stringify(body) : undefined,
        });
        const text = await res.text();
        try {
            return JSON.parse(text);
        } catch {
            return text;
        }
    };
    const page = await waitForMainWindow(app);
    page.on('console', msg => {
        if (msg.type() === 'error' && /VanishGuard|messageReply|MessageReply/.test(msg.text())) console.log('  console.error:', msg.text().slice(0, 300));
    });
    page.on('pageerror', err => console.log('  pageerror:', String(err).slice(0, 300)));
    return { app, api, page };
}

async function waitForMainWindow(app) {
    for (let i = 0; i < 240; i++) {
        for (const w of app.windows()) {
            const url = w.url();
            if (/index\.html|localhost:\d+\/?(#|$)/.test(url) && !/more-menu|appshot|quick-chat|settings|notifications/.test(url)) return w;
        }
        await new Promise(r => setTimeout(r, 500));
    }
    throw new Error(`main window not found: ${app.windows().map(w => w.url())}`);
}

const sleep = ms => new Promise(r => setTimeout(r, ms));
async function waitFor(fn, label, timeout = 30_000) {
    const start = Date.now();
    for (;;) {
        const v = await fn().catch(() => null);
        if (v) return v;
        if (Date.now() - start > timeout) throw new Error(`timed out: ${label}`);
        await sleep(250);
    }
}

// ---- run ----------------------------------------------------------------------
let { app, api, page } = await launch();
try {
    await api('PUT', '/api/settings', { onboarding: { dismissed: true, permissionsDismissed: true } });
    const provider = await api('POST', '/api/providers', {
        name: 'Mock',
        type: 'custom',
        apiKey: 'sk-mock',
        baseURL: mockBase,
        enabled: true,
        models: ['mock'],
    });
    const model = `${provider.id}:mock`;
    const thread = await api('POST', '/api/threads', { title: 'Reply e2e', model });
    const threadId = thread.id;
    console.log('thread', threadId, 'model', model);

    await page.evaluate(id => (location.hash = `#/chat/${id}`), threadId);
    await page.reload();
    await page.evaluate(id => (location.hash = `#/chat/${id}`), threadId);
    const textarea = page.locator('form[data-slot="prompt-input"] textarea').first();
    await textarea.waitFor({ timeout: 60_000 });

    const send = async text => {
        await textarea.click();
        await textarea.fill(text);
        await page.keyboard.press('Enter');
    };
    const assistantRows = () => page.locator('[data-message-id]').filter({ hasText: 'Mock answer' });

    // 1. a first exchange
    await send('Which option should we take, A or B?');
    await waitFor(async () => (await assistantRows().count()) >= 1 && (await assistantRows().first().innerText()).includes('cheaper.'), 'first answer', 60_000);
    await sleep(1500);
    await page.screenshot({ path: path.join(shots, '1-first-answer.png') });

    // 2. right-click the answer → Reply
    const answerRow = assistantRows().first();
    const answerId = await answerRow.getAttribute('data-message-id');
    await answerRow.locator('p, .prose, div').first().click({ button: 'right' });
    const replyItem = page.locator('[role="menu"] [role="menuitem"]', { hasText: 'Reply' });
    await replyItem.waitFor({ timeout: 5000 });
    await page.screenshot({ path: path.join(shots, '2-context-menu.png') });
    check(true, 'right-click shows the Reply menu');
    await replyItem.click();
    const bar = page.locator('[data-composer-reply]');
    await bar.waitFor({ timeout: 5000 });
    check((await bar.innerText()).includes('Mock answer A'), 'composer shows the reply strip with the excerpt', (await bar.innerText()).replace(/\s+/g, ' '));
    check(await textarea.evaluate(el => el === document.activeElement), 'composer is focused after picking Reply');
    await page.screenshot({ path: path.join(shots, '3-reply-bar.png') });

    await page.keyboard.press('Escape');
    await sleep(300);
    check((await bar.count()) === 0, 'Esc cancels the reply');

    // 3. reply for real
    await answerRow.locator('p, .prose, div').first().click({ button: 'right' });
    await replyItem.click();
    await bar.waitFor({ timeout: 5000 });
    const before = requests.length;
    await send('Go with that one.');
    await sleep(300);
    check((await bar.count()) === 0, 'reply strip clears after sending');
    const replyRow = await waitFor(async () => {
        const rows = page.locator('[data-message-id]').filter({ hasText: 'Go with that one.' });
        return (await rows.count()) > 0 && (await rows.first().locator('[data-reply-quote]').count()) > 0 ? rows.first() : null;
    }, 'quote on the reply');
    const quoteText = (await replyRow.locator('[data-reply-quote]').innerText()).replace(/\s+/g, ' ');
    check(quoteText.includes('Mock answer A'), 'sent message shows the quote', quoteText);
    await waitFor(async () => (await assistantRows().count()) >= 2, 'second answer', 30_000);
    await sleep(1000);
    await page.screenshot({ path: path.join(shots, '4-reply-sent.png') });

    const turn = requests.slice(before).find(r => r.stream === true);
    const lastUser = turn?.messages?.filter(m => m.role === 'user').at(-1);
    const lastUserText = typeof lastUser?.content === 'string' ? lastUser.content : (lastUser?.content || []).map(p => p.text || '').join('\n');
    check(
        /replying to your \(the assistant’s\) earlier message \(message id [^)]+\)/.test(lastUserText) && lastUserText.includes('> Mock answer A'),
        'model request carries the quoted message',
        lastUserText.replace(/\s+/g, ' ').slice(0, 240)
    );

    // 4. click the quote → jump + flash
    await page
        .locator('[data-virtuoso-scroller]')
        .first()
        .evaluate(el => el.scrollBy(0, -10)); // harmless nudge
    await replyRow.locator('[data-reply-quote] button').click();
    const flashed = await waitFor(
        () => page.evaluate(id => document.querySelector(`[data-message-id="${CSS.escape(id)}"]`)?.classList.contains('reply-target-flash') || false, answerId),
        'flash on the original',
        5000
    ).catch(() => false);
    await page.screenshot({ path: path.join(shots, '5-jump-flash.png') });
    const flashBg = await page.evaluate(id => {
        const row = document.querySelector(`[data-message-id="${CSS.escape(id)}"]`);
        return row ? getComputedStyle(row).backgroundColor : '';
    }, answerId);
    check(flashed && !/^(transparent|rgba\(0, 0, 0, 0\))$/.test(flashBg), 'clicking the quote flashes the original', flashBg);

    const stored = await api('GET', `/api/threads/${threadId}`);
    const storedReply = stored.messages?.find(m => m.message?.role === 'user' && m.metadata?.replyTo);
    check(storedReply?.metadata?.replyTo?.messageId === answerId, 'replyTo is persisted on the user row', JSON.stringify(storedReply?.metadata?.replyTo));

    // 5. restart on the same profile
    await app.close();
    ({ app, api, page } = await launch());
    // Same dance as the first launch: startup restores its own route once.
    await page.evaluate(id => (location.hash = `#/chat/${id}`), threadId);
    await page.reload();
    await page.evaluate(id => (location.hash = `#/chat/${id}`), threadId);
    // Read everything in one evaluate: startup can still swap the route
    // under a lazy locator between a wait and a later read.
    const readQuote = () =>
        page.evaluate(() => {
            const row = [...document.querySelectorAll('[data-message-id]')].find(r => r.textContent?.includes('Go with that one.'));
            const quote = row?.querySelector('[data-reply-quote]');
            return quote ? { text: quote.innerText, clickable: !!quote.querySelector('button') } : null;
        });
    const afterRestart = await waitFor(
        async () => {
            const q = await readQuote();
            return q?.text.includes('Mock answer A') ? q : null;
        },
        'quote after restart',
        60_000
    ).catch(() => null);
    check(!!afterRestart, 'quote survives an app restart', afterRestart?.text.replace(/\s+/g, ' ') ?? '');
    check(afterRestart?.clickable === true, 'quote is still clickable after restart (original listed)');
    await page
        .locator('form[data-slot="prompt-input"] textarea')
        .first()
        .waitFor({ timeout: 30_000 })
        .catch(() => {});
    await page.screenshot({ path: path.join(shots, '6-after-restart.png') });
} catch (err) {
    failures++;
    console.log('FAIL  ', err?.stack || err);
    await page.screenshot({ path: path.join(shots, 'error.png') }).catch(() => {});
} finally {
    await app.close().catch(() => {});
    mock.close();
    fs.rmSync(sandbox, { recursive: true, force: true });
}
console.log(failures ? `\n${failures} failure(s); screenshots in ${shots}` : `\nall passed; screenshots in ${shots}`);
process.exit(failures ? 1 : 0);
