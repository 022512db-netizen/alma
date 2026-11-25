#!/usr/bin/env node
/* global process, Buffer, chrome */
// Remote Browser against a real Chrome: Chromium with the Chrome Relay
// extension loaded, an Alma server (bin/server.mjs from this tree), a link
// opened through POST /api/herdr/open-url {chrome:true}, then /ws/chrome
// watched and driven like a phone would.
//
//   ALMA_URL=http://127.0.0.1:23411 node scripts/e2e-remote-browser.mjs [shot.jpg]
//
// With RB_HOLD_CMD set, it only connects the relay, runs that command (a
// client driving the real Chrome, e.g. desktop-native's
// TestE2ERemoteBrowserChrome) and exits with its status.
//
// Needs Playwright's Chromium (NODE_PATH with playwright). Exits non-zero
// on the first thing that does not happen.

import { mkdtempSync, cpSync, readFileSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import http from 'node:http';
import { createRequire } from 'node:module';
import { spawn } from 'node:child_process';

const require = createRequire(import.meta.url);
// Playwright from NODE_PATH when set: its browsers are the ones installed.
const { chromium } = require(process.env.NODE_PATH ? path.join(process.env.NODE_PATH.split(':')[0], 'playwright') : 'playwright');
const WebSocket = require('ws');

const base = process.env.ALMA_URL || 'http://127.0.0.1:23411';
const port = Number(new URL(base).port);
const shot = process.argv[2];

const json = async (p, init) => {
    const r = await fetch(base + p, init);
    return r.json();
};
const step = m => console.log(`- ${m}`);
const fail = m => {
    console.error(`FAIL ${m}`);
    process.exit(1);
};
const waitFor = async (what, fn, ms = 15000) => {
    const end = Date.now() + ms;
    for (;;) {
        const v = await fn();
        if (v) return v;
        if (Date.now() > end) fail(`timed out: ${what}`);
        await new Promise(r => setTimeout(r, 150));
    }
};

// A page with a field and a button, served here (no network needed).
let typed = '';
const site = http.createServer((req, res) => {
    if (req.url.startsWith('/sent')) typed = decodeURIComponent(req.url.split('q=')[1] || '').replace(/\+/g, ' ');
    res.setHeader('content-type', 'text/html');
    res.end(
        req.url.startsWith('/sent')
            ? `<title>Sent</title><h1>sent ${typed}</h1>`
            : `<title>Form page</title><style>body{margin:0}input{position:absolute;left:20px;top:20px;width:300px;height:40px;font-size:20px}</style>
               <form action="/sent"><input name="q" autofocus></form><div style="height:3000px"></div>`
    );
});
await new Promise(r => site.listen(0, '127.0.0.1', r));
const siteUrl = `http://127.0.0.1:${site.address().port}/`;

const { token } = await json('/api/chrome-relay/token');
if (!token) fail('no relay token');
const ext = mkdtempSync(path.join(tmpdir(), 'alma-relay-'));
cpSync(path.resolve('electron/chrome-extension'), ext, { recursive: true });
// Its default port is the app's own: on a machine already running an Alma
// there, its auto-config would take the extension over to that one.
const bg = path.join(ext, 'background.js');
writeFileSync(bg, readFileSync(bg, 'utf8').replace('port: 23001,', `port: ${port},`));

const profile = mkdtempSync(path.join(tmpdir(), 'alma-chrome-'));
const ctx = await chromium.launchPersistentContext(profile, {
    channel: 'chromium',
    headless: true,
    // No viewport of Playwright's own: it would override the size a phone
    // asks the tab for, which a real Chrome never does.
    viewport: null,
    args: [`--disable-extensions-except=${ext}`, `--load-extension=${ext}`],
});
try {
    run: {
        // The extension takes its port and token from chrome.storage (the popup's
        // settings); changing them there makes it reconnect.
        const sw = ctx.serviceWorkers()[0] ?? (await ctx.waitForEvent('serviceworker'));
        await sw.evaluate(([relayPort, authToken]) => chrome.storage.local.set({ relayPort, authToken }), [port, token]);
        // It may connect once on its defaults and again on these: wait until
        // the connection holds.
        let held = 0;
        await waitFor('relay connected', async () => {
            held = (await json('/api/chrome-relay/status')).connected ? held + 1 : 0;
            return held >= 5;
        });
        step('Chrome Relay connected');
        if (process.env.RB_HOLD_CMD) {
            // Not spawnSync: Playwright, in this process, answers Chrome for
            // every new tab and navigation; a blocked loop stalls them all.
            const cmd = spawn(process.env.RB_HOLD_CMD, { shell: true, stdio: 'inherit', env: { ...process.env, ALMA_URL: base } });
            process.exitCode = await new Promise(r => cmd.on('exit', code => r(code ?? 1)));
            break run;
        }

        const opened = await json('/api/herdr/open-url', {
            method: 'POST',
            headers: { 'content-type': 'application/json' },
            body: JSON.stringify({ url: siteUrl, chrome: true }),
        });
        const tabId = opened?.chrome?.tabId;
        if (!opened.ok || typeof tabId !== 'number') fail(`open-url: ${JSON.stringify(opened)}`);
        step(`open-url opened Chrome tab ${tabId}`);

        const msgs = [];
        // As the phones connect: each frame is acknowledged on arrival, and
        // the next is sent only then.
        const ws = new WebSocket(`${base.replace('http', 'ws')}/ws/chrome?ack=1&tab=${tabId}`);
        const send = m => ws.send(JSON.stringify(m));
        ws.on('message', d => {
            const m = JSON.parse(String(d));
            m.at = Date.now();
            msgs.push(m);
            if (m.type === 'frame' && m.seq > 0) send({ type: 'frame_ack', seq: m.seq });
        });
        await new Promise((r, j) => (ws.once('open', r), ws.once('error', j)));

        const status = await waitFor('status bound', () => msgs.find(m => m.type === 'status'));
        if (!status.bound) fail(`not bound: ${JSON.stringify(status)}`);
        const frame = await waitFor('a frame', () => msgs.find(m => m.type === 'frame'));
        step(`frame ${frame.width}x${frame.height}, ${frame.data.length} b64 bytes`);
        await waitFor('page title', () => msgs.some(m => (m.type === 'page' || m.type === 'status') && m.title === 'Form page'));
        const tabs = await waitFor('tabs', () => msgs.find(m => m.type === 'tabs'));
        if (tabs.activeId !== String(tabId)) fail(`tabs: ${JSON.stringify(tabs)}`);
        step('page + tabs announced');

        // Tap the field, type, press Enter: the form submits in the real Chrome.
        send({ type: 'tap', x: 100, y: 40 });
        send({ type: 'text', text: 'hello remote' });
        send({ type: 'key', key: 'Enter' });
        await waitFor('form submitted', () => typed === 'hello remote');
        await waitFor('page follows navigation', () => msgs.some(m => m.type === 'page' && m.title === 'Sent'));
        step('tap + text + Enter submitted the form; page followed');

        send({ type: 'back' });
        await waitFor('back', () => msgs.slice(-20).some(m => m.type === 'page' && m.title === 'Form page'));
        step('back');

        send({ type: 'navigate', url: `${siteUrl}sent?q=typed+address` });
        await waitFor('navigate', () => typed === 'typed address');
        step('address bar navigate');

        // A phone says its size: the tab is laid out at it, as a mobile
        // viewport, and a drag on the phone still scrolls the page.
        const tabPage = await waitFor('the tab in Playwright', () => ctx.pages().find(p => p.url().includes('typed+address')));
        send({ type: 'view_size', width: 390, height: 700, scale: 2 });
        await waitFor('phone-sized frames', () => msgs.some(m => m.type === 'frame' && m.width === 390 && m.height === 700));
        await tabPage.setContent(
            '<meta name=viewport content="width=device-width, initial-scale=1, minimum-scale=1"><div style="height:4000px;width:2000px"></div>'
        );
        const inner = await tabPage.evaluate(() => [innerWidth, innerHeight]);
        if (inner[0] !== 390 || inner[1] !== 700) fail(`viewport ${inner}`);
        send({ type: 'scroll', x: 100, y: 300, dx: 60, dy: 400 });
        await waitFor('scrolled', async () => {
            const [x, y] = await tabPage.evaluate(() => [scrollX, scrollY]);
            return x > 0 && y > 0;
        });
        step('view_size lays the tab out at 390x700; a drag scrolls it both ways');

        // A swipe is a burst of small scrolls (one per touch move): all of
        // it lands, promptly, and the phone sees the page where it went.
        const before = await tabPage.evaluate(() => scrollY);
        const framesBefore = msgs.filter(m => m.type === 'frame').length;
        const burstAt = Date.now();
        // Numbered, as the phones number them: the frames say which of them
        // they show, so the phone can move the page ahead of them.
        const sentAt = new Map();
        for (let i = 1; i <= 60; i++) {
            sentAt.set(i, Date.now());
            send({ type: 'scroll', x: 100, y: 300 + i, dx: 0, dy: 10, id: i });
            await new Promise(r => setTimeout(r, 8));
        }
        await waitFor(
            'the whole swipe scrolled',
            async () => (await tabPage.evaluate(() => scrollY)) >= before + 600,
            5000
        );
        await waitFor('a frame after the swipe', () => msgs.filter(m => m.type === 'frame').length > framesBefore, 3000);
        step(`a 60-move swipe scrolled 600px in ${Date.now() - burstAt}ms and a new frame followed`);

        // The last frame shows all of it, at the page's own scroll offset;
        // the tags only ever go forward; and each scroll is shown promptly.
        const shown = await waitFor(
            'a frame (or scrolled) showing the whole swipe',
            () => msgs.find(m => (m.type === 'frame' && m.scrolled === 60) || (m.type === 'scrolled' && m.id === 60)),
            3000
        );
        const y = await tabPage.evaluate(() => scrollY);
        const lastFrame = [...msgs].reverse().find(m => m.type === 'frame' && typeof m.sy === 'number');
        if (!lastFrame || Math.abs(lastFrame.sy - y) > 1) fail(`frame sy ${lastFrame?.sy} vs page scrollY ${y}`);
        let prev = 0;
        const lag = [];
        for (const m of msgs) {
            const id = m.type === 'frame' ? m.scrolled : m.type === 'scrolled' ? m.id : undefined;
            if (typeof id !== 'number' || m.at < burstAt) continue;
            if (id < prev) fail(`scrolled went back: ${prev} → ${id}`);
            for (let k = prev + 1; k <= id; k++) lag.push(m.at - sentAt.get(k));
            prev = id;
        }
        lag.sort((a, b) => a - b);
        // How far the page scrolls, read again once the scrolls settle.
        const maxY = await tabPage.evaluate(() => document.documentElement.scrollHeight - innerHeight);
        const extent = await waitFor(
            `extent ${maxY}`,
            () => {
                const e = [...msgs].reverse().find(m => m.type === 'extent');
                return e && Math.abs(e.maxY - maxY) <= 2 && e;
            },
            3000
        );
        step(
            `frames name the scrolls they show (${shown.type} for #60, sy ${lastFrame.sy} = scrollY); ` +
                `shown after p50 ${lag[lag.length >> 1]}ms, max ${lag[lag.length - 1]}ms; extent ${extent.maxY}`
        );

        if (shot) {
            const last = [...msgs].reverse().find(m => m.type === 'frame');
            writeFileSync(shot, Buffer.from(last.data, 'base64'));
        }

        send({ type: 'tab', action: 'new', url: siteUrl });
        await waitFor('new tab active', () => {
            const t = [...msgs].reverse().find(m => m.type === 'tabs');
            return t && t.tabs.length === 2 && t.activeId !== String(tabId);
        });
        step('new tab from the strip');

        send({ type: 'tab', action: 'close', id: String(tabId) });
        await waitFor('closed tab leaves strip', () => {
            const t = [...msgs].reverse().find(m => m.type === 'tabs');
            return t && t.tabs.length === 1 && t.tabs[0].id !== String(tabId);
        });
        step('close tab from the strip');
        ws.close();
        console.log('PASS');
    }
} finally {
    await ctx.close();
    site.close();
}
